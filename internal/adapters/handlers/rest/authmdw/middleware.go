package authmdw

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	projauth "github.com/openfort-xyz/shield/internal/adapters/authenticators/project_authenticator"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/internal/core/ports/services"
	"github.com/openfort-xyz/shield/pkg/contexter"
)

const (
	TokenHeader             = "Authorization" //nolint:gosec
	AuthProviderHeader      = "X-Auth-Provider"
	APIKeyHeader            = "X-API-Key"    //nolint:gosec
	APISecretHeader         = "X-API-Secret" //nolint:gosec
	OpenfortProviderHeader  = "X-Openfort-Provider"
	OpenfortTokenTypeHeader = "X-Openfort-Token-Type" //nolint:gosec
	UserIDHeader            = "X-User-ID"

	AuthenticationTypeCustom   = "custom"
	AuthenticationTypeOpenfort = "openfort"
)

type Middleware struct {
	projectRepo repositories.ProjectRepository
	users       repositories.UserRepository
	projects    services.ProjectService
	identities  factories.IdentityFactory
}

func New(projectRepo repositories.ProjectRepository, users repositories.UserRepository, projects services.ProjectService, identities factories.IdentityFactory) *Middleware {
	return &Middleware{projectRepo: projectRepo, users: users, projects: projects, identities: identities}
}

// authenticated runs next with the context auth returns, or answers its error.
func authenticated(next http.Handler, auth func(r *http.Request) (context.Context, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, err := auth(r)
		if err != nil {
			api.Fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type newProjectAuthenticator func(repo repositories.ProjectRepository, apiKey, apiSecret string) *projauth.Authenticator

// AuthenticateAPISecret authenticates the project's API key and secret and
// refuses a disabled project.
func (m *Middleware) AuthenticateAPISecret(next http.Handler) http.Handler {
	return m.authenticateProject(next, projauth.NewProjectAuthenticator)
}

// AuthenticateAPISecretAllowingDisabled is AuthenticateAPISecret that also
// accepts a disabled project. Only project deletion uses it.
func (m *Middleware) AuthenticateAPISecretAllowingDisabled(next http.Handler) http.Handler {
	return m.authenticateProject(next, projauth.NewProjectAuthenticatorAllowingDisabled)
}

func (m *Middleware) authenticateProject(next http.Handler, newAuthenticator newProjectAuthenticator) http.Handler {
	return authenticated(next, func(r *http.Request) (context.Context, error) {
		ctx, err := m.withProject(r, newAuthenticator)
		if err != nil {
			return nil, err
		}
		return ctx, readBodyThenRecheck(r, func() error {
			again, err := m.withProject(r, newAuthenticator)
			if err == nil && contexter.GetProjectID(again) != contexter.GetProjectID(ctx) {
				err = api.ErrInvalidAPICredentials
			}
			return err
		})
	})
}

// withProject authenticates the request's API key and secret with the first
// authenticator that accepts them, and returns a context holding the project
// and both credentials.
func (m *Middleware) withProject(r *http.Request, newAuthenticators ...newProjectAuthenticator) (context.Context, error) {
	apiKey := r.Header.Get(APIKeyHeader)
	if apiKey == "" {
		return nil, api.ErrMissingAPIKey
	}
	apiSecret := r.Header.Get(APISecretHeader)
	if apiSecret == "" {
		return nil, api.ErrMissingAPISecret
	}

	var refused error
	for _, newAuthenticator := range newAuthenticators {
		proj, err := newAuthenticator(m.projectRepo, apiKey, apiSecret).Authenticate(r.Context())
		if err == nil {
			ctx := contexter.WithProjectID(r.Context(), proj.ID)
			ctx = contexter.WithAPIKey(ctx, apiKey)
			return contexter.WithAPISecret(ctx, apiSecret), nil
		}
		if errors.Is(err, domainErrors.ErrProjectDisabled) {
			return nil, err
		}
		refused = err
	}
	return nil, api.ErrInvalidAPICredentials.Because(refused)
}

// readBodyThenRecheck reads the whole (capped) body and then runs recheck, so
// a request that held its body back while credentials were rotated or the
// project was disabled or deleted is judged by the state after it arrived.
// The handler gets the buffered body.
func readBodyThenRecheck(r *http.Request, recheck func() error) error {
	body, err := api.ReadBody(r)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return recheck()
}

// AuthenticateAPIKeyRotationCommit accepts a project's pending API key (from
// a prepared rotation) or its current API key, each with the API secret, and
// records which key was presented. Committing with the pending key proves
// the caller received it.
func (m *Middleware) AuthenticateAPIKeyRotationCommit(next http.Handler) http.Handler {
	return authenticated(next, func(r *http.Request) (context.Context, error) {
		return m.withProject(r, projauth.NewPendingProjectAuthenticator, projauth.NewProjectAuthenticator)
	})
}

// AuthenticateAPISecretRotationCommit accepts the current API key with the
// project's pending API secret (from a prepared rotation) or its current
// one, and records both. Committing with the pending secret proves the caller
// received it. The pending secret authenticates nothing else.
func (m *Middleware) AuthenticateAPISecretRotationCommit(next http.Handler) http.Handler {
	return authenticated(next, func(r *http.Request) (context.Context, error) {
		return m.withProject(r, projauth.NewPendingSecretProjectAuthenticator, projauth.NewProjectAuthenticator)
	})
}

// PreRegisterUser resolves the user an API-secret caller names in headers.
func (m *Middleware) PreRegisterUser(next http.Handler) http.Handler {
	return authenticated(next, func(r *http.Request) (context.Context, error) {
		userID := r.Header.Get(UserIDHeader)
		if userID == "" {
			return nil, api.ErrMissingUserID
		}
		projectID := contexter.GetProjectID(r.Context())
		identity, err := m.identity(r, projectID, nil, nil, "")
		if err != nil {
			return nil, err
		}
		usr, err := m.users.GetOrCreate(r.Context(), projectID, userID, identity.GetProviderID())
		if err != nil {
			return nil, api.ErrPreRegisterUser.Because(err)
		}
		return contexter.WithUserID(r.Context(), usr.ID), nil
	})
}

// identity builds the identity the X-Auth-Provider header asks for. The
// arguments after projectID apply to Openfort only.
func (m *Middleware) identity(r *http.Request, projectID string, provider, tokenType *string, sessionCookie string) (identity factories.Identity, err error) {
	switch r.Header.Get(AuthProviderHeader) {
	case "":
		return nil, api.ErrMissingAuthProvider
	case AuthenticationTypeCustom:
		identity, err = m.identities.CreateCustomIdentity(r.Context(), projectID)
	case AuthenticationTypeOpenfort:
		identity, err = m.identities.CreateOpenfortIdentity(r.Context(), projectID, provider, tokenType, sessionCookie)
	default:
		return nil, api.ErrInvalidAuthProvider
	}
	if err != nil {
		return nil, api.ErrInvalidAuthProvider.Because(err)
	}
	return identity, nil
}

// AuthenticateUser authenticates an end user of an enabled project.
func (m *Middleware) AuthenticateUser(next http.Handler) http.Handler {
	return authenticated(next, func(r *http.Request) (context.Context, error) {
		apiKey := r.Header.Get(APIKeyHeader)
		if apiKey == "" {
			return nil, api.ErrMissingAPIKey
		}
		if r.Header.Get(AuthProviderHeader) == "" {
			return nil, api.ErrMissingAuthProvider
		}
		proj, err := m.liveProject(r, apiKey)
		if err != nil {
			return nil, err
		}

		// Cookie-session projects reach us same-origin under the customer's delegated
		// host: the browser attaches the session cookie and there is no bearer token.
		var sessionCookie string
		if r.Header.Get(AuthProviderHeader) == AuthenticationTypeOpenfort && r.Header.Get(TokenHeader) == "" {
			sessionCookie = r.Header.Get("Cookie")
		}
		identity, err := m.identity(r, proj.ID, optionalHeader(r, OpenfortProviderHeader), optionalHeader(r, OpenfortTokenTypeHeader), sessionCookie)
		if err != nil {
			return nil, err
		}
		// A cookie-session identity validates the forwarded Cookie header itself.
		var token string
		if sessionCookie == "" {
			if token = userToken(r, identity.GetCookieFieldName()); token == "" {
				return nil, api.ErrInvalidToken
			}
		}

		who, err := identity.Identify(r.Context(), token)
		if err == nil && who.ExternalUserID == "" {
			// Every user the provider fails to name would share one account.
			err = errors.New("auth provider returned no user ID")
		}
		if err != nil {
			return nil, api.ErrInvalidToken.Because(err)
		}
		usr, err := m.users.GetOrCreate(r.Context(), proj.ID, who.ExternalUserID, identity.GetProviderID())
		if err != nil {
			return nil, api.ErrInvalidToken.Because(err)
		}
		err = readBodyThenRecheck(r, func() error {
			again, err := m.liveProject(r, apiKey)
			if err == nil && again.ID != proj.ID {
				err = api.ErrInvalidAPICredentials
			}
			return err
		})

		ctx := contexter.WithUserID(r.Context(), usr.ID)
		ctx = contexter.WithProjectID(ctx, proj.ID)
		ctx = contexter.WithExternalUserID(ctx, who.ExternalUserID)
		ctx = contexter.WithAltExternalUserID(ctx, who.AltExternalUserID)
		return contexter.WithProviderID(ctx, identity.GetProviderID()), err
	})
}

// liveProject returns the enabled project with apiKey.
func (m *Middleware) liveProject(r *http.Request, apiKey string) (*project.Project, error) {
	proj, err := m.projects.GetByAPIKey(r.Context(), apiKey)
	if err != nil {
		return nil, api.ErrInvalidAPICredentials.Because(err)
	}
	if proj.DisabledAt != nil {
		return nil, api.ErrProjectDisabled
	}
	return proj, nil
}

// userToken returns the token of a "<scheme> <token>" Authorization header or,
// for a project that configures a cookie field, of that cookie. It returns ""
// when the token is missing, and for a request carrying both, since which one
// to obey would be ambiguous.
func userToken(r *http.Request, cookieField string) string {
	header := r.Header.Get(TokenHeader)
	if cookieField == "" {
		_, token, _ := strings.Cut(header, " ")
		if strings.Contains(token, " ") {
			return ""
		}
		return token
	}
	cookie, err := r.Cookie(cookieField)
	if header != "" || err != nil {
		return ""
	}
	return cookie.Value
}

func optionalHeader(r *http.Request, name string) *string {
	if value := r.Header.Get(name); value != "" {
		return &value
	}
	return nil
}
