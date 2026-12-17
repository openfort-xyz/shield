// Package di builds the server from its environment.
package di

import (
	"sync"
	"time"

	"github.com/openfort-xyz/shield/internal/adapters/authenticators/identity"
	ofidty "github.com/openfort-xyz/shield/internal/adapters/authenticators/identity/openfort_identity"
	"github.com/openfort-xyz/shield/internal/adapters/encryption"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest"
	"github.com/openfort-xyz/shield/internal/adapters/notifications"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/memory"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/keychainrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/notificationsrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/projectrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/providerrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/sharerepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/usercontactrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/userrepo"
	"github.com/openfort-xyz/shield/internal/applications/projectapp"
	"github.com/openfort-xyz/shield/internal/applications/shareapp"
	"github.com/openfort-xyz/shield/internal/core/services/projectsvc"
	"github.com/openfort-xyz/shield/internal/core/services/sharesvc"
	"github.com/openfort-xyz/shield/pkg/otp"
)

const projectCacheTTL = 60 * time.Second

// ProvideSQL returns the process's SQL client, so everything shares one
// connection pool.
var ProvideSQL = sync.OnceValues(func() (*sql.Client, error) {
	cfg, err := sql.GetConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return sql.New(cfg)
})

// ProvideRESTServer builds the server. Its parts share one instance of each
// store: the project service owns the API-key cache, so a rotation's eviction
// must reach the auth middleware, and encryption sessions set by the project
// application are read by the share application.
func ProvideRESTServer() (*rest.Server, error) {
	restConfig, err := rest.GetConfigFromEnv()
	if err != nil {
		return nil, err
	}
	openfortConfig, err := ofidty.GetConfigFromEnv()
	if err != nil {
		return nil, err
	}
	notifier, err := notifications.New()
	if err != nil {
		return nil, err
	}
	db, err := ProvideSQL()
	if err != nil {
		return nil, err
	}

	projects, providers, users, shares := projectrepo.New(db), providerrepo.New(db), userrepo.New(db), sharerepo.New(db)
	sessions := memory.New()
	encryptionFactory := encryption.NewEncryptionFactory(sessions, projects)
	projectService := projectsvc.New(projects, projectCacheTTL)

	projectApp := projectapp.New(projectService, projects, providers, shares, notificationsrepo.New(db), usercontactrepo.New(db),
		encryptionFactory, sessions, otp.New(sessions, otp.DefaultConfig, otp.RealClock{}), notifier, projectapp.NewRequestTracker(otp.RealClock{}))
	shareApp := shareapp.New(sharesvc.New(shares, keychainrepo.New(db)), shares, projects, users, encryptionFactory)

	return rest.New(restConfig, projectApp, shareApp, projects, users, projectService,
		identity.NewIdentityFactory(openfortConfig, providers), db.Ping), nil
}
