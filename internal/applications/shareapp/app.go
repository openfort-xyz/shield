package shareapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/internal/core/services/sharesvc"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/cypher"
	"github.com/openfort-xyz/shield/pkg/logger"
)

type ShareApplication struct {
	shareSvc          *sharesvc.Service
	shareRepo         repositories.ShareRepository
	projectRepo       repositories.ProjectRepository
	userRepo          repositories.UserRepository
	encryptionFactory factories.EncryptionFactory
	logger            *slog.Logger
}

func New(shareSvc *sharesvc.Service, shareRepo repositories.ShareRepository, projectRepo repositories.ProjectRepository, userRepo repositories.UserRepository, encryptionFactory factories.EncryptionFactory) *ShareApplication {
	return &ShareApplication{
		shareSvc:          shareSvc,
		shareRepo:         shareRepo,
		projectRepo:       projectRepo,
		userRepo:          userRepo,
		encryptionFactory: encryptionFactory,
		logger:            logger.New("share_application"),
	}
}

func (a *ShareApplication) RegisterShare(ctx context.Context, shr *share.Share, opts ...Option) error {
	opt := newOptions(opts)
	shr.UserID = contexter.GetUserID(ctx)
	keychainID, err := a.migrateToKeychainIfRequired(ctx, shr.UserID)
	if err != nil {
		return err
	}
	if shr.KeychainID == nil {
		shr.KeychainID = &keychainID
	}

	if shr.RequiresEncryption() {
		enabled2FA, err := a.has2FA(ctx)
		if err != nil {
			return err
		}
		if enabled2FA && !opt.preregistration {
			opt.key.Policy = factories.OTPOrSignup
		}
		if shr.EncryptionGuard, err = a.rebuildKey(ctx, opt.key); err != nil {
			return err
		}
	}
	if err := a.shareSvc.Create(ctx, shr); err != nil {
		return err
	}

	// Let the registering session delete this share version, so a client can
	// roll back a registration whose follow-up steps failed.
	if opt.key.Policy == factories.OTPOrSignup {
		if err := a.encryptionFactory.GrantRecoveryChange(ctx, opt.key.Session, shr.ID, shr.Secret); err != nil {
			// The share is stored; failing here would hide that from the caller.
			a.logger.ErrorContext(ctx, "failed to grant rollback of registered share", logger.Error(err))
		}
	}
	return nil
}

func (a *ShareApplication) UpdateShare(ctx context.Context, shr *share.Share, reference string, opts ...Option) (*share.Share, error) {
	opt := newOptions(opts)
	dbShare, err := a.shareSvc.Find(ctx, contexter.GetUserID(ctx), &reference)
	if err != nil {
		return nil, err
	}

	dbShare.ExpectedUpdate = &share.UpdateState{Entropy: dbShare.Entropy, Secret: dbShare.Secret}
	wasProjectEncrypted := dbShare.RequiresEncryption()
	dbShare.Entropy = cmp.Or(shr.Entropy, dbShare.Entropy)
	dbShare.Secret = cmp.Or(shr.Secret, dbShare.Secret)
	if shr.EncryptionParameters != nil {
		if shr.Entropy == share.EntropyNone || shr.Entropy == share.EntropyProject {
			shr.EncryptionParameters = nil
		}
		dbShare.EncryptionParameters = shr.EncryptionParameters
	}
	if shr.Entropy == share.EntropyPasskey {
		dbShare.PasskeyReference = shr.PasskeyReference
	}

	if wasProjectEncrypted || dbShare.RequiresEncryption() {
		enabled2FA, err := a.has2FA(ctx)
		if err != nil {
			return nil, err
		}
		if enabled2FA {
			opt.key.Policy = factories.OTPRequired
		}
	}
	if dbShare.RequiresEncryption() {
		if dbShare.EncryptionGuard, err = a.rebuildKey(ctx, opt.key); err != nil {
			return nil, err
		}
		if dbShare.Secret, err = cypher.Encrypt(dbShare.Secret, dbShare.EncryptionGuard.Key); err != nil {
			return nil, err
		}
	} else if opt.key.Policy == factories.OTPRequired {
		// Moving a share out of project entropy takes it out of 2FA.
		session := cmp.Or(opt.recoveryChangeSession, opt.key.Session)
		if err := a.consumeRecoveryChange(ctx, session, dbShare.ID, dbShare.ExpectedUpdate.Secret); err != nil {
			return nil, err
		}
	}

	if err := a.shareRepo.Update(ctx, dbShare); err != nil {
		return nil, err
	}
	return shr, nil
}

// consumeRecoveryChange requires the session of an OTP-verified read of this
// share version, or of the registration that created it.
func (a *ShareApplication) consumeRecoveryChange(ctx context.Context, session, shareID, ciphertext string) error {
	if session == "" {
		return domainErrors.ErrOTPVerificationRequired
	}
	return a.encryptionFactory.ConsumeRecoveryChange(ctx, session, shareID, ciphertext)
}

func (a *ShareApplication) GetShareEncryption(ctx context.Context) (share.Entropy, *share.EncryptionParameters, error) {
	shr, err := a.shareSvc.Find(ctx, contexter.GetUserID(ctx), nil)
	if err != nil {
		return "", nil, err
	}
	return shr.Entropy, shr.EncryptionParameters, nil
}

// GetSharesEncryptionForReferences returns an entry for each reference that
// names a share in the project, and none for the others.
func (a *ShareApplication) GetSharesEncryptionForReferences(ctx context.Context, references []string) (map[string]share.RecoveryInfo, error) {
	return a.shareRepo.GetSharesEncryptionForProjectAndReferences(ctx, contexter.GetProjectID(ctx), references)
}

// GetSharesEncryptionForUsers is GetSharesEncryptionForReferences by external
// user ID.
func (a *ShareApplication) GetSharesEncryptionForUsers(ctx context.Context, userIDs []string, reference *string) (map[string]share.RecoveryInfo, error) {
	return a.shareRepo.GetSharesEncryptionForProjectAndExternalUserIDs(ctx, contexter.GetProjectID(ctx), userIDs, reference)
}

// has2FA reads the project's 2FA flag from the database, not from the API-key
// cache the auth middleware uses, which can predate enabling 2FA.
func (a *ShareApplication) has2FA(ctx context.Context) (bool, error) {
	proj, err := a.projectRepo.Get(ctx, contexter.GetProjectID(ctx))
	if err != nil {
		return false, err
	}
	return proj.Enable2FA, nil
}

// migrateToKeychainIfRequired moves a share from before keychains into the
// user's keychain and returns the keychain's ID.
func (a *ShareApplication) migrateToKeychainIfRequired(ctx context.Context, userID string) (string, error) {
	userKeychain, err := a.shareSvc.Keychain(ctx, userID)
	if err != nil {
		return "", err
	}
	shr, err := a.shareRepo.GetByUserID(ctx, userID)
	if errors.Is(err, domainErrors.ErrShareNotFound) {
		return userKeychain.ID, nil
	}
	if err != nil {
		return "", err
	}

	ref := share.DefaultReference
	shr.KeychainID, shr.Reference = &userKeychain.ID, &ref
	// Leave the data column alone: Update skips empty fields, and writing
	// back the ciphertext read above would undo a key rotation that
	// committed in between.
	shr.Secret = ""
	return userKeychain.ID, a.shareRepo.Update(ctx, shr)
}

// GetKeychainShares returns the user's shares, or only the one with reference.
func (a *ShareApplication) GetKeychainShares(ctx context.Context, reference *string, opts ...Option) ([]*share.Share, error) {
	opt := newOptions(opts)
	userID := contexter.GetUserID(ctx)
	keychainID, err := a.migrateToKeychainIfRequired(ctx, userID)
	if err != nil {
		return nil, err
	}

	var shares []*share.Share
	if reference != nil {
		shr, err := a.shareRepo.GetByReferenceAndKeychain(ctx, *reference, keychainID)
		if err == nil && shr.UserID != userID {
			err = domainErrors.ErrShareNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("reference %q in keychain %s: %w", *reference, keychainID, err)
		}
		shares = []*share.Share{shr}
	} else if shares, err = a.shareRepo.ListByKeychainID(ctx, keychainID); err != nil {
		return nil, err
	}

	if err := a.decrypt(ctx, opt, false, shares...); err != nil {
		return nil, err
	}
	return shares, nil
}

func (a *ShareApplication) GetShareByReference(ctx context.Context, reference string, opts ...Option) (*share.Share, error) {
	return a.readShare(ctx, &reference, opts)
}

func (a *ShareApplication) GetShare(ctx context.Context, opts ...Option) (*share.Share, error) {
	return a.readShare(ctx, nil, opts)
}

func (a *ShareApplication) readShare(ctx context.Context, reference *string, opts []Option) (*share.Share, error) {
	shr, err := a.shareSvc.Find(ctx, contexter.GetUserID(ctx), reference)
	if err != nil {
		if reference != nil {
			err = fmt.Errorf("reference %q: %w", *reference, err)
		}
		return nil, err
	}
	if err := a.decrypt(ctx, newOptions(opts), true, shr); err != nil {
		return nil, err
	}
	return shr, nil
}

// decrypt replaces the secrets of project-entropy shares with their
// plaintext, rebuilding the key once. On a 2FA project with grant set, the
// session that proved the OTP may then change how the share is recovered.
func (a *ShareApplication) decrypt(ctx context.Context, opt options, grant bool, shares ...*share.Share) error {
	var guard *share.EncryptionGuard
	for _, shr := range shares {
		if !shr.RequiresEncryption() {
			continue
		}
		if guard == nil {
			enabled2FA, err := a.has2FA(ctx)
			if err != nil {
				return err
			}
			if enabled2FA {
				opt.key.Policy = factories.OTPRequired
			}
			if guard, err = a.rebuildKey(ctx, opt.key); err != nil {
				return err
			}
		}

		ciphertext := shr.Secret
		plain, err := cypher.Decrypt(ciphertext, guard.Key)
		if errors.Is(err, cypher.ErrAuthenticationFailed) {
			// The key rebuilt from the caller's part is not the one the share was
			// encrypted with. Reconstruction cannot detect a wrong part; for a
			// project without a key check this is the first place it shows.
			return fmt.Errorf("share %s, key from the %s: %w", shr.ID, opt.key, domainErrors.ErrInvalidEncryptionPart)
		}
		if err != nil {
			return err
		}
		shr.Secret = plain

		if grant && opt.key.Policy == factories.OTPRequired {
			if err := a.encryptionFactory.GrantRecoveryChange(ctx, opt.key.Session, shr.ID, ciphertext); err != nil {
				return err
			}
		}
	}
	return nil
}

// rebuildKey reconstructs the project key from the caller's half.
func (a *ShareApplication) rebuildKey(ctx context.Context, source factories.KeySource) (*share.EncryptionGuard, error) {
	if source.Part == "" && source.Session == "" {
		return nil, domainErrors.ErrEncryptionPartRequired
	}
	if source.Part != "" && source.Policy != factories.OTPOptional {
		return nil, domainErrors.ErrOTPVerificationRequired
	}
	return a.encryptionFactory.RebuildKey(ctx, contexter.GetProjectID(ctx), source)
}

// DeleteShare removes a share. On 2FA projects a project-encrypted share
// follows the recovery-change rule (see consumeRecoveryChange).
func (a *ShareApplication) DeleteShare(ctx context.Context, reference *string, opts ...Option) error {
	shr, err := a.shareSvc.Find(ctx, contexter.GetUserID(ctx), reference)
	if err != nil {
		return err
	}
	if shr.RequiresEncryption() {
		enabled2FA, err := a.has2FA(ctx)
		if err != nil {
			return err
		}
		if enabled2FA {
			if err := a.consumeRecoveryChange(ctx, newOptions(opts).recoveryChangeSession, shr.ID, shr.Secret); err != nil {
				return err
			}
		}
	}
	return a.shareRepo.Delete(ctx, shr.ID)
}

// ExportShare returns a share as stored. A project-entropy share is not
// exportable.
func (a *ShareApplication) ExportShare(ctx context.Context, reference string) (*share.Share, error) {
	shr, err := a.shareRepo.GetByReferenceAndProjectID(ctx, reference, contexter.GetProjectID(ctx))
	if err != nil {
		return nil, err
	}
	if shr.RequiresEncryption() {
		return nil, domainErrors.ErrShareNotFound
	}
	return shr, nil
}

func (a *ShareApplication) ImportShare(ctx context.Context, shr *share.Share) error {
	// Shield cannot verify imported project-entropy ciphertext against the
	// project key, and ExportShare never produces it.
	if shr.RequiresEncryption() {
		return domainErrors.ErrProjectEntropyImport
	}
	usr, err := a.userRepo.Get(ctx, shr.UserID)
	if err != nil {
		return err
	}
	if usr.ProjectID != contexter.GetProjectID(ctx) {
		return fmt.Errorf("user of project %s: %w", usr.ProjectID, domainErrors.ErrUserNotFound)
	}
	return a.shareRepo.Create(ctx, shr)
}

func (a *ShareApplication) GetShareStorageMethods(ctx context.Context) ([]*share.StorageMethod, error) {
	return a.shareRepo.GetShareStorageMethods(ctx)
}
