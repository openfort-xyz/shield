package encryption

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/cypher"
)

const recoveryChangeTTL = time.Minute

type encryptionFactory struct {
	encryptionPartsRepo repositories.EncryptionPartsRepository
	projectRepo         repositories.ProjectRepository
}

func NewEncryptionFactory(encryptionPartsRepo repositories.EncryptionPartsRepository, projectRepo repositories.ProjectRepository) factories.EncryptionFactory {
	return &encryptionFactory{encryptionPartsRepo: encryptionPartsRepo, projectRepo: projectRepo}
}

// RebuildKey never migrates a project: the pre-migration key is the stored
// part alone, so nothing here proves the caller's part, and a migration would
// bind the project's key to it.
func (e *encryptionFactory) RebuildKey(ctx context.Context, projectID string, source factories.KeySource) (*share.EncryptionGuard, error) {
	migrated, err := e.projectRepo.HasSuccessfulMigration(ctx, projectID)
	if err != nil {
		return nil, err
	}
	stored, err := e.projectRepo.GetEncryptionKey(ctx, projectID)
	if err != nil {
		return nil, err
	}

	// Last, so a failed read does not use up the session.
	part := source.Part
	if part == "" && source.Session != "" {
		if part, err = e.takeSession(ctx, source); err != nil {
			return nil, err
		}
	}
	mismatch := fmt.Errorf("key from the %s: %w", source, domainErrors.ErrInvalidEncryptionPart)
	if part == "" || stored.Part == "" {
		return nil, mismatch
	}

	reconstruct := project.ReconstructLegacyKey
	if migrated {
		reconstruct = project.ReconstructKey
	}
	key, err := reconstruct(stored.Part, project.ProjectPart(part))
	if err != nil || (stored.KeyCheck != nil && !cypher.VerifyKeyCheck(key, string(*stored.KeyCheck))) {
		return nil, mismatch
	}
	return &share.EncryptionGuard{ProjectID: projectID, StoredPart: stored.Part, Migrated: migrated, Key: key}, nil
}

// takeSession consumes a session and returns the part it holds.
func (e *encryptionFactory) takeSession(ctx context.Context, source factories.KeySource) (string, error) {
	key := share.EncryptionSessionKey(source.Session)
	data, err := e.encryptionPartsRepo.Get(ctx, key)
	if errors.Is(err, domainErrors.ErrDataInDBNotFound) {
		return "", domainErrors.ErrInvalidEncryptionSession
	}
	if err != nil {
		return "", err
	}
	var session share.EncryptionPart
	if err := json.Unmarshal([]byte(data), &session); err != nil {
		return "", err
	}

	// Rejected before the delete below, so presenting someone else's session
	// does not burn it for its owner.
	if session.ProjectID != contexter.GetProjectID(ctx) {
		return "", domainErrors.ErrInvalidEncryptionSession
	}
	if source.Policy != factories.OTPOptional {
		// The project backend may name the user by either ID its auth provider issues.
		if session.UserID == "" ||
			(session.UserID != contexter.GetExternalUserID(ctx) && session.UserID != contexter.GetAltExternalUserID(ctx)) {
			return "", domainErrors.ErrInvalidEncryptionSession
		}
		signupAllowed := source.Policy == factories.OTPOrSignup && session.SignupOnly
		if !session.OTPVerified && !signupAllowed {
			return "", domainErrors.ErrOTPVerificationRequired
		}
		if session.ProviderID == "" || session.ProviderID != contexter.GetProviderID(ctx) {
			return "", domainErrors.ErrInvalidEncryptionSession
		}
	}

	// Of concurrent requests with one session, only the one that deletes it
	// may use it.
	err = e.encryptionPartsRepo.Delete(ctx, key)
	if errors.Is(err, domainErrors.ErrDataInDBNotFound) {
		return "", domainErrors.ErrInvalidEncryptionSession
	}
	return session.EncPart, err
}

func recoveryChangeBinding(ctx context.Context, shareID, ciphertext string) string {
	binding := strings.Join([]string{
		contexter.GetProjectID(ctx), contexter.GetProviderID(ctx), contexter.GetUserID(ctx), shareID, ciphertext,
	}, "\x00")
	digest := sha256.Sum256([]byte(binding))
	return hex.EncodeToString(digest[:])
}

func (e *encryptionFactory) GrantRecoveryChange(ctx context.Context, sessionID, shareID, ciphertext string) error {
	return e.encryptionPartsRepo.Set(ctx, "recovery-change:"+sessionID, recoveryChangeBinding(ctx, shareID, ciphertext), recoveryChangeTTL)
}

func (e *encryptionFactory) ConsumeRecoveryChange(ctx context.Context, sessionID, shareID, ciphertext string) error {
	key := "recovery-change:" + sessionID
	binding, err := e.encryptionPartsRepo.Get(ctx, key)
	if err == nil {
		if binding != recoveryChangeBinding(ctx, shareID, ciphertext) {
			return domainErrors.ErrInvalidEncryptionSession
		}
		err = e.encryptionPartsRepo.Delete(ctx, key)
	}
	if errors.Is(err, domainErrors.ErrDataInDBNotFound) {
		return domainErrors.ErrOTPVerificationRequired
	}
	return err
}
