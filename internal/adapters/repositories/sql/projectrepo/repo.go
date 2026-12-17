package projectrepo

import (
	"context"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/pkg/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type repository struct {
	db     *sql.Client
	logger *slog.Logger
	// migrated holds the projects known to be migrated: a migration is never
	// undone, so only a missing one is worth asking the database about again.
	migrated sync.Map
}

func New(db *sql.Client) repositories.ProjectRepository {
	return &repository{db: db, logger: logger.New("project_repository")}
}

func (p *Project) toDomain() *project.Project {
	return &project.Project{
		ID:                        p.ID,
		Name:                      p.Name,
		APIKey:                    p.APIKey,
		APISecret:                 p.APISecret,
		Enable2FA:                 p.Enable2FA,
		PendingAPISecret:          p.PendingAPISecret,
		PendingAPISecretExpiresAt: p.PendingAPISecretExpiresAt,
		DisabledAt:                p.DisabledAt,
	}
}

func (r *repository) Create(ctx context.Context, proj *project.Project) error {
	if proj.ID == "" {
		proj.ID = uuid.NewString()
	}
	return r.db.WithContext(ctx).Create(&Project{
		ID:        proj.ID,
		Name:      proj.Name,
		APIKey:    proj.APIKey,
		APISecret: proj.APISecret,
		Enable2FA: proj.Enable2FA,
	}).Error
}

func (r *repository) SaveProjectRateLimits(ctx context.Context, limits *project.RateLimit) error {
	return r.db.WithContext(ctx).Create(&RateLimit{
		ProjectID:            limits.ProjectID,
		SMSRequestsPerHour:   limits.SMSRequestsPerHour,
		EmailRequestsPerHour: limits.EmailRequestsPerHour,
	}).Error
}

func (r *repository) first(ctx context.Context, where string, args ...any) (*project.Project, error) {
	dbProj := &Project{}
	if err := r.db.WithContext(ctx).Where(where, args...).First(dbProj).Error; err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrProjectNotFound)
	}
	return dbProj.toDomain(), nil
}

func (r *repository) Get(ctx context.Context, projectID string) (*project.Project, error) {
	return r.first(ctx, "id = ?", projectID)
}

func (r *repository) GetByAPIKey(ctx context.Context, apiKey string) (*project.Project, error) {
	return r.first(ctx, "api_key = ?", apiKey)
}

func (r *repository) GetWithRateLimit(ctx context.Context, projectID string) (*project.Project, error) {
	proj, err := r.Get(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var limits RateLimit
	err = r.db.WithContext(ctx).Where("project_id = ?", projectID).Limit(1).Find(&limits).Error
	proj.SMSRateLimit, proj.EmailRateLimit = limits.SMSRequestsPerHour, limits.EmailRequestsPerHour
	return proj, err
}

func (r *repository) Update2FA(ctx context.Context, projectID string, enable2FA bool, check project.CheckAPISecretFunc) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialized because the same transaction then updates the row it locked.
		if err := CheckCredentialsSerialized(tx, projectID, check); err != nil {
			return err
		}
		return tx.Model(&Project{}).Where("id = ?", projectID).Update("enable_2fa", enable2FA).Error
	})
}

func (r *repository) SetDisabled(ctx context.Context, apiKey string, disabled bool) error {
	var disabledAt any
	if disabled {
		disabledAt = gorm.Expr("COALESCE(disabled_at, now())")
	}
	res := r.db.WithContext(ctx).Model(&Project{}).Where("api_key = ?", apiKey).Update("disabled_at", disabledAt)
	if res.Error == nil && res.RowsAffected == 0 {
		return domainErrors.ErrProjectNotFound
	}
	return res.Error
}

func (r *repository) Delete(ctx context.Context, projectID string) error {
	return r.db.WithContext(ctx).Delete(&Project{}, "id = ?", projectID).Error
}

// HardDelete permanently wipes the project and every row that belongs to it.
// The shld_projects delete fires the DB ON DELETE CASCADEs (providers,
// openfort/custom providers, users, external users, shares, keychains,
// encryption parts, notifications, OTP contact bindings, rate limits). Two tables are unreachable
// by the cascade and are deleted explicitly first:
//   - shld_passkey_references: its FK to shld_shares lost ON DELETE CASCADE
//     in migration 20250908164256 and would block the cascade;
//   - shld_shamir_migrations: has no FK at all.
//
// All statements run in one transaction, after check passes under the
// project row lock. Idempotent: deleting an already absent project succeeds.
func (r *repository) HardDelete(ctx context.Context, projectID string, check project.CheckAPISecretFunc) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []Project
		err := tx.Unscoped().Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Where("id = ?", projectID).Find(&locked).Error
		if err != nil {
			return err
		}
		for i := range locked {
			if err := check(locked[i].secretState()); err != nil {
				return err
			}
		}

		passkeys := tx.Exec(`DELETE FROM shld_passkey_references WHERE share_reference IN (
			SELECT s.id FROM shld_shares s
			JOIN shld_users u ON s.user_id = u.id
			WHERE u.project_id = ?
		)`, projectID)
		if passkeys.Error != nil {
			return passkeys.Error
		}
		migrations := tx.Exec(`DELETE FROM shld_shamir_migrations WHERE project_id = ?`, projectID)
		if migrations.Error != nil {
			return migrations.Error
		}
		projects := tx.Unscoped().Delete(&Project{}, "id = ?", projectID)
		if projects.Error != nil {
			return projects.Error
		}

		r.logger.InfoContext(ctx, "hard deleted project",
			slog.Int64("passkey_references_deleted", passkeys.RowsAffected),
			slog.Int64("shamir_migrations_deleted", migrations.RowsAffected),
			slog.Int64("project_rows_deleted", projects.RowsAffected),
		)
		return nil
	})
	if err == nil {
		r.migrated.Delete(projectID)
	}
	return err
}

func (r *repository) GetEncryptionKey(ctx context.Context, projectID string) (*project.EncryptionKey, error) {
	part := &EncryptionPart{}
	if err := r.db.WithContext(ctx).Where("project_id = ?", projectID).First(part).Error; err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrEncryptionPartNotFound)
	}
	return part.toDomain(), nil
}

func (p *EncryptionPart) toDomain() *project.EncryptionKey {
	return &project.EncryptionKey{Part: project.StoredPart(p.Part), KeyCheck: (*project.KeyCheck)(p.KeyCheck)}
}

// SetEncryptionKey runs check, checks for an existing part and inserts under
// the project row lock: shld_encryption_parts has no unique project_id, so
// the lock is what keeps concurrent registrations from both inserting. The
// migration record commits with the part: a stored part without it would be
// reconstructed with the deprecated scheme.
func (r *repository) SetEncryptionKey(ctx context.Context, projectID string, key *project.EncryptionKey, check project.CheckAPISecretFunc) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkLocked(tx, projectID, clause.LockingStrengthUpdate, check); err != nil {
			return err
		}
		var existing int64
		if err := tx.Model(&EncryptionPart{}).Where("project_id = ?", projectID).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return domainErrors.ErrEncryptionPartAlreadyExists
		}
		part := &EncryptionPart{ID: uuid.NewString(), ProjectID: projectID, Part: string(key.Part), KeyCheck: (*string)(key.KeyCheck)}
		if err := tx.Create(part).Error; err != nil {
			return err
		}
		return tx.Create(&Migration{ID: uuid.NewString(), ProjectID: projectID, Success: true}).Error
	})
	if err == nil {
		r.migrated.Store(projectID, true)
	}
	return err
}

func (r *repository) HasSuccessfulMigration(ctx context.Context, projectID string) (bool, error) {
	if _, ok := r.migrated.Load(projectID); ok {
		return true, nil
	}
	migrated, err := hasMigrated(r.db.WithContext(ctx), projectID)
	if migrated {
		r.migrated.Store(projectID, true)
	}
	return migrated, err
}

func hasMigrated(tx *gorm.DB, projectID string) (bool, error) {
	var count int64
	err := tx.Model(&Migration{}).Where("project_id = ? AND success = ?", projectID, true).Count(&count).Error
	return count > 0, err
}
