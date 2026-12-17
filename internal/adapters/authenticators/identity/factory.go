package identity

import (
	"context"
	"errors"

	cstmidty "github.com/openfort-xyz/shield/internal/adapters/authenticators/identity/custom_identity"
	ofidty "github.com/openfort-xyz/shield/internal/adapters/authenticators/identity/openfort_identity"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"

	"github.com/openfort-xyz/shield/internal/core/domain/provider"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
)

type identityFactory struct {
	config *ofidty.Config
	repo   repositories.ProviderRepository
}

func NewIdentityFactory(cfg *ofidty.Config, repo repositories.ProviderRepository) factories.IdentityFactory {
	return &identityFactory{config: cfg, repo: repo}
}

// providerConfig returns the config of the project's provider of one type.
func providerConfig[T any](ctx context.Context, repo repositories.ProviderRepository, projectID string, providerType provider.Type) (*T, error) {
	prov, err := repo.GetByProjectAndType(ctx, projectID, providerType)
	if errors.Is(err, domainErrors.ErrProviderNotFound) {
		return nil, domainErrors.ErrProviderNotConfigured
	}
	if err != nil {
		return nil, err
	}
	config, ok := prov.Config.(*T)
	if !ok {
		return nil, domainErrors.ErrProviderConfigMismatch
	}
	return config, nil
}

func (p *identityFactory) CreateCustomIdentity(ctx context.Context, projectID string) (factories.Identity, error) {
	config, err := providerConfig[provider.CustomConfig](ctx, p.repo, projectID, provider.TypeCustom)
	if err != nil {
		return nil, err
	}
	return cstmidty.NewCustomIdentityFactory(config), nil
}

func (p *identityFactory) CreateOpenfortIdentity(ctx context.Context, projectID string, authenticationProvider, tokenType *string, sessionCookie string) (factories.Identity, error) {
	config, err := providerConfig[provider.OpenfortConfig](ctx, p.repo, projectID, provider.TypeOpenfort)
	if err != nil {
		return nil, err
	}
	return ofidty.NewOpenfortIdentityFactory(p.config, config, authenticationProvider, tokenType, sessionCookie), nil
}
