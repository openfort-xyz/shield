package cstmidty

import (
	"context"
	"log/slog"

	"github.com/openfort-xyz/shield/internal/core/domain/authentication"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"
	"github.com/openfort-xyz/shield/pkg/jwk"

	jwt "github.com/golang-jwt/jwt/v5"

	"github.com/openfort-xyz/shield/internal/core/domain/provider"
	"github.com/openfort-xyz/shield/pkg/logger"
)

type CustomIdentityFactory struct {
	config *provider.CustomConfig
	logger *slog.Logger
}

var _ factories.Identity = (*CustomIdentityFactory)(nil)

func NewCustomIdentityFactory(providerConfig *provider.CustomConfig) factories.Identity {
	return &CustomIdentityFactory{
		config: providerConfig,
		logger: logger.New("custom_provider"),
	}
}

func (c *CustomIdentityFactory) GetProviderID() string {
	return c.config.ProviderID
}

func (c *CustomIdentityFactory) Identify(ctx context.Context, token string) (authentication.Identity, error) {
	c.logger.InfoContext(ctx, "identifying user")

	var externalUserID string
	var err error
	switch {
	case c.config.PEM != "" && c.config.KeyType != provider.KeyTypeUnknown:
		externalUserID, err = c.validatePEM(token)
	case c.config.JWK != "":
		externalUserID, err = jwk.ValidateTenant(token, c.config.JWK, c.claimChecks()...)
	default:
		return authentication.Identity{}, domainErrors.ErrProviderMisconfigured
	}
	if err != nil {
		c.logger.ErrorContext(ctx, "failed to validate jwt", logger.Error(err))
		return authentication.Identity{}, err
	}

	return authentication.Identity{ExternalUserID: externalUserID}, nil
}

func (c *CustomIdentityFactory) GetCookieFieldName() string {
	if c.config.CookieFieldName == nil {
		return ""
	}
	return *c.config.CookieFieldName
}

// claimChecks returns the aud and iss checks the provider is configured with.
// A provider without them accepts any aud and iss.
func (c *CustomIdentityFactory) claimChecks() []jwt.ParserOption {
	var opts []jwt.ParserOption
	if c.config.Audience != nil && *c.config.Audience != "" {
		opts = append(opts, jwt.WithAudience(*c.config.Audience))
	}
	if c.config.Issuer != nil && *c.config.Issuer != "" {
		opts = append(opts, jwt.WithIssuer(*c.config.Issuer))
	}
	return opts
}

func (c *CustomIdentityFactory) validatePEM(token string) (string, error) {
	keyFunc, validMethods, err := getKeyFuncFromPEM([]byte(c.config.PEM), c.config.KeyType)

	if err != nil {
		c.logger.ErrorContext(context.Background(), "failed to parse PEM file", logger.Error(err))
		return "", err
	}

	opts := append(c.claimChecks(), jwt.WithValidMethods(validMethods), jwt.WithExpirationRequired())
	parsed, err := jwt.Parse(token, keyFunc, opts...)
	if err != nil {
		return "", err
	}
	claims := parsed.Claims.(jwt.MapClaims)
	sub, ok := claims["sub"].(string)
	if !ok || sub == "" {
		return "", domainErrors.ErrInvalidToken
	}
	return sub, nil
}
