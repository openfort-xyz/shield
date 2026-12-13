package shareapp

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/keychain"

	"github.com/openfort-xyz/shield/internal/core/ports/factories"

	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/internal/core/ports/services"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/cypher"
	"github.com/openfort-xyz/shield/pkg/logger"
)

type ShareApplication struct {
	shareSvc           services.ShareService
	shareRepo          repositories.ShareRepository
	keychainRepository repositories.KeychainRepository
	projectRepo        repositories.ProjectRepository
	userRepo           repositories.UserRepository
	logger             *slog.Logger
	encryptionFactory  factories.EncryptionFactory
}

func New(shareSvc services.ShareService, shareRepo repositories.ShareRepository, projectRepo repositories.ProjectRepository, userRepo repositories.UserRepository, keychainRepository repositories.KeychainRepository, encryptionFactory factories.EncryptionFactory) *ShareApplication {
	return &ShareApplication{
		shareSvc:           shareSvc,
		shareRepo:          shareRepo,
		keychainRepository: keychainRepository,
		projectRepo:        projectRepo,
		userRepo:           userRepo,
		logger:             logger.New("share_application"),
		encryptionFactory:  encryptionFactory,
	}
}

func (a *ShareApplication) RegisterShare(ctx context.Context, shr *share.Share, opts ...Option) error {
	a.logger.InfoContext(ctx, "registering share")
	usrID := contexter.GetUserID(ctx)
	projID := contexter.GetProjectID(ctx)
	shr.UserID = usrID

	keychainID, err := a.migrateToKeychainIfRequired(ctx, usrID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to migrate keychain shares", logger.Error(err))
		return fromDomainError(err)
	}

	if shr.KeychainID == nil {
		shr.KeychainID = &keychainID
	}

	var opt options
	for _, o := range opts {
		o(&opt)
	}

	var shrOpts []services.ShareOption
	if shr.RequiresEncryption() {
		project, err := a.getProject(ctx, projID)
		if err != nil {
			return fromDomainError(err)
		}

		if project.Enable2FA && !opt.preregistration {
			opt.sessionPolicy = factories.OTPOrSignup
		}

		encryptionKey, guard, err := a.reconstructEncryptionKey(ctx, projID, opt)
		if err != nil {
			return err
		}

		shr.EncryptionGuard = guard
		shrOpts = append(shrOpts, services.WithEncryptionKey(encryptionKey))
	}

	err = a.shareSvc.Create(ctx, shr, shrOpts...)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to create share", logger.Error(err))
		return fromDomainError(err)
	}

	// Let the registering session delete this share version, so a client can
	// roll back a registration whose follow-up steps failed.
	if opt.sessionPolicy == factories.OTPOrSignup && opt.encryptionSession != nil {
		if err := a.encryptionFactory.GrantRecoveryChange(ctx, *opt.encryptionSession, shr.ID, shr.Secret); err != nil {
			// The share is stored; failing here would hide that from the caller.
			a.logger.ErrorContext(ctx, "failed to grant rollback of registered share", logger.Error(err))
		}
	}

	return nil
}

func (a *ShareApplication) UpdateShare(ctx context.Context, shr *share.Share, reference string, opts ...Option) (*share.Share, error) {
	a.logger.InfoContext(ctx, "updating share")
	usrID := contexter.GetUserID(ctx)
	projID := contexter.GetProjectID(ctx)

	dbShare, err := a.shareSvc.Find(ctx, usrID, nil, &reference)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get share by user ID", logger.Error(err))
		return nil, fromDomainError(err)
	}

	dbShare.ExpectedUpdate = &share.UpdateState{Entropy: dbShare.Entropy, Secret: dbShare.Secret}
	wasProjectEncrypted := dbShare.RequiresEncryption()
	if shr.Entropy != 0 {
		dbShare.Entropy = shr.Entropy
	}

	if (shr.Entropy == share.EntropyNone || shr.Entropy == share.EntropyProject) && shr.EncryptionParameters != nil {
		shr.EncryptionParameters = nil
		dbShare.EncryptionParameters = nil
	}

	if shr.Entropy == share.EntropyPasskey {
		dbShare.PasskeyReference = &share.PasskeyReference{
			PasskeyID:  shr.PasskeyReference.PasskeyID,
			PasskeyEnv: shr.PasskeyReference.PasskeyEnv,
		}
	}

	if shr.EncryptionParameters != nil {
		dbShare.EncryptionParameters = shr.EncryptionParameters
	}

	if shr.Secret != "" {
		dbShare.Secret = shr.Secret
	}

	var opt options
	for _, o := range opts {
		o(&opt)
	}

	willUseProjectEncryption := dbShare.RequiresEncryption()
	if wasProjectEncrypted || willUseProjectEncryption {
		project, err := a.getProject(ctx, projID)
		if err != nil {
			return nil, fromDomainError(err)
		}
		if project.Enable2FA {
			opt.sessionPolicy = factories.OTPRequired
		}
	}
	if opt.sessionPolicy == factories.OTPRequired && !willUseProjectEncryption {
		sessionID := opt.recoveryChangeSession
		if sessionID == "" && opt.encryptionSession != nil {
			sessionID = *opt.encryptionSession
		}
		if sessionID == "" {
			return nil, ErrOTPVerificationRequired
		}
		if err := a.encryptionFactory.ConsumeRecoveryChange(ctx, sessionID, dbShare.ID, dbShare.ExpectedUpdate.Secret); err != nil {
			return nil, fromDomainError(err)
		}
	}
	if willUseProjectEncryption {
		encryptionKey, guard, err := a.reconstructEncryptionKey(ctx, projID, opt)
		if err != nil {
			return nil, err
		}

		dbShare.EncryptionGuard = guard
		cypher := a.encryptionFactory.CreateEncryptionStrategy(encryptionKey)
		dbShare.Secret, err = cypher.Encrypt(dbShare.Secret)
		if err != nil {
			a.logger.ErrorContext(ctx, "failed to encrypt secret", logger.Error(err))
			return nil, ErrInternal
		}
	}

	err = a.shareRepo.Update(ctx, dbShare)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to create share", logger.Error(err))
		return nil, fromDomainError(err)
	}

	return shr, nil
}

func (a *ShareApplication) GetShareEncryption(ctx context.Context) (share.Entropy, *share.EncryptionParameters, error) {
	a.logger.InfoContext(ctx, "getting share encryption & encryption parameters")
	usrID := contexter.GetUserID(ctx)

	shr, err := a.shareSvc.Find(ctx, usrID, nil, nil)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get share by user ID", logger.Error(err))
		return 0, nil, fromDomainError(err)
	}

	return shr.Entropy, shr.EncryptionParameters, nil
}

func (a *ShareApplication) GetSharesEncryptionForReferences(ctx context.Context, references []string) (map[string]share.RecoveryInfo, error) {
	// This layer doesn't know anything about having to default to anything: it won't have any entry that
	// a) doesn't exist
	// b) exists but didn't belong to the same project as the requester user
	// So it's the transport layer's responsibility to implement this behavior
	projectID := contexter.GetProjectID(ctx)
	// We introduce the notion of project inside Shield and it'll stay within it: the user doesn't need to know
	// that if an existing account is marked as missing it's because it doesn't match projectID
	returnValue, err := a.shareRepo.GetSharesEncryptionForProjectAndReferences(ctx, projectID, references)

	if err != nil {
		a.logger.ErrorContext(ctx, "Failed to retrieve encryption method for shares")
		return nil, fromDomainError(err)
	}

	return returnValue, nil
}

func (a *ShareApplication) GetSharesEncryptionForUsers(ctx context.Context, userIDs []string, reference *string) (map[string]share.RecoveryInfo, error) {
	// Same as in GetSharesEncryptionForReferences (right above this one)
	projectID := contexter.GetProjectID(ctx)
	// Small clarification: by userID we mean external userID here
	// That is, the requester doesn't care of the internal ID of users as it doesn't ever leave Shield
	// They care about the inferred user ID (usually via publishable key/JWT token)
	returnValue, err := a.shareRepo.GetSharesEncryptionForProjectAndExternalUserIDs(ctx, projectID, userIDs, reference)

	if err != nil {
		a.logger.ErrorContext(ctx, "Failed to retrieve encryption method for shares")
		return nil, fromDomainError(err)
	}

	return returnValue, nil
}

// getProject reads the project for its 2FA flag from the database, not from
// the request context: authmdw puts the API-key cache's copy there, which
// can predate enabling 2FA.
func (a *ShareApplication) getProject(ctx context.Context, projID string) (*project.Project, error) {
	return a.projectRepo.Get(ctx, projID)
}

func (a *ShareApplication) migrateToKeychainIfRequired(ctx context.Context, usrID string) (string, error) {
	userKeychain, err := a.keychainRepository.GetByUserID(ctx, usrID)
	if err != nil && !errors.Is(err, domainErrors.ErrKeychainNotFound) {
		a.logger.ErrorContext(ctx, "failed to get keychain by user ID", logger.Error(err))
		return "", err
	}

	if userKeychain == nil {
		userKeychain = &keychain.Keychain{
			ID:     uuid.NewString(),
			UserID: usrID,
		}

		err = a.keychainRepository.Create(ctx, userKeychain)
		if err != nil {
			a.logger.ErrorContext(ctx, "failed to create keychain", logger.Error(err))
			return "", err
		}
	}

	usrShr, err := a.shareRepo.GetByUserID(ctx, usrID)
	if err != nil && !errors.Is(err, domainErrors.ErrShareNotFound) {
		a.logger.ErrorContext(ctx, "failed to get share by user ID", logger.Error(err))
		return "", err
	}

	if usrShr != nil {
		usrShr.KeychainID = &userKeychain.ID
		ref := share.DefaultReference
		usrShr.Reference = &ref
		// Leave the data column alone: Update skips empty fields, and writing
		// back the ciphertext read above would undo a key rotation that
		// committed in between.
		usrShr.Secret = ""

		err = a.shareRepo.Update(ctx, usrShr)
		if err != nil {
			a.logger.ErrorContext(ctx, "failed to update share", logger.Error(err))
			return "", err
		}
	}

	return userKeychain.ID, nil
}

func (a *ShareApplication) GetKeychainShares(ctx context.Context, reference *string, opts ...Option) ([]*share.Share, error) {
	a.logger.InfoContext(ctx, "getting keychain shares")
	usrID := contexter.GetUserID(ctx)

	var opt options
	for _, o := range opts {
		o(&opt)
	}

	keychainID, err := a.migrateToKeychainIfRequired(ctx, usrID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to migrate keychain shares", logger.Error(err))
		return nil, fromDomainError(err)
	}

	if reference != nil {
		shr, err := a.shareRepo.GetByReferenceAndKeychain(ctx, *reference, keychainID)
		if err != nil {
			if errors.Is(err, domainErrors.ErrShareNotFound) {
				// Not a failure: surfaced to the caller as a 404.
				a.logger.WarnContext(ctx, "keychain share not found by reference", slog.String("reference", *reference), slog.String("keychain_id", keychainID))
				return nil, fromDomainError(err)
			}

			a.logger.ErrorContext(ctx, "failed to get share by reference", logger.Error(err))
			return nil, fromDomainError(err)
		}

		if shr.UserID != usrID {
			return nil, ErrShareNotFound
		}

		if shr.RequiresEncryption() {
			projID := contexter.GetProjectID(ctx)
			project, err := a.getProject(ctx, projID)
			if err != nil {
				return nil, fromDomainError(err)
			}

			if project.Enable2FA {
				opt.sessionPolicy = factories.OTPRequired
			}

			encryptionKey, _, err := a.reconstructEncryptionKey(ctx, projID, opt)
			if err != nil {
				return nil, err
			}

			if err := a.decryptSecret(ctx, shr, encryptionKey, opt); err != nil {
				return nil, err
			}
		}

		return []*share.Share{shr}, nil
	}

	shrs, err := a.shareRepo.ListByKeychainID(ctx, keychainID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to list shares by keychain ID", logger.Error(err))
		return nil, fromDomainError(err)
	}

	if len(shrs) == 0 {
		return nil, nil
	}

	var encryptionKey *string

	projID := contexter.GetProjectID(ctx)
	project, err := a.getProject(ctx, projID)
	if err != nil {
		return nil, fromDomainError(err)
	}

	if project.Enable2FA {
		opt.sessionPolicy = factories.OTPRequired
	}

	for _, shr := range shrs {
		if shr.RequiresEncryption() {
			// Reconstruct encryption key just once
			if encryptionKey == nil {
				retrievedKey, _, err := a.reconstructEncryptionKey(ctx, projID, opt)
				encryptionKey = &retrievedKey
				if err != nil {
					return nil, err
				}
			}
			if err := a.decryptSecret(ctx, shr, *encryptionKey, opt); err != nil {
				return nil, err
			}
		}
	}

	return shrs, nil
}

func (a *ShareApplication) GetShareByReference(ctx context.Context, reference string, opts ...Option) (*share.Share, error) {
	a.logger.InfoContext(ctx, "getting share by reference")
	projID := contexter.GetProjectID(ctx)
	usrID := contexter.GetUserID(ctx)

	var opt options
	for _, o := range opts {
		o(&opt)
	}

	shr, err := a.shareRepo.GetByReferenceForProjectAndUserID(ctx, reference, projID, usrID)
	if err != nil {
		if errors.Is(err, domainErrors.ErrShareNotFound) {
			// Not a failure: surfaced to the caller as a 404.
			a.logger.WarnContext(ctx, "share not found by reference", slog.String("reference", reference))
			return nil, fromDomainError(err)
		}

		a.logger.ErrorContext(ctx, "failed to get share by reference", logger.Error(err))
		return nil, fromDomainError(err)
	}

	if err := a.decryptRecoveryShare(ctx, projID, shr, opt); err != nil {
		return nil, err
	}

	return shr, nil
}

func (a *ShareApplication) GetShare(ctx context.Context, opts ...Option) (*share.Share, error) {
	a.logger.InfoContext(ctx, "getting share")
	usrID := contexter.GetUserID(ctx)
	projID := contexter.GetProjectID(ctx)

	shr, err := a.shareSvc.Find(ctx, usrID, nil, nil)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get share by user ID", logger.Error(err))
		return nil, fromDomainError(err)
	}

	var opt options
	for _, o := range opts {
		o(&opt)
	}

	if err := a.decryptRecoveryShare(ctx, projID, shr, opt); err != nil {
		return nil, err
	}

	return shr, nil
}

func (a *ShareApplication) decryptRecoveryShare(ctx context.Context, projectID string, shr *share.Share, opt options) error {
	if !shr.RequiresEncryption() {
		return nil
	}

	project, err := a.getProject(ctx, projectID)
	if err != nil {
		return fromDomainError(err)
	}
	if project.Enable2FA {
		opt.sessionPolicy = factories.OTPRequired
	}

	key, _, err := a.reconstructEncryptionKey(ctx, projectID, opt)
	if err != nil {
		return err
	}

	ciphertext := shr.Secret
	if err := a.decryptSecret(ctx, shr, key, opt); err != nil {
		return err
	}
	if project.Enable2FA && opt.encryptionSession != nil {
		if err := a.encryptionFactory.GrantRecoveryChange(ctx, *opt.encryptionSession, shr.ID, ciphertext); err != nil {
			return fromDomainError(err)
		}
	}
	return nil
}

// DeleteShare removes a share. On 2FA projects a project-encrypted share
// follows the recovery-change rule: the caller needs the session of an
// OTP-verified read of this share version, or of the registration that
// created it.
func (a *ShareApplication) DeleteShare(ctx context.Context, reference *string, opts ...Option) error {
	a.logger.InfoContext(ctx, "deleting share")
	usrID := contexter.GetUserID(ctx)

	shr, err := a.shareSvc.Find(ctx, usrID, nil, reference)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get share by user ID", logger.Error(err))
		return fromDomainError(err)
	}

	if shr.RequiresEncryption() {
		project, err := a.getProject(ctx, contexter.GetProjectID(ctx))
		if err != nil {
			return fromDomainError(err)
		}
		if project.Enable2FA {
			var opt options
			for _, o := range opts {
				o(&opt)
			}
			if opt.recoveryChangeSession == "" {
				return ErrOTPVerificationRequired
			}
			if err := a.encryptionFactory.ConsumeRecoveryChange(ctx, opt.recoveryChangeSession, shr.ID, shr.Secret); err != nil {
				return fromDomainError(err)
			}
		}
	}

	err = a.shareRepo.Delete(ctx, shr.ID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to delete share", logger.Error(err))
		return fromDomainError(err)
	}

	return nil
}

// decryptSecret replaces shr.Secret with its plaintext. An authentication
// failure means the key rebuilt from the caller's part is not the key the
// share was encrypted with. Shamir reconstruction cannot detect a wrong part;
// for a project without a stored key check this is the first point where the
// mismatch is visible, and it is the caller's error rather than Shield's.
func (a *ShareApplication) decryptSecret(ctx context.Context, shr *share.Share, encryptionKey string, opt options) error {
	secret, err := a.encryptionFactory.CreateEncryptionStrategy(encryptionKey).Decrypt(shr.Secret)
	if err == nil {
		shr.Secret = secret
		return nil
	}

	if errors.Is(err, cypher.ErrAuthenticationFailed) {
		reference := share.DefaultReference
		if shr.Reference != nil {
			reference = *shr.Reference
		}
		a.logger.WarnContext(ctx, "encryption part does not match share",
			slog.String("reference", reference),
			slog.String("encryption_part_source", opt.partSource()),
			logger.Error(err))
		return ErrInvalidEncryptionPart
	}

	a.logger.ErrorContext(ctx, "failed to decrypt secret", logger.Error(err))
	return ErrInternal
}

// reconstructEncryptionKey rebuilds the project key from the caller's part.
// The returned guard makes a write persist only if the stored part it used
// is still current (see sharerepo.checkGuard). It never migrates a project:
// the pre-migration key is the stored part alone, so nothing here proves the
// caller's part, and a migration would bind the project's key to it.
func (a *ShareApplication) reconstructEncryptionKey(ctx context.Context, projID string, opt options) (string, *share.EncryptionGuard, error) {
	var builderType factories.EncryptionKeyBuilderType
	var identifier string
	switch {
	case opt.encryptionPart != nil && *opt.encryptionPart != "":
		if opt.sessionPolicy != factories.OTPOptional {
			return "", nil, ErrOTPVerificationRequired
		}
		builderType = factories.Plain
		identifier = *opt.encryptionPart
	case opt.encryptionSession != nil && *opt.encryptionSession != "":
		builderType = factories.Session
		identifier = *opt.encryptionSession
	default:
		return "", nil, ErrEncryptionPartRequired
	}

	isMigrated, err := a.projectRepo.HasSuccessfulMigration(ctx, projID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to check migration", logger.Error(err))
		return "", nil, ErrInternal
	}

	builder, err := a.encryptionFactory.CreateEncryptionKeyBuilder(builderType, isMigrated, opt.sessionPolicy)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to create encryption key builder", logger.Error(err))
		return "", nil, ErrInternal
	}

	err = builder.SetDatabasePart(ctx, projID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get database encryption part", logger.Error(err))
		return "", nil, fromDomainError(err)
	}

	err = builder.SetProjectPart(ctx, identifier)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get project encryption part", logger.Error(err))
		return "", nil, fromDomainError(err)
	}

	encryptionKey, err := builder.Build(ctx)
	if errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
		a.logger.WarnContext(ctx, "encryption part does not match the project's key check",
			slog.String("encryption_part_source", opt.partSource()))
		return "", nil, ErrInvalidEncryptionPart
	}
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to reconstruct encryption key", logger.Error(err))
		return "", nil, ErrInvalidEncryptionPart
	}

	guard := &share.EncryptionGuard{
		ProjectID:  projID,
		StoredPart: builder.GetDatabasePart(ctx),
		Migrated:   isMigrated,
		Key:        encryptionKey,
	}
	return encryptionKey, guard, nil
}

func (a *ShareApplication) ExportShare(ctx context.Context, reference string) (*share.Share, error) {
	a.logger.InfoContext(ctx, "exporting share")
	projID := contexter.GetProjectID(ctx)

	shr, err := a.shareRepo.GetByReferenceAndProjectID(ctx, reference, projID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get share for export", logger.Error(err))
		return nil, fromDomainError(err)
	}

	if shr.Entropy == share.EntropyProject {
		return nil, ErrShareNotFound
	}

	return shr, nil
}

func (a *ShareApplication) ImportShare(ctx context.Context, shr *share.Share) error {
	a.logger.InfoContext(ctx, "importing share")
	projID := contexter.GetProjectID(ctx)

	// Shield cannot verify imported project-entropy ciphertext against the
	// project key, and ExportShare never produces it.
	if shr.Entropy == share.EntropyProject {
		return ErrProjectEntropyImport
	}

	usr, err := a.userRepo.Get(ctx, shr.UserID)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get user for import", logger.Error(err))
		return ErrUserNotFound
	}

	if usr.ProjectID != projID {
		a.logger.ErrorContext(ctx, "user does not belong to the authenticated project")
		return ErrUserNotFound
	}

	err = a.shareRepo.Create(ctx, shr)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to import share", logger.Error(err))
		return fromDomainError(err)
	}

	return nil
}

func (a *ShareApplication) GetShareStorageMethods(ctx context.Context) ([]*share.StorageMethod, error) {
	a.logger.InfoContext(ctx, "getting share storage methods")

	storageMethods, err := a.shareRepo.GetShareStorageMethods(ctx)
	if err != nil {
		a.logger.ErrorContext(ctx, "failed to get share storage methods", logger.Error(err))
		return nil, fromDomainError(err)
	}

	return storageMethods, nil
}
