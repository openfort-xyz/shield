package jwk

import (
	"encoding/base64"
	"strings"

	jwt "github.com/golang-jwt/jwt/v5"
)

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

	opts = append(opts, jwt.WithValidMethods(asymmetricMethods), jwt.WithExpirationRequired())
	parsed, err := jwt.Parse(token, k.Keyfunc, opts...)
	if err != nil {
		return "", ErrInvalidToken
	}

	claims := parsed.Claims.(jwt.MapClaims)
	sub, ok := claims["sub"].(string)
	if !ok || sub == "" {
		return "", ErrInvalidToken
	}
	return sub, nil
}

// IsJWT checks if the provided string is a valid JWT token format.
// Returns true if the string is a JWT, false if it's an arbitrary access token.
func IsJWT(token string) bool {
	// JWT tokens have exactly 3 parts separated by dots
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}

	// Each part should be base64url encoded
	// Check if each part can be decoded (basic validation)
	for _, part := range parts {
		if part == "" {
			return false
		}

		// Try to decode each part as base64url
		// JWT uses base64url encoding (RawURLEncoding)
		_, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil {
			// Try with padding in case it's standard base64
			_, err = base64.URLEncoding.DecodeString(part)
			if err != nil {
				return false
			}
		}
	}

	return true
}
