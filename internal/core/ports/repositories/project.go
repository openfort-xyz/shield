package repositories

import (
	"context"
	"time"

	"github.com/openfort-xyz/shield/internal/core/domain/project"
)

type ProjectRepository interface {
	Create(ctx context.Context, project *project.Project) error
	SaveProjectRateLimits(ctx context.Context, rateLimits *project.RateLimit) error
	Get(ctx context.Context, projectID string) (*project.Project, error)
	// GetWithRateLimit is Get with the OTP rate limits filled in.
	GetWithRateLimit(ctx context.Context, projectID string) (*project.Project, error)
	GetByAPIKey(ctx context.Context, apiKey string) (*project.Project, error)
	Delete(ctx context.Context, projectID string) error
	// SetDisabled sets disabled_at (keeping an existing value) or clears it
	// for the project with apiKey. It returns ErrProjectNotFound when no
	// project has that key.
	SetDisabled(ctx context.Context, apiKey string, disabled bool) error
	// HardDelete permanently removes the project row and, through the DB's
	// ON DELETE CASCADE constraints, all its providers, users, external
	// users, shares, keychains, encryption parts, notifications and rate
	// limits. It first removes the two rows the cascade cannot reach:
	// shld_passkey_references (plain FK to shld_shares) and
	// shld_shamir_migrations (no FK). It runs check under FOR UPDATE on the
	// project row first and returns its error. Idempotent.
	HardDelete(ctx context.Context, projectID string, check project.CheckAPISecretFunc) error

	// GetEncryptionKey returns ErrEncryptionPartNotFound when the project has
	// no encryption key.
	GetEncryptionKey(ctx context.Context, projectID string) (*project.EncryptionKey, error)
	// SetEncryptionKey stores the project's encryption key, split with the
	// current reconstruction, and records the project as migrated in the same
	// transaction. It returns ErrEncryptionPartAlreadyExists when the project
	// already has one, and of concurrent calls for one project at most one
	// stores a key. It runs check under FOR UPDATE on the project row first
	// and returns its error.
	SetEncryptionKey(ctx context.Context, projectID string, key *project.EncryptionKey, check project.CheckAPISecretFunc) error

	// PrepareEncryptionKeyRotation runs check under FOR SHARE on the project
	// row, then prepare holding FOR UPDATE on the project's encryption part
	// rows, and stores its result. It returns ErrEncryptionPartNotFound when
	// the project has no key, and check's or prepare's error unchanged.
	PrepareEncryptionKeyRotation(ctx context.Context, projectID string, check project.CheckAPISecretFunc, prepare project.PrepareRotationFunc) error
	// CommitEncryptionKeyRotation runs check under FOR SHARE on the project
	// row, then commit holding FOR UPDATE on the project's encryption part
	// rows, then re-encrypts the shares, replaces the part in place and clears
	// the pending key. It returns ErrEncryptionPartNotFound when the project
	// has no key, and check's or commit's error unchanged.
	CommitEncryptionKeyRotation(ctx context.Context, projectID string, check project.CheckAPISecretFunc, commit project.CommitRotationFunc) error

	// SetPendingAPIKey runs check under FOR UPDATE on the project row and,
	// when it passes, stores a pending key.
	SetPendingAPIKey(ctx context.Context, projectID, apiKey string, expiresAt time.Time, check project.CheckAPISecretFunc) error
	// GetByPendingAPIKey returns the project whose unexpired pending API key
	// is apiKey, or ErrProjectNotFound.
	GetByPendingAPIKey(ctx context.Context, apiKey string) (*project.Project, error)
	// CommitAPIKeyRotation runs commit under FOR UPDATE on the project row and,
	// when it returns true, makes the pending key current.
	CommitAPIKeyRotation(ctx context.Context, projectID string, commit project.CommitAPIKeyRotationFunc) error
	// SetPendingAPISecret runs check under FOR UPDATE on the project row and,
	// when it passes, stores the hash of a pending secret.
	SetPendingAPISecret(ctx context.Context, projectID, secretHash string, expiresAt time.Time, check project.CheckAPISecretFunc) error
	// CommitAPISecretRotation runs commit under FOR UPDATE on the project row
	// and, when it returns true, makes the pending secret current.
	CommitAPISecretRotation(ctx context.Context, projectID string, commit project.CommitAPISecretRotationFunc) error

	// Update2FA runs check under FOR SHARE on the project row first and
	// returns its error.
	Update2FA(ctx context.Context, projectID string, enable2FA bool, check project.CheckAPISecretFunc) error

	HasSuccessfulMigration(ctx context.Context, projectID string) (bool, error)
}
