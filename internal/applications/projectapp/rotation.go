package projectapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/cypher"
	"github.com/openfort-xyz/shield/pkg/random"
)

// rotationPendingTTL bounds how long a prepared rotation can be committed.
const rotationPendingTTL = 15 * time.Minute

// PrepareEncryptionKeyRotation generates a replacement encryption key and
// returns the project's half of it. Nothing is replaced until
// CommitEncryptionKeyRotation is called with that half, so a lost response
// only costs a repeated prepare. Preparing again replaces the pending key.
func (a *ProjectApplication) PrepareEncryptionKeyRotation(ctx context.Context, currentPart string) (string, error) {
	projectID := contexter.GetProjectID(ctx)

	var newPart project.ProjectPart
	err := a.projectRepo.PrepareEncryptionKeyRotation(ctx, projectID, stillCurrent(ctx),
		func(state project.EncryptionKeyRotation, loadShares func() ([]project.EncryptedShare, error)) (*project.PreparedRotation, error) {
			if !state.Migrated {
				return nil, domainErrors.ErrProjectNotMigrated
			}
			currentKey, err := verifiedCurrentKey(state, project.ProjectPart(currentPart), loadShares)
			if err != nil {
				return nil, err
			}
			currentCheck, err := cypher.KeyCheck(currentKey)
			if err != nil {
				return nil, err
			}

			key, projectPart, err := newEncryptionKey()
			if err != nil {
				return nil, err
			}
			newPart = projectPart
			return &project.PreparedRotation{
				Pending: project.PendingEncryptionKey{
					Part:      key.Part,
					KeyCheck:  *key.KeyCheck,
					ExpiresAt: time.Now().Add(rotationPendingTTL),
				},
				CurrentKeyCheck: project.KeyCheck(currentCheck),
			}, nil
		})
	if err != nil {
		return "", err
	}

	return string(newPart), nil
}

// CommitEncryptionKeyRotation re-encrypts every project share under the
// prepared key and makes it current. It reports false when newPart is
// already the current key: a retry after a lost commit response.
func (a *ProjectApplication) CommitEncryptionKeyRotation(ctx context.Context, currentPart, newPart string) (committed bool, err error) {
	projectID := contexter.GetProjectID(ctx)
	started := time.Now()

	var count int
	committed = false
	err = a.projectRepo.CommitEncryptionKeyRotation(ctx, projectID, stillCurrent(ctx),
		func(state project.EncryptionKeyRotation, shares []project.EncryptedShare) (*project.CommittedRotation, error) {
			if !state.Migrated {
				return nil, domainErrors.ErrProjectNotMigrated
			}
			// A retry after a lost commit response: the new part is already current.
			if currentPart != newPart && matchesKey(state.Current.Part, project.ProjectPart(newPart), state.Current.KeyCheck) {
				return nil, nil
			}
			if state.Pending == nil {
				return nil, domainErrors.ErrNoPendingRotation
			}
			if time.Now().After(state.Pending.ExpiresAt) {
				return nil, domainErrors.ErrRotationExpired
			}

			newKey, err := project.ReconstructKey(state.Pending.Part, project.ProjectPart(newPart))
			if err != nil || !cypher.VerifyKeyCheck(newKey, string(state.Pending.KeyCheck)) {
				return nil, domainErrors.ErrInvalidEncryptionPart
			}
			currentKey, err := verifiedCurrentKey(state, project.ProjectPart(currentPart),
				func() ([]project.EncryptedShare, error) { return shares, nil })
			if err != nil {
				return nil, err
			}

			reencrypted, err := reencrypt(shares, currentKey, newKey)
			if err != nil {
				return nil, err
			}

			count = len(reencrypted)
			committed = true
			check := state.Pending.KeyCheck
			return &project.CommittedRotation{
				Key:    project.EncryptionKey{Part: state.Pending.Part, KeyCheck: &check},
				Shares: reencrypted,
			}, nil
		})
	if err != nil {
		return false, err
	}

	a.logger.InfoContext(ctx, "encryption key rotation finished",
		slog.Bool("committed", committed), slog.Int("shares", count), slog.Duration("duration", time.Since(started)))
	return committed, nil
}

// verifiedCurrentKey reconstructs the current key from the caller's part and
// proves it: against the key check, or for keys without one by decrypting
// every project share (a project with no shares has nothing to protect).
func verifiedCurrentKey(state project.EncryptionKeyRotation, part project.ProjectPart, loadShares func() ([]project.EncryptedShare, error)) (string, error) {
	key, err := project.ReconstructKey(state.Current.Part, part)
	if err != nil {
		return "", domainErrors.ErrInvalidEncryptionPart
	}
	if state.Current.KeyCheck != nil {
		if !cypher.VerifyKeyCheck(key, string(*state.Current.KeyCheck)) {
			return "", domainErrors.ErrInvalidEncryptionPart
		}
		return key, nil
	}

	shares, err := loadShares()
	if err != nil {
		return "", err
	}
	if len(shares) == 0 {
		return "", domainErrors.ErrUnverifiableEncryptionKey
	}
	for _, shr := range shares {
		if _, err := cypher.Decrypt(shr.Secret, key); err != nil {
			if errors.Is(err, cypher.ErrAuthenticationFailed) {
				return "", fmt.Errorf("share %s: %w", shr.ID, domainErrors.ErrInvalidEncryptionPart)
			}
			return "", err
		}
	}
	return key, nil
}

func matchesKey(stored project.StoredPart, part project.ProjectPart, check *project.KeyCheck) bool {
	if check == nil {
		return false
	}
	key, err := project.ReconstructKey(stored, part)
	return err == nil && cypher.VerifyKeyCheck(key, string(*check))
}

// reencrypt moves shares from a verified current key to the new key. A share
// that does not decrypt under the verified key is corrupt data, not a wrong
// part, so it fails the rotation as an internal error naming the share.
func reencrypt(shares []project.EncryptedShare, fromKey, toKey string) ([]project.EncryptedShare, error) {
	out := make([]project.EncryptedShare, 0, len(shares))
	for _, shr := range shares {
		plain, err := cypher.Decrypt(shr.Secret, fromKey)
		if err != nil {
			return nil, fmt.Errorf("share %s does not decrypt under the verified current key: %w", shr.ID, err)
		}
		secret, err := cypher.Encrypt(plain, toKey)
		if err != nil {
			return nil, err
		}
		out = append(out, project.EncryptedShare{ID: shr.ID, Secret: secret})
	}
	return out, nil
}

// newEncryptionKey generates and splits a key, returning what Shield stores of
// it and the project's half.
func newEncryptionKey() (*project.EncryptionKey, project.ProjectPart, error) {
	key, err := random.GenerateRandomString(32)
	if err != nil {
		return nil, "", err
	}
	storedPart, projectPart, err := project.SplitKey(key)
	if err != nil {
		return nil, "", err
	}
	computed, err := cypher.KeyCheck(key)
	if err != nil {
		return nil, "", err
	}
	check := project.KeyCheck(computed)
	return &project.EncryptionKey{Part: storedPart, KeyCheck: &check}, projectPart, nil
}

// PrepareAPIKeyRotation returns a new pending API key. The current key keeps
// working until CommitAPIKeyRotation is called with the new one.
func (a *ProjectApplication) PrepareAPIKeyRotation(ctx context.Context) (string, error) {
	return a.projectSvc.PrepareAPIKeyRotation(ctx, contexter.GetProjectID(ctx), contexter.GetAPIKey(ctx), contexter.GetAPISecret(ctx), time.Now().Add(rotationPendingTTL))
}

// CommitAPIKeyRotation makes the pending API key current. It must be
// authenticated with that pending key; it reports false when the presented
// key is already current with nothing pending (a retry after a lost response).
func (a *ProjectApplication) CommitAPIKeyRotation(ctx context.Context) (string, bool, error) {
	return a.projectSvc.CommitAPIKeyRotation(ctx, contexter.GetProjectID(ctx), contexter.GetAPIKey(ctx), contexter.GetAPISecret(ctx))
}

// PrepareAPISecretRotation returns a new pending API secret. The current
// secret keeps working until CommitAPISecretRotation is called with the new one.
func (a *ProjectApplication) PrepareAPISecretRotation(ctx context.Context) (string, error) {
	return a.projectSvc.PrepareAPISecretRotation(ctx, contexter.GetProjectID(ctx), contexter.GetAPIKey(ctx), contexter.GetAPISecret(ctx), time.Now().Add(rotationPendingTTL))
}

// CommitAPISecretRotation makes the pending API secret current. It must be
// authenticated with that pending secret; it reports false when the presented
// secret is already current with nothing pending (a retry after a lost response).
func (a *ProjectApplication) CommitAPISecretRotation(ctx context.Context) (bool, error) {
	return a.projectSvc.CommitAPISecretRotation(ctx, contexter.GetProjectID(ctx), contexter.GetAPIKey(ctx), contexter.GetAPISecret(ctx))
}
