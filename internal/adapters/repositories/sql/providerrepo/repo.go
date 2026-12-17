package providerrepo

import (
	"context"
	"strings"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"

	"github.com/google/uuid"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/projectrepo"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/domain/provider"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"gorm.io/gorm"
)

type repository struct {
	db *sql.Client
}

func New(db *sql.Client) repositories.ProviderRepository {
	return &repository{db: db}
}

// Create inserts the providers and their configs in one transaction, after
// check passes against the project row. Creates for one project run one at a
// time, so of concurrent creates of a provider type one wins and the others
// get ErrProviderAlreadyExists.
func (r *repository) Create(ctx context.Context, projectID string, provs []*provider.Provider, check project.CheckAPISecretFunc) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := projectrepo.CheckCredentialsSerialized(tx, projectID, check); err != nil {
			return err
		}
		for _, prov := range provs {
			prov.ProjectID = projectID
			if err := create(tx, prov); err != nil {
				return err
			}
		}
		return nil
	})
}

func create(tx *gorm.DB, prov *provider.Provider) error {
	var existing int64
	err := tx.Model(&Provider{}).Where("project_id = ? AND type = ?", prov.ProjectID, prov.Type).Count(&existing).Error
	if err != nil {
		return err
	}
	if existing > 0 {
		return domainErrors.ErrProviderAlreadyExists
	}

	if prov.ID == "" {
		prov.ID = uuid.NewString()
	}
	if err := tx.Create(&Provider{ID: prov.ID, ProjectID: prov.ProjectID, Type: prov.Type}).Error; err != nil {
		return err
	}
	switch cfg := prov.Config.(type) {
	case *provider.CustomConfig:
		cfg.ProviderID = prov.ID
		return tx.Create(&ProviderCustom{
			ProviderID:      cfg.ProviderID,
			JWKUrl:          orNull(cfg.JWK),
			PEM:             orNull(cfg.PEM),
			KeyType:         orNull(strings.ToUpper(string(cfg.KeyType))),
			CookieFieldName: cfg.CookieFieldName,
			Audience:        cfg.Audience,
			Issuer:          cfg.Issuer,
		}).Error
	case *provider.OpenfortConfig:
		cfg.ProviderID = prov.ID
		return tx.Create(&ProviderOpenfort{ProviderID: cfg.ProviderID, PublishableKey: cfg.PublishableKey}).Error
	default:
		return domainErrors.ErrInvalidProviderConfig
	}
}

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (p *Provider) toDomain() *provider.Provider {
	prov := &provider.Provider{ID: p.ID, ProjectID: p.ProjectID, Type: p.Type}
	if c := p.Custom; c != nil {
		cookieFieldName := orEmpty(c.CookieFieldName)
		prov.Config = &provider.CustomConfig{
			ProviderID:      c.ProviderID,
			JWK:             orEmpty(c.JWKUrl),
			PEM:             orEmpty(c.PEM),
			KeyType:         provider.KeyType(strings.ToLower(orEmpty(c.KeyType))),
			CookieFieldName: &cookieFieldName,
			Audience:        c.Audience,
			Issuer:          c.Issuer,
		}
	}
	if o := p.Openfort; o != nil {
		prov.Config = &provider.OpenfortConfig{ProviderID: o.ProviderID, PublishableKey: o.PublishableKey}
	}
	return prov
}

// checked runs write in a transaction that first passes check against the
// project row held FOR SHARE, so a credential commit or disable either waits
// for the write or lands first and refuses it.
func (r *repository) checked(ctx context.Context, projectID string, check project.CheckAPISecretFunc, write func(tx *gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := projectrepo.CheckCredentials(tx, projectID, check); err != nil {
			return err
		}
		return write(tx)
	})
}

func (r *repository) GetByProjectAndType(ctx context.Context, projectID string, providerType provider.Type) (*provider.Provider, error) {
	// The type picks the one config table that can match, so join only that.
	config := "Custom"
	if providerType == provider.TypeOpenfort {
		config = "Openfort"
	}
	row := &Provider{}
	err := r.db.WithContext(ctx).Joins(config).
		Where("shld_providers.project_id = ? AND shld_providers.type = ?", projectID, providerType).First(row).Error
	if err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrProviderNotFound)
	}
	return row.toDomain(), nil
}

func (r *repository) Get(ctx context.Context, id string) (*provider.Provider, error) {
	row := &Provider{}
	err := r.db.WithContext(ctx).Joins("Custom").Joins("Openfort").Where("shld_providers.id = ?", id).First(row).Error
	if err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrProviderNotFound)
	}
	return row.toDomain(), nil
}

func (r *repository) List(ctx context.Context, projectID string) ([]*provider.Provider, error) {
	var rows []Provider
	if err := r.db.WithContext(ctx).Where("project_id = ?", projectID).Find(&rows).Error; err != nil {
		return nil, err
	}
	provs := make([]*provider.Provider, len(rows))
	for i := range rows {
		provs[i] = rows[i].toDomain()
	}
	return provs, nil
}

func (r *repository) Delete(ctx context.Context, projectID, providerID string, check project.CheckAPISecretFunc) error {
	return r.checked(ctx, projectID, check, func(tx *gorm.DB) error {
		res := tx.Where("project_id = ?", projectID).Delete(&Provider{ID: providerID})
		if res.Error == nil && res.RowsAffected == 0 {
			return domainErrors.ErrProviderNotFound
		}
		return res.Error
	})
}

// UpdateCustom writes the fields that are set. A JWK URL replaces a PEM and
// the other way around.
func (r *repository) UpdateCustom(ctx context.Context, projectID string, cfg *provider.CustomConfig, check project.CheckAPISecretFunc) error {
	updates := make(map[string]any)
	for column, value := range map[string]*string{"cookie_field_name": cfg.CookieFieldName, "audience": cfg.Audience, "issuer": cfg.Issuer} {
		if value != nil {
			updates[column] = *value
		}
	}
	if cfg.JWK != "" {
		updates["jwk_url"], updates["pem_cert"], updates["key_type"] = cfg.JWK, nil, nil
	} else if cfg.PEM != "" {
		updates["pem_cert"], updates["jwk_url"], updates["key_type"] = cfg.PEM, nil, strings.ToUpper(string(cfg.KeyType))
	}
	return r.checked(ctx, projectID, check, func(tx *gorm.DB) error {
		return tx.Model(&ProviderCustom{}).Where("provider_id = ?", cfg.ProviderID).Updates(updates).Error
	})
}

func (r *repository) UpdateOpenfort(ctx context.Context, projectID string, cfg *provider.OpenfortConfig, check project.CheckAPISecretFunc) error {
	return r.checked(ctx, projectID, check, func(tx *gorm.DB) error {
		return tx.Save(&ProviderOpenfort{ProviderID: cfg.ProviderID, PublishableKey: cfg.PublishableKey}).Error
	})
}
