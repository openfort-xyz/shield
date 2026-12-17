package projectrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *repository) PrepareEncryptionKeyRotation(ctx context.Context, projectID string, check project.CheckAPISecretFunc, prepare project.PrepareRotationFunc) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := CheckCredentials(tx, projectID, check); err != nil {
			return err
		}
		state, err := lockRotationState(tx, projectID)
		if err != nil {
			return err
		}

		prepared, err := prepare(*state, func() ([]project.EncryptedShare, error) {
			return listProjectShares(tx, projectID, false)
		})
		if err != nil {
			return err
		}

		return tx.Model(&EncryptionPart{}).Where("project_id = ?", projectID).Updates(map[string]any{
			"key_check":          string(prepared.CurrentKeyCheck),
			"pending_part":       string(prepared.Pending.Part),
			"pending_key_check":  string(prepared.Pending.KeyCheck),
			"pending_expires_at": prepared.Pending.ExpiresAt,
		}).Error
	})
}

func (r *repository) CommitEncryptionKeyRotation(ctx context.Context, projectID string, check project.CheckAPISecretFunc, commit project.CommitRotationFunc) error {
	// Not cancelled with the request: a caller that gives up on a large
	// project must find the rotation committed when it retries, not start over.
	return r.db.WithContext(context.WithoutCancel(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := CheckCredentials(tx, projectID, check); err != nil {
			return err
		}
		state, err := lockRotationState(tx, projectID)
		if err != nil {
			return err
		}
		shares, err := listProjectShares(tx, projectID, true)
		if err != nil {
			return err
		}

		committed, err := commit(*state, shares)
		if err != nil || committed == nil {
			return err
		}

		if err := updateSecrets(tx, committed.Shares); err != nil {
			return err
		}

		// In place, never DELETE+INSERT: a share write blocked on FOR SHARE
		// must see the new part, not zero rows (sharerepo TestPartRowLockSemantics).
		return tx.Model(&EncryptionPart{}).Where("project_id = ?", projectID).Updates(map[string]any{
			"part":               string(committed.Key.Part),
			"key_check":          (*string)(committed.Key.KeyCheck),
			"pending_part":       nil,
			"pending_key_check":  nil,
			"pending_expires_at": nil,
		}).Error
	})
}

// lockRotationState takes FOR UPDATE on every encryption part row of the
// project (a project may hold duplicates; GetEncryptionKey reads the first)
// and reads the rotation state under that lock.
func lockRotationState(tx *gorm.DB, projectID string) (*project.EncryptionKeyRotation, error) {
	var parts []EncryptionPart
	err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("project_id = ?", projectID).Order("id").Find(&parts).Error
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, domainErrors.ErrEncryptionPartNotFound
	}

	migrated, err := hasMigrated(tx, projectID)
	if err != nil {
		return nil, err
	}

	row := parts[0]
	state := &project.EncryptionKeyRotation{Current: *row.toDomain(), Migrated: migrated}
	if row.PendingPart != nil && row.PendingKeyCheck != nil && row.PendingExpiresAt != nil {
		state.Pending = &project.PendingEncryptionKey{
			Part:      project.StoredPart(*row.PendingPart),
			KeyCheck:  project.KeyCheck(*row.PendingKeyCheck),
			ExpiresAt: *row.PendingExpiresAt,
		}
	}
	return state, nil
}

// listProjectShares returns every project-entropy share of the project,
// soft-deleted ones included so they stay restorable after a rotation. With
// lock, the rows are held FOR UPDATE until the transaction ends: a write that
// moves a share out of project entropy (and so carries no guard) then waits
// for the commit and lands after it, instead of being overwritten by it.
func listProjectShares(tx *gorm.DB, projectID string, lock bool) ([]project.EncryptedShare, error) {
	query := `SELECT s.id, s.data AS secret FROM shld_shares s
		JOIN shld_users u ON s.user_id = u.id
		WHERE u.project_id = ? AND s.entropy = 'project'
		ORDER BY s.id`
	if lock {
		query += ` FOR UPDATE OF s`
	}
	var shares []project.EncryptedShare
	err := tx.Raw(query, projectID).Scan(&shares).Error
	return shares, err
}

// updateSecrets stores the re-encrypted shares in one statement, so a large
// project does not hold its locks for a round trip per share.
// ponytail: one parameter holds every ciphertext; send batches if a project's
// shares ever outgrow a comfortable statement (Postgres allows 1 GB).
func updateSecrets(tx *gorm.DB, shares []project.EncryptedShare) error {
	if len(shares) == 0 {
		return nil
	}
	// gosec G117: these are ciphertexts on their way to the database.
	rows, err := json.Marshal(shares) //nolint:gosec
	if err != nil {
		return err
	}
	res := tx.Exec(`UPDATE shld_shares s SET data = v.secret, updated_at = CURRENT_TIMESTAMP
		FROM json_to_recordset(?::json) AS v(id text, secret text) WHERE s.id = v.id`, string(rows))
	if res.Error == nil && res.RowsAffected != int64(len(shares)) {
		return fmt.Errorf("re-encrypting shares: %d rows updated, want %d", res.RowsAffected, len(shares))
	}
	return res.Error
}

func (r *repository) SetPendingAPIKey(ctx context.Context, projectID, apiKey string, expiresAt time.Time, check project.CheckAPISecretFunc) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkLocked(tx, projectID, clause.LockingStrengthUpdate, check); err != nil {
			return err
		}

		return tx.Model(&Project{}).Where("id = ?", projectID).Updates(map[string]any{
			"pending_api_key":            apiKey,
			"pending_api_key_expires_at": expiresAt,
		}).Error
	})
}

func (r *repository) GetByPendingAPIKey(ctx context.Context, apiKey string) (*project.Project, error) {
	return r.first(ctx, "pending_api_key = ? AND pending_api_key_expires_at > ?", apiKey, time.Now())
}

func (r *repository) CommitAPIKeyRotation(ctx context.Context, projectID string, commit project.CommitAPIKeyRotationFunc) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		dbProj, err := lockProject(tx, projectID)
		if err != nil {
			return err
		}

		swap, err := commit(project.APIKeyRotation{
			APIKey:           dbProj.APIKey,
			APISecretHash:    dbProj.APISecret,
			PendingAPIKey:    dbProj.PendingAPIKey,
			PendingExpiresAt: dbProj.PendingAPIKeyExpiresAt,
		})
		if err != nil || !swap {
			return err
		}

		return tx.Model(&Project{}).Where("id = ?", projectID).Updates(map[string]any{
			"api_key":                    gorm.Expr("pending_api_key"),
			"pending_api_key":            nil,
			"pending_api_key_expires_at": nil,
		}).Error
	})
}

func (r *repository) SetPendingAPISecret(ctx context.Context, projectID, secretHash string, expiresAt time.Time, check project.CheckAPISecretFunc) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkLocked(tx, projectID, clause.LockingStrengthUpdate, check); err != nil {
			return err
		}

		return tx.Model(&Project{}).Where("id = ?", projectID).Updates(map[string]any{
			"pending_api_secret":            secretHash,
			"pending_api_secret_expires_at": expiresAt,
		}).Error
	})
}

func (r *repository) CommitAPISecretRotation(ctx context.Context, projectID string, commit project.CommitAPISecretRotationFunc) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		dbProj, err := lockProject(tx, projectID)
		if err != nil {
			return err
		}

		swap, err := commit(dbProj.secretState())
		if err != nil || !swap {
			return err
		}

		return tx.Model(&Project{}).Where("id = ?", projectID).Updates(map[string]any{
			"api_secret":                    gorm.Expr("pending_api_secret"),
			"pending_api_secret":            nil,
			"pending_api_secret_expires_at": nil,
		}).Error
	})
}

// lockProject reads the live project row under FOR UPDATE. API key and API
// secret commits both take it, so they serialize; each updates only its own
// columns.
func lockProject(tx *gorm.DB, projectID string) (*Project, error) {
	return readLive(tx, projectID, clause.LockingStrengthUpdate)
}

// CheckCredentials runs check against the live project row held FOR SHARE, so
// a credential commit or a disable (both lock the row for update) either
// waits for this transaction or lands first and is seen here. FOR SHARE, not
// FOR UPDATE: it leaves inserts referencing the project (FOR KEY SHARE)
// unblocked during a long commit.
func CheckCredentials(tx *gorm.DB, projectID string, check project.CheckAPISecretFunc) error {
	return checkLocked(tx, projectID, clause.LockingStrengthShare, check)
}

// CheckCredentialsSerialized is CheckCredentials holding FOR NO KEY UPDATE:
// transactions taking it run one at a time per project, so each sees what the
// previous one wrote. Inserts referencing the project (FOR KEY SHARE) are
// still not blocked.
func CheckCredentialsSerialized(tx *gorm.DB, projectID string, check project.CheckAPISecretFunc) error {
	return checkLocked(tx, projectID, "NO KEY UPDATE", check)
}

func checkLocked(tx *gorm.DB, projectID, strength string, check project.CheckAPISecretFunc) error {
	dbProj, err := readLive(tx, projectID, strength)
	if err != nil {
		return err
	}
	return check(dbProj.secretState())
}

// secretState is what a credential check sees of the locked row.
func (p *Project) secretState() project.APISecretRotation {
	return project.APISecretRotation{
		APIKey:           p.APIKey,
		APISecretHash:    p.APISecret,
		PendingHash:      p.PendingAPISecret,
		PendingExpiresAt: p.PendingAPISecretExpiresAt,
	}
}

// readLive locks the project row and refuses a deleted or disabled project,
// as authentication would have had the request arrived now.
func readLive(tx *gorm.DB, projectID, strength string) (*Project, error) {
	dbProj := &Project{}
	err := tx.Clauses(clause.Locking{Strength: strength}).Where("id = ?", projectID).First(dbProj).Error
	if err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrProjectNotFound)
	}
	if dbProj.DisabledAt != nil {
		return nil, domainErrors.ErrProjectDisabled
	}
	return dbProj, nil
}
