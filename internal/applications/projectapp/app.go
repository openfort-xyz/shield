package projectapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	pem "github.com/openfort-xyz/shield/internal/adapters/authenticators/identity/custom_identity"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/domain/provider"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/internal/core/ports/services"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/cypher"
	"github.com/openfort-xyz/shield/pkg/jwk"
	"github.com/openfort-xyz/shield/pkg/logger"
	"github.com/openfort-xyz/shield/pkg/otp"
)

// OTP messages a new project may send per hour.
const (
	DefaultProjectSMSOTPRateLimit   = 2
	DefaultProjectEmailOTPRateLimit = 120
)

const encryptionSessionTTL = 5 * time.Minute

type ProjectApplication struct {
	projectSvc          services.ProjectService
	projectRepo         repositories.ProjectRepository
	providerRepo        repositories.ProviderRepository
	sharesRepo          repositories.ShareRepository
	notificationsRepo   repositories.NotificationsRepository
	userContactRepo     repositories.UserContactRepository
	encryptionFactory   factories.EncryptionFactory
	encryptionPartsRepo repositories.EncryptionPartsRepository
	otpService          *otp.Service
	notificationService services.NotificationsService // nil when not configured
	rateLimiter         *RequestTracker
	logger              *slog.Logger
}

func New(
	projectSvc services.ProjectService,
	projectRepo repositories.ProjectRepository,
	providerRepo repositories.ProviderRepository,
	sharesRepo repositories.ShareRepository,
	notificationsRepo repositories.NotificationsRepository,
	userContactRepo repositories.UserContactRepository,
	encryptionFactory factories.EncryptionFactory,
	encryptionPartsRepo repositories.EncryptionPartsRepository,
	otpService *otp.Service,
	notificationService services.NotificationsService,
	rateLimiter *RequestTracker,
) *ProjectApplication {
	return &ProjectApplication{
		projectSvc:          projectSvc,
		projectRepo:         projectRepo,
		providerRepo:        providerRepo,
		sharesRepo:          sharesRepo,
		notificationsRepo:   notificationsRepo,
		userContactRepo:     userContactRepo,
		encryptionFactory:   encryptionFactory,
		encryptionPartsRepo: encryptionPartsRepo,
		otpService:          otpService,
		notificationService: notificationService,
		rateLimiter:         rateLimiter,
		logger:              logger.New("project_application"),
	}
}

func (a *ProjectApplication) CreateProject(ctx context.Context, name string, enable2FA, generateEncryptionKey bool) (*project.Project, error) {
	proj, err := a.projectSvc.Create(ctx, name, enable2FA)
	if err != nil {
		return nil, err
	}
	err = a.projectRepo.SaveProjectRateLimits(ctx, &project.RateLimit{
		ProjectID:            proj.ID,
		SMSRequestsPerHour:   DefaultProjectSMSOTPRateLimit,
		EmailRequestsPerHour: DefaultProjectEmailOTPRateLimit,
	})
	if err != nil {
		return nil, err
	}
	if generateEncryptionKey {
		proj.EncryptionPart, err = a.registerEncryptionKey(ctx, proj.ID, project.StillCurrent(proj.APIKey, proj.APISecret))
		if err != nil {
			return nil, errors.Join(err, a.projectRepo.Delete(ctx, proj.ID))
		}
	}
	return proj, nil
}

func (a *ProjectApplication) GetProject(ctx context.Context) (*project.Project, error) {
	return a.projectRepo.Get(ctx, contexter.GetProjectID(ctx))
}

// DeleteProject irreversibly hard-deletes the authenticated project and all
// its data: providers, users, external users, shares (recovery share halves),
// keychains, encryption parts, notifications, rate limits, passkey references
// and shamir migration records. After this call the project's API key and
// secret no longer authenticate.
func (a *ProjectApplication) DeleteProject(ctx context.Context) error {
	return a.projectRepo.HardDelete(ctx, contexter.GetProjectID(ctx), stillCurrent(ctx))
}

// SetProjectDisabled disables or re-enables the project with apiKey.
func (a *ProjectApplication) SetProjectDisabled(ctx context.Context, apiKey string, disabled bool) error {
	return a.projectSvc.SetDisabled(ctx, apiKey, disabled)
}

func (a *ProjectApplication) Enable2FA(ctx context.Context) error {
	projectID := contexter.GetProjectID(ctx)
	proj, err := a.projectRepo.Get(ctx, projectID)
	if err != nil {
		return err
	}
	if proj.Enable2FA {
		return domainErrors.ErrProject2FAAlreadyEnabled
	}
	return a.projectRepo.Update2FA(ctx, projectID, true, stillCurrent(ctx))
}

// ProviderConfig is a request to add or update providers; zero fields are
// not set. An empty Audience or Issuer removes that check.
type ProviderConfig struct {
	PublishableKey  string // Openfort
	JWK             string // the rest are for a custom provider
	PEM             string
	KeyType         provider.KeyType
	CookieFieldName *string
	Audience        *string
	Issuer          *string
}

func (c ProviderConfig) custom() *provider.CustomConfig {
	if c.PEM == "" {
		c.KeyType = provider.KeyTypeUnknown // it describes the PEM
	}
	return &provider.CustomConfig{
		JWK:             c.JWK,
		PEM:             c.PEM,
		KeyType:         c.KeyType,
		CookieFieldName: c.CookieFieldName,
		Audience:        c.Audience,
		Issuer:          c.Issuer,
	}
}

// checkKeys validates the JWK URL and PEM that are set.
func (c ProviderConfig) checkKeys() error {
	if c.JWK != "" {
		if err := jwk.CheckTenantURL(c.JWK); err != nil {
			return fmt.Errorf("%w: %w", domainErrors.ErrJWKURLNotAllowed, err)
		}
	}
	if c.PEM != "" {
		if !c.KeyType.IsValid() {
			return domainErrors.ErrKeyTypeNotSpecified
		}
		if err := pem.CheckPEM([]byte(c.PEM), c.KeyType); err != nil {
			return fmt.Errorf("%w: %w", domainErrors.ErrInvalidPemCertificate, err)
		}
	}
	return nil
}

func (a *ProjectApplication) AddProviders(ctx context.Context, cfg ProviderConfig) ([]*provider.Provider, error) {
	if cfg.JWK != "" && cfg.PEM != "" {
		return nil, domainErrors.ErrJWKPemConflict
	}
	if err := cfg.checkKeys(); err != nil {
		return nil, err
	}

	projectID := contexter.GetProjectID(ctx)
	var providers []*provider.Provider
	if cfg.PublishableKey != "" {
		providers = append(providers, &provider.Provider{ProjectID: projectID, Type: provider.TypeOpenfort, Config: &provider.OpenfortConfig{PublishableKey: cfg.PublishableKey}})
	}
	if cfg.JWK != "" || cfg.PEM != "" {
		providers = append(providers, &provider.Provider{ProjectID: projectID, Type: provider.TypeCustom, Config: cfg.custom()})
	}
	if len(providers) == 0 {
		return nil, domainErrors.ErrNoProviderSpecified
	}

	if err := a.providerRepo.Create(ctx, projectID, providers, stillCurrent(ctx)); err != nil {
		return nil, err
	}
	return providers, nil
}

func (a *ProjectApplication) GetProviders(ctx context.Context) ([]*provider.Provider, error) {
	return a.providerRepo.List(ctx, contexter.GetProjectID(ctx))
}

// GetProviderDetail returns one of the project's own providers.
func (a *ProjectApplication) GetProviderDetail(ctx context.Context, providerID string) (*provider.Provider, error) {
	prov, err := a.providerRepo.Get(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if prov.ProjectID != contexter.GetProjectID(ctx) {
		return nil, fmt.Errorf("provider of project %s: %w", prov.ProjectID, domainErrors.ErrProviderNotFound)
	}
	return prov, nil
}

// UpdateProvider validates the request in full before one write, so a refused
// request changes nothing. A PEM replaces a JWK sent alongside it.
func (a *ProjectApplication) UpdateProvider(ctx context.Context, providerID string, cfg ProviderConfig) error {
	prov, err := a.GetProviderDetail(ctx, providerID)
	if err != nil {
		return err
	}

	isCustom := prov.Type == provider.TypeCustom
	updatesCustom := cfg.JWK != "" || cfg.PEM != "" || cfg.CookieFieldName != nil || cfg.Audience != nil || cfg.Issuer != nil
	if (updatesCustom && !isCustom) || (cfg.PublishableKey != "" && isCustom) {
		return domainErrors.ErrProviderMismatch
	}
	if current, ok := prov.Config.(*provider.CustomConfig); ok && !cfg.KeyType.IsValid() {
		cfg.KeyType = current.KeyType
	}
	if err := cfg.checkKeys(); err != nil {
		return err
	}

	projectID := contexter.GetProjectID(ctx)
	switch {
	case updatesCustom:
		custom := cfg.custom()
		custom.ProviderID = providerID
		if custom.PEM != "" {
			custom.JWK = ""
		}
		return a.providerRepo.UpdateCustom(ctx, projectID, custom, stillCurrent(ctx))
	case cfg.PublishableKey != "":
		return a.providerRepo.UpdateOpenfort(ctx, projectID, &provider.OpenfortConfig{ProviderID: providerID, PublishableKey: cfg.PublishableKey}, stillCurrent(ctx))
	}
	return nil
}

func (a *ProjectApplication) RemoveProvider(ctx context.Context, providerID string) error {
	if _, err := a.GetProviderDetail(ctx, providerID); err != nil {
		return err
	}
	return a.providerRepo.Delete(ctx, contexter.GetProjectID(ctx), providerID, stillCurrent(ctx))
}

// EncryptProjectShares encrypts the project's plaintext shares under its key.
func (a *ProjectApplication) EncryptProjectShares(ctx context.Context, externalPart string) error {
	projectID := contexter.GetProjectID(ctx)
	guard, err := a.encryptionFactory.RebuildKey(ctx, projectID, factories.KeySource{Part: externalPart})
	if err != nil {
		return err
	}
	shares, err := a.sharesRepo.ListProjectIDAndEntropy(ctx, projectID, share.EntropyNone)
	if err != nil {
		return err
	}
	for _, shr := range shares {
		if shr.EncryptionParameters != nil || shr.Entropy != share.EntropyNone {
			continue
		}
		encrypted, err := cypher.Encrypt(shr.Secret, guard.Key)
		if err != nil {
			return err
		}
		if err := a.sharesRepo.UpdateProjectEncryption(ctx, shr.ID, shr.Secret, encrypted, guard); err != nil {
			return err
		}
	}
	return nil
}

// RegisterEncryptionSession stores the project's half of the key for one use
// by userID. On a 2FA project it takes the user's OTP.
func (a *ProjectApplication) RegisterEncryptionSession(ctx context.Context, encryptionPart, userID string, otpCode *string, authProvider string) (string, error) {
	projectID := contexter.GetProjectID(ctx)
	proj, err := a.projectRepo.Get(ctx, projectID)
	if err != nil {
		return "", err
	}

	session := share.EncryptionPart{EncPart: encryptionPart, ProjectID: projectID, UserID: userID}
	if proj.Enable2FA {
		session.ProviderID, err = a.otpProviderID(ctx, projectID, authProvider)
		if err != nil {
			return "", err
		}
		request, err := a.otpService.VerifyOTP(ctx, projectID, otpUser(session.ProviderID, userID), otpCode)
		if errors.Is(err, domainErrors.ErrDataInDBNotFound) {
			return "", domainErrors.ErrOTPVerificationRequired
		}
		if err != nil {
			return "", err
		}
		session.SignupOnly = request.SkipVerification
		session.OTPVerified = !session.SignupOnly
	}

	data, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	sessionID := uuid.NewString()
	if err := a.encryptionPartsRepo.Set(ctx, share.EncryptionSessionKey(sessionID), string(data), encryptionSessionTTL); err != nil {
		return "", err
	}
	return sessionID, nil
}

func (a *ProjectApplication) RegisterEncryptionKey(ctx context.Context) (string, error) {
	return a.registerEncryptionKey(ctx, contexter.GetProjectID(ctx), stillCurrent(ctx))
}

// registerEncryptionKey creates the project's key once check passes under the
// project row lock. Registration at project creation checks the credentials
// it just issued; a request checks the ones it authenticated with.
func (a *ProjectApplication) registerEncryptionKey(ctx context.Context, projectID string, check project.CheckAPISecretFunc) (string, error) {
	key, projectPart, err := newEncryptionKey()
	if err != nil {
		return "", err
	}
	if err := a.projectRepo.SetEncryptionKey(ctx, projectID, key, check); err != nil {
		return "", err
	}
	return string(projectPart), nil
}

// stillCurrent checks, under the project row lock, the credentials the
// request authenticated with: a commit may have rotated them since.
func stillCurrent(ctx context.Context) project.CheckAPISecretFunc {
	return project.StillCurrent(contexter.GetAPIKey(ctx), contexter.GetAPISecret(ctx))
}
