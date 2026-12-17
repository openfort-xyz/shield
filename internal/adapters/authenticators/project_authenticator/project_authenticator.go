// Package projauth authenticates projects by API key and secret.
package projauth

import (
	"context"
	"errors"
	"time"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
)

// errSecretMismatch covers a wrong secret and a missing or expired pending one.
var errSecretMismatch = errors.New("API secret does not match")

// Authenticator checks one request's API key and secret.
type Authenticator struct {
	lookup            func(ctx context.Context, apiKey string) (*project.Project, error)
	apiKey, apiSecret string
	// pendingSecret checks the secret of a prepared rotation instead of the
	// current one.
	pendingSecret bool
	// allowDisabled lets a disabled project through; only project deletion
	// uses it, so the Openfort API can purge a disabled project.
	allowDisabled bool
}

func NewProjectAuthenticator(repository repositories.ProjectRepository, apiKey, apiSecret string) *Authenticator {
	return &Authenticator{lookup: repository.GetByAPIKey, apiKey: apiKey, apiSecret: apiSecret}
}

// NewProjectAuthenticatorAllowingDisabled is NewProjectAuthenticator that
// also accepts a disabled project.
func NewProjectAuthenticatorAllowingDisabled(repository repositories.ProjectRepository, apiKey, apiSecret string) *Authenticator {
	return &Authenticator{lookup: repository.GetByAPIKey, apiKey: apiKey, apiSecret: apiSecret, allowDisabled: true}
}

// NewPendingProjectAuthenticator authenticates with a project's unexpired
// pending API key (from a prepared rotation) and its API secret.
func NewPendingProjectAuthenticator(repository repositories.ProjectRepository, apiKey, apiSecret string) *Authenticator {
	return &Authenticator{lookup: repository.GetByPendingAPIKey, apiKey: apiKey, apiSecret: apiSecret}
}

// NewPendingSecretProjectAuthenticator authenticates with a project's current
// API key and its unexpired pending API secret (from a prepared rotation).
// Only the secret commit route uses it.
func NewPendingSecretProjectAuthenticator(repository repositories.ProjectRepository, apiKey, apiSecret string) *Authenticator {
	return &Authenticator{lookup: repository.GetByAPIKey, apiKey: apiKey, apiSecret: apiSecret, pendingSecret: true}
}

func (a *Authenticator) Authenticate(ctx context.Context) (*project.Project, error) {
	proj, err := a.lookup(ctx, a.apiKey)
	if err != nil {
		return nil, err
	}

	hash := proj.APISecret
	if a.pendingSecret {
		if proj.PendingAPISecret == nil || proj.PendingAPISecretExpiresAt == nil || !time.Now().Before(*proj.PendingAPISecretExpiresAt) {
			return nil, errSecretMismatch
		}
		hash = *proj.PendingAPISecret
	}
	if !project.SecretMatches(hash, a.apiSecret) {
		return nil, errSecretMismatch
	}

	// After the secret, so only a holder of it learns the project is disabled.
	if proj.DisabledAt != nil && !a.allowDisabled {
		return nil, domainErrors.ErrProjectDisabled
	}
	return proj, nil
}
