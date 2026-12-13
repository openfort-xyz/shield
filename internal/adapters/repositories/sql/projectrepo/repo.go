package projectrepo

import (
	"context"
	"errors"
	"sync"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"

	"log/slog"

	"github.com/google/uuid"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/pkg/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type repository struct {
	db             *sql.Client
	logger         *slog.Logger
	parser         *parser
	migrationCache map[string]bool
	migrationMu    sync.RWMutex
}

var _ repositories.ProjectRepository = &repository{}

func New(db *sql.Client) repositories.ProjectRepository {
	return &repository{
		db:             db,
		logger:         logger.New("project_repository"),
		parser:         newParser(),
		migrationCache: make(map[string]bool),
	}
}

func (r *repository) Create(ctx context.Context, proj *project.Project) error {
	r.logger.InfoContext(ctx, "creating project", slog.String("name", proj.Name))
	if proj.ID == "" {
		proj.ID = uuid.NewString()
	}

	dbProj := r.parser.toDatabase(proj)
	err := r.db.Create(dbProj).Error
	if err != nil {
		r.logger.ErrorContext(ctx, "error creating project", logger.Error(err))
		return err
	}

	return nil
}

func (r *repository) SaveProjectRateLimits(ctx context.Context, rateLimits *project.RateLimit) error {
	r.logger.InfoContext(ctx, "saving rate limits for project", slog.String("project", rateLimits.ProjectID))

	dbRateLimits := r.parser.toDatabaseRateLimits(rateLimits)
	err := r.db.Create(dbRateLimits).Error
	if err != nil {
		r.logger.ErrorContext(ctx, "error saving project rate limits", logger.Error(err))
		return err
	}

	return nil
}

func (r *repository) Get(ctx context.Context, projectID string) (*project.Project, error) {
	r.logger.InfoContext(ctx, "getting project")

	dbProj := &Project{}
	err := r.db.Where("id = ?", projectID).First(dbProj).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainErrors.ErrProjectNotFound
		}
		r.logger.ErrorContext(ctx, "error getting project", logger.Error(err))
		return nil, err
	}

	return r.parser.toDomain(dbProj), nil
}

func (r *repository) Update2FA(ctx context.Context, projectID string, enable2FA bool, check project.CheckAPISecretFunc) error {
	r.logger.InfoContext(ctx, "updating 2FA", slog.String("project_id", projectID), slog.Bool("enable_2fa", enable2FA))

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialized because the same transaction then updates the row it locked.
		if err := CheckCredentialsSerialized(tx, projectID, check); err != nil {
			return err
		}
		return tx.Model(&Project{}).Where("id = ?", projectID).Update("enable_2fa", enable2FA).Error
	})

	if err != nil {
		r.logger.ErrorContext(ctx, "error updating 2FA", logger.Error(err))
		return err
	}

	return nil
}

func (r *repository) GetWithRateLimit(ctx context.Context, projectID string) (*project.WithRateLimit, error) {
	r.logger.InfoContext(ctx, "getting project with rate limit")

	dbProj := &ProjectWithRateLimit{}
	err := r.db.Table("shld_projects").
		Select("shld_projects.*, shld_rate_limit.email_requests_per_hour, shld_rate_limit.sms_requests_per_hour").
		Joins("LEFT JOIN shld_rate_limit ON shld_projects.id = shld_rate_limit.project_id").
		Where("shld_projects.id = ?", projectID).
		First(dbProj).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainErrors.ErrProjectNotFound
		}
		r.logger.ErrorContext(ctx, "error getting project", logger.Error(err))
		return nil, err
	}

	return r.parser.toDomainWithRateLimit(dbProj), nil
}

func (r *repository) GetByAPIKey(ctx context.Context, apiKey string) (*project.Project, error) {
	r.logger.InfoContext(ctx, "getting project by API key")

	dbProj := &Project{}
	err := r.db.Where("api_key = ?", apiKey).First(dbProj).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainErrors.ErrProjectNotFound
		}
		r.logger.ErrorContext(ctx, "error getting project", logger.Error(err))
		return nil, err
	}

	return r.parser.toDomain(dbProj), nil
}

func (r *repository) SetDisabled(ctx context.Context, apiKey string, disabled bool) error {
	r.logger.InfoContext(ctx, "setting project disabled", slog.Bool("disabled", disabled))

	var disabledAt any
	if disabled {
		disabledAt = gorm.Expr("COALESCE(disabled_at, now())")
	}
	res := r.db.Model(&Project{}).Where("api_key = ?", apiKey).Update("disabled_at", disabledAt)
	if res.Error != nil {
		r.logger.ErrorContext(ctx, "error setting project disabled", logger.Error(res.Error))
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domainErrors.ErrProjectNotFound
	}

	return nil
}

func (r *repository) Delete(ctx context.Context, projectID string) error {
	r.logger.InfoContext(ctx, "deleting project")

	err := r.db.Delete(&Project{}, "id = ?", projectID).Error
	if err != nil {
		r.logger.ErrorContext(ctx, "error deleting project", logger.Error(err))
		return err
	}

	return nil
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
	r.logger.InfoContext(ctx, "hard deleting project")

	err := r.db.Transaction(func(tx *gorm.DB) error {
		var locked []Project
		err := tx.WithContext(ctx).Unscoped().Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Where("id = ?", projectID).Find(&locked).Error
		if err != nil {
			return err
		}
		for _, dbProj := range locked {
			if err := check(project.APISecretRotation{APIKey: dbProj.APIKey, APISecretHash: dbProj.APISecret}); err != nil {
				return err
			}
		}

		result := tx.WithContext(ctx).Exec(
			`DELETE FROM shld_passkey_references WHERE share_reference IN (
				SELECT s.id FROM shld_shares s
				JOIN shld_users u ON s.user_id = u.id
				WHERE u.project_id = ?
			)`, projectID)
		if result.Error != nil {
			return result.Error
		}
		passkeyRefs := result.RowsAffected

		result = tx.WithContext(ctx).Exec(`DELETE FROM shld_shamir_migrations WHERE project_id = ?`, projectID)
		if result.Error != nil {
			return result.Error
		}
		shamirMigrations := result.RowsAffected

		result = tx.WithContext(ctx).Unscoped().Delete(&Project{}, "id = ?", projectID)
		if result.Error != nil {
			return result.Error
		}

		r.logger.InfoContext(ctx, "hard deleted project",
			slog.Int64("passkey_references_deleted", passkeyRefs),
			slog.Int64("shamir_migrations_deleted", shamirMigrations),
			slog.Int64("project_rows_deleted", result.RowsAffected),
		)
		return nil
	})
	if err != nil {
		r.logger.ErrorContext(ctx, "error hard deleting project", logger.Error(err))
		return err
	}

	r.migrationMu.Lock()
	delete(r.migrationCache, projectID)
	r.migrationMu.Unlock()

	return nil
}

func (r *repository) GetEncryptionKey(ctx context.Context, projectID string) (*project.EncryptionKey, error) {
	r.logger.InfoContext(ctx, "getting encryption key")

	encryptionPart := &EncryptionPart{}
	err := r.db.Model(&EncryptionPart{}).Where("project_id = ?", projectID).First(encryptionPart).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainErrors.ErrEncryptionPartNotFound
		}
		r.logger.ErrorContext(ctx, "error getting encryption key", logger.Error(err))
		return nil, err
	}

	return toEncryptionKey(encryptionPart), nil
}

func toEncryptionKey(part *EncryptionPart) *project.EncryptionKey {
	key := &project.EncryptionKey{Part: project.StoredPart(part.Part)}
	if part.KeyCheck != nil {
		check := project.KeyCheck(*part.KeyCheck)
		key.KeyCheck = &check
	}
	return key
}

// SetEncryptionKey runs check, checks for an existing part and inserts under
// the project row lock: shld_encryption_parts has no unique project_id, so
// the lock is what keeps concurrent registrations from both inserting. The
// migration record commits with the part: a stored part without it would be
// reconstructed with the deprecated scheme.
func (r *repository) SetEncryptionKey(ctx context.Context, projectID string, key *project.EncryptionKey, check project.CheckAPISecretFunc) error {
	r.logger.InfoContext(ctx, "setting encryption key")

	encryptionPart := &EncryptionPart{
		ID:        uuid.NewString(),
		ProjectID: projectID,
		Part:      string(key.Part),
	}
	if key.KeyCheck != nil {
		check := string(*key.KeyCheck)
		encryptionPart.KeyCheck = &check
	}

	err := r.db.Transaction(func(tx *gorm.DB) error {
		dbProj, err := lockProject(tx, projectID)
		if err != nil {
			return err
		}
		if err := check(project.APISecretRotation{APIKey: dbProj.APIKey, APISecretHash: dbProj.APISecret}); err != nil {
			return err
		}
		var existing int64
		if err := tx.Model(&EncryptionPart{}).Where("project_id = ?", projectID).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return domainErrors.ErrEncryptionPartAlreadyExists
		}
		if err := tx.Create(encryptionPart).Error; err != nil {
			return err
		}
		return tx.Create(&Migration{ID: uuid.NewString(), ProjectID: projectID, Success: true}).Error
	})
	if err != nil {
		return err
	}

	r.migrationMu.Lock()
	r.migrationCache[projectID] = true
	r.migrationMu.Unlock()
	return nil
}

func (r *repository) HasSuccessfulMigration(ctx context.Context, projectID string) (bool, error) {
	r.migrationMu.RLock()
	if r.migrationCache[projectID] {
		r.migrationMu.RUnlock()
		return true, nil
	}
	r.migrationMu.RUnlock()

	r.logger.InfoContext(ctx, "checking for successful migration", slog.String("project_id", projectID))

	var count int64
	err := r.db.Model(&Migration{}).Where("project_id = ? AND success = ?", projectID, true).Count(&count).Error
	if err != nil {
		r.logger.ErrorContext(ctx, "error checking for successful migration", logger.Error(err))
		return false, err
	}

	if count > 0 {
		r.migrationMu.Lock()
		r.migrationCache[projectID] = true
		r.migrationMu.Unlock()
	}

	return count > 0, nil
}
