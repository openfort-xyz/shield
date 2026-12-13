package projectapp

import "github.com/openfort-xyz/shield/internal/core/domain/provider"

type ProviderOption func(*providerConfig)

func WithCustomJWK(url string) ProviderOption {
	return func(c *providerConfig) {
		c.jwkURL = &url
	}
}

func WithCustomPEM(pem string, keyType provider.KeyType) ProviderOption {
	return func(c *providerConfig) {
		c.pem = &pem
		c.keyType = keyType
	}
}

func WithCustomCookieFieldName(cookieFieldName string) ProviderOption {
	return func(c *providerConfig) {
		c.cookieFieldName = &cookieFieldName
	}
}

// WithCustomAudience sets the aud claim custom-provider tokens must carry; an
// empty value removes the check.
func WithCustomAudience(audience string) ProviderOption {
	return func(c *providerConfig) {
		c.audience = &audience
	}
}

// WithCustomIssuer sets the iss claim custom-provider tokens must carry; an
// empty value removes the check.
func WithCustomIssuer(issuer string) ProviderOption {
	return func(c *providerConfig) {
		c.issuer = &issuer
	}
}

func WithOpenfort(openfortProjectID string) ProviderOption {
	return func(c *providerConfig) {
		c.openfortPublishableKey = &openfortProjectID
	}
}

type providerConfig struct {
	jwkURL                 *string
	pem                    *string
	cookieFieldName        *string
	audience               *string
	issuer                 *string
	keyType                provider.KeyType
	openfortPublishableKey *string
}

type ProjectOption func(options *projectOptions)

type projectOptions struct {
	generateEncryptionKey bool
}

func WithEncryptionKey() ProjectOption {
	return func(o *projectOptions) {
		o.generateEncryptionKey = true
	}
}
