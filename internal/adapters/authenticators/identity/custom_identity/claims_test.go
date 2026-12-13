package cstmidty

import (
	"context"
	"encoding/base64"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/openfort-xyz/shield/internal/core/domain/provider"
	"github.com/openfort-xyz/shield/pkg/jwk"
)

// A configured audience or issuer must match the token's aud and iss, on both
// the PEM and the JWK path. Unset, any aud and iss are accepted.
func TestIdentify_ChecksConfiguredAudienceAndIssuer(t *testing.T) {
	pubPEM, priv := generateRSAKeyPEM(t)
	b64 := base64.RawURLEncoding.EncodeToString
	jwks := fmt.Sprintf(`{"keys":[{"kty":"RSA","kid":"k","alg":"RS256","use":"sig","n":%q,"e":%q}]}`,
		b64(priv.N.Bytes()), b64(big.NewInt(int64(priv.E)).Bytes()))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(jwks))
	}))
	t.Cleanup(server.Close)
	u, _ := url.Parse(server.URL)
	t.Setenv(jwk.AllowedHostsEnv, u.Host)

	sign := func(aud, iss string) string {
		claims := jwt.MapClaims{"sub": "user-123", "exp": time.Now().Add(time.Hour).Unix()}
		if aud != "" {
			claims["aud"] = aud
		}
		if iss != "" {
			claims["iss"] = iss
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "k"
		signed, err := token.SignedString(priv)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	str := func(s string) *string { return &s }

	cases := []struct {
		name          string
		audience, iss *string
		token         string
		ok            bool
	}{
		{"no checks configured", nil, nil, sign("other-app", "https://other.example.com"), true},
		{"empty checks configured", str(""), str(""), sign("other-app", ""), true},
		{"audience matches", str("my-app"), nil, sign("my-app", ""), true},
		{"audience differs", str("my-app"), nil, sign("other-app", ""), false},
		{"audience missing", str("my-app"), nil, sign("", ""), false},
		{"issuer matches", nil, str("https://issuer.example.com"), sign("", "https://issuer.example.com"), true},
		{"issuer differs", nil, str("https://issuer.example.com"), sign("", "https://other.example.com"), false},
		{"both match", str("my-app"), str("https://issuer.example.com"), sign("my-app", "https://issuer.example.com"), true},
	}
	for _, tc := range cases {
		configs := map[string]*provider.CustomConfig{
			"pem": {PEM: string(pubPEM), KeyType: provider.KeyTypeRSA, Audience: tc.audience, Issuer: tc.iss},
			"jwk": {JWK: server.URL + "/jwks.json", Audience: tc.audience, Issuer: tc.iss},
		}
		for path, cfg := range configs {
			t.Run(tc.name+"/"+path, func(t *testing.T) {
				id, err := NewCustomIdentityFactory(cfg).Identify(context.Background(), tc.token)
				if tc.ok && (err != nil || id.ExternalUserID != "user-123") {
					t.Fatalf("Identify = %q, %v; want user-123", id.ExternalUserID, err)
				}
				if !tc.ok && err == nil {
					t.Fatalf("Identify accepted the token for %q", id.ExternalUserID)
				}
			})
		}
	}
}
