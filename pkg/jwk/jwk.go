package jwk

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	jwt "github.com/golang-jwt/jwt/v5"
)

var ErrInvalidToken = errors.New("invalid token")

// Validate checks token against operator-configured JWK URLs (such as
// Openfort's), fetched without the tenant URL policy.
func Validate(token string, jwkURLs []string) (string, error) {
	return validate(trustedSets, token, jwkURLs)
}

// ValidateTenant checks token against a tenant-supplied JWK URL, fetched only
// under the tenant policy (see CheckTenantURL and AllowedHostsEnv). opts add
// claim checks such as jwt.WithAudience.
func ValidateTenant(token string, jwkURL string, opts ...jwt.ParserOption) (string, error) {
	if err := CheckTenantURL(jwkURL); err != nil {
		return "", err
	}
	return validate(tenantSets, token, []string{jwkURL}, opts...)
}

// asymmetricMethods excludes HMAC: an oct key in a published JWK set is a
// shared secret, so a token signed with it proves nothing about the issuer.
var asymmetricMethods = []string{
	"RS256", "RS384", "RS512",
	"PS256", "PS384", "PS512",
	"ES256", "ES384", "ES512",
	"EdDSA",
}

func validate(sets *keySets, token string, jwkURLs []string, opts ...jwt.ParserOption) (string, error) {
	k, err := sets.get(jwkURLs)
	if err != nil {
		return "", err
	}

	sub, err := Subject(token, k.Keyfunc, append(opts, jwt.WithValidMethods(asymmetricMethods))...)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	return sub, nil
}

// Subject returns the sub claim of a token that key and opts accept. The
// token must expire and must name a subject.
func Subject(token string, key jwt.Keyfunc, opts ...jwt.ParserOption) (string, error) {
	parsed, err := jwt.Parse(token, key, append(opts, jwt.WithExpirationRequired())...)
	if err != nil {
		return "", err
	}
	sub, err := parsed.Claims.GetSubject()
	if err != nil || sub == "" {
		return "", ErrInvalidToken
	}
	return sub, nil
}

// IsJWT reports whether token has the form of a JWT (three base64url parts),
// as opposed to an opaque access token.
func IsJWT(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		_, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(part, "="))
		if part == "" || err != nil {
			return false
		}
	}
	return true
}
