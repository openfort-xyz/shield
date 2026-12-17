// Package sharesvc stores and finds shares within their owner's keychain.
package sharesvc

import (
	"context"
	"errors"

	"github.com/google/uuid"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/keychain"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/cypher"
)

type Service struct {
	repo         repositories.ShareRepository
	keychainRepo repositories.KeychainRepository
}

func New(repo repositories.ShareRepository, keychainRepo repositories.KeychainRepository) *Service {
	return &Service{repo: repo, keychainRepo: keychainRepo}
}

// Create stores the share in its owner's keychain. A project-entropy share is
// encrypted under its guard's key first.
func (s *Service) Create(ctx context.Context, shr *share.Share) (err error) {
	if shr.RequiresEncryption() {
		if shr.EncryptionGuard == nil {
			return domainErrors.ErrEncryptionPartRequired
		}
		if shr.Secret, err = cypher.Encrypt(shr.Secret, shr.EncryptionGuard.Key); err != nil {
			return err
		}
	}

	if shr.KeychainID == nil {
		userKeychain, err := s.Keychain(ctx, shr.UserID)
		if err != nil {
			return err
		}
		shr.KeychainID = &userKeychain.ID
	} else {
		userKeychain, err := s.keychainRepo.Get(ctx, *shr.KeychainID)
		if err != nil {
			return err
		}
		if userKeychain.UserID != shr.UserID {
			return domainErrors.ErrKeychainNotFound
		}
	}

	if shr.Reference == nil || *shr.Reference == "" {
		ref := share.DefaultReference
		shr.Reference = &ref
	}
	return s.repo.Create(ctx, shr)
}

// Find returns the user's share with reference, or their default share when
// it is nil: the share from before keychains if they have one (whatever its
// reference, as migrating it renames it), else the one named default.
func (s *Service) Find(ctx context.Context, userID string, reference *string) (*share.Share, error) {
	if reference != nil {
		return s.repo.GetByReferenceForProjectAndUserID(ctx, *reference, contexter.GetProjectID(ctx), userID)
	}
	shr, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, domainErrors.ErrShareNotFound) {
		return s.repo.GetByReferenceForProjectAndUserID(ctx, share.DefaultReference, contexter.GetProjectID(ctx), userID)
	}
	return shr, err
}

// Keychain returns the user's keychain, creating it on first use.
func (s *Service) Keychain(ctx context.Context, userID string) (*keychain.Keychain, error) {
	userKeychain, err := s.keychainRepo.GetByUserID(ctx, userID)
	if !errors.Is(err, domainErrors.ErrKeychainNotFound) {
		return userKeychain, err
	}
	userKeychain = &keychain.Keychain{ID: uuid.NewString(), UserID: userID}
	return userKeychain, s.keychainRepo.Create(ctx, userKeychain)
}
