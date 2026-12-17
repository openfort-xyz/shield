package ofidty

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/openfort-xyz/shield/pkg/contexter"

	"github.com/openfort-xyz/shield/internal/core/domain/authentication"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"
	"github.com/openfort-xyz/shield/pkg/jwk"

	"github.com/openfort-xyz/shield/internal/core/domain/provider"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// httpClient instruments calls to the Openfort IAM API, so they become client
// spans and propagate the trace context via W3C headers. Every call goes to
// one host, so it keeps more than the default 2 idle connections per host.
var httpClient = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 64
	return &http.Client{Timeout: time.Minute, Transport: otelhttp.NewTransport(t)}
}()

type OpenfortIdentityFactory struct {
	publishableKey string
	baseURL        string
	providerID     string

	authenticationProvider *string
	tokenType              *string
	// sessionCookie is the raw Cookie header of a cookie-session request. It is
	// forwarded as-is so the cookie name (and its __Secure- prefix) stays the API's concern.
	sessionCookie string
}

var _ factories.Identity = (*OpenfortIdentityFactory)(nil)

func NewOpenfortIdentityFactory(config *Config, providerConfig *provider.OpenfortConfig, authenticationProvider, tokenType *string, sessionCookie string) factories.Identity {
	return &OpenfortIdentityFactory{
		publishableKey:         providerConfig.PublishableKey,
		providerID:             providerConfig.ProviderID,
		baseURL:                config.OpenfortBaseURL,
		authenticationProvider: authenticationProvider,
		tokenType:              tokenType,
		sessionCookie:          sessionCookie,
	}
}

func (o *OpenfortIdentityFactory) GetProviderID() string {
	return o.providerID
}

func (o *OpenfortIdentityFactory) GetCookieFieldName() string {
	return ""
}

func (o *OpenfortIdentityFactory) Identify(ctx context.Context, token string) (authentication.Identity, error) {
	var externalUserID string
	var err error
	switch {
	case o.sessionCookie != "":
		externalUserID, err = o.session(ctx, "Cookie", o.sessionCookie)
	case o.authenticationProvider != nil && o.tokenType != nil:
		return o.thirdParty(ctx, token, *o.authenticationProvider, *o.tokenType)
	case !jwk.IsJWT(token):
		externalUserID, err = o.session(ctx, "Authorization", "Bearer "+token)
	default:
		// The key is the tenant's input, so it must stay one path segment.
		externalUserID, err = jwk.Validate(token, []string{o.baseURL + "/iam/v1/" + url.PathEscape(o.publishableKey) + "/jwks.json"})
	}
	return authentication.Identity{ExternalUserID: externalUserID}, err
}

// call sends a JSON request to the IAM API and decodes its answer into out.
func (o *OpenfortIdentityFactory) call(ctx context.Context, method, path string, headers map[string]string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, o.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", contexter.GetRequestID(ctx))
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%w: %d from %s", domainErrors.ErrUnexpectedStatusCode, resp.StatusCode, path)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// session resolves the user from the API's get-session, authenticated by either an
// Authorization bearer header or the end user's forwarded Cookie header.
func (o *OpenfortIdentityFactory) session(ctx context.Context, credentialHeader, credential string) (string, error) {
	var response struct {
		Session struct {
			ExpiresAt string `json:"expiresAt"`
		} `json:"session"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	err := o.call(ctx, http.MethodGet, "/iam/v2/auth/get-session",
		map[string]string{credentialHeader: credential, "x-project-key": o.publishableKey}, nil, &response)
	if err != nil {
		return "", err
	}
	expiresAt, err := time.Parse(time.RFC3339, response.Session.ExpiresAt)
	if err != nil {
		return "", fmt.Errorf("failed to parse expires_at: %w", err)
	}
	if time.Now().After(expiresAt) {
		return "", domainErrors.ErrSessionExpired
	}
	return response.User.ID, nil
}

func (o *OpenfortIdentityFactory) thirdParty(ctx context.Context, token, authenticationProvider, tokenType string) (authentication.Identity, error) {
	body, err := json.Marshal(map[string]string{"provider": authenticationProvider, "token": token, "tokenType": tokenType})
	if err != nil {
		return authentication.Identity{}, err
	}
	var response struct {
		ID string `json:"id"`
		// UserID is the ID the Openfort API gives SDKs for this user; ID is the
		// player ID that shares are stored under.
		UserID string `json:"userId"`
	}
	err = o.call(ctx, http.MethodPost, "/iam/v1/oauth/third_party",
		map[string]string{"Authorization": "Bearer " + o.publishableKey}, body, &response)
	return authentication.Identity{ExternalUserID: response.ID, AltExternalUserID: response.UserID}, err
}
