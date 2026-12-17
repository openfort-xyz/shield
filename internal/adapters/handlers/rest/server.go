package rest

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/authmdw"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/projecthdl"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/sharehdl"
	"github.com/openfort-xyz/shield/internal/applications/projectapp"
	"github.com/openfort-xyz/shield/internal/applications/shareapp"
	"github.com/openfort-xyz/shield/internal/core/ports/factories"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/internal/core/ports/services"
	"github.com/openfort-xyz/shield/pkg/logger"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/cors"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gorilla/mux/otelmux"
)

const (
	routeHealthz = "/healthz"
	// routeDeleteProject names DELETE /project, whose hard delete can outlive
	// the server-wide WriteTimeout.
	routeDeleteProject = "delete-project"
	// deleteProjectWriteMargin leaves time to write the response, including
	// the error response when the delete hits projecthdl.DeleteProjectTimeout.
	deleteProjectWriteMargin = 15 * time.Second
	// maxHeaderBytes bounds what one request can make Shield hold and log.
	maxHeaderBytes = 64 << 10
)

// Server is the REST server for the shield API
type Server struct {
	config     *Config
	projectApp *projectapp.ProjectApplication
	shareApp   *shareapp.ShareApplication
	users      repositories.UserRepository
	auth       *authmdw.Middleware
	pingDB     func(ctx context.Context) error
	server     *http.Server
	logger     *slog.Logger
}

// New creates a new REST server. pingDB reports whether the database answers.
func New(cfg *Config,
	projectApp *projectapp.ProjectApplication,
	shareApp *shareapp.ShareApplication,
	projectRepo repositories.ProjectRepository,
	userRepo repositories.UserRepository,
	projectService services.ProjectService,
	identityFactory factories.IdentityFactory,
	pingDB func(ctx context.Context) error) *Server {
	return &Server{
		config:     cfg,
		projectApp: projectApp,
		shareApp:   shareApp,
		users:      userRepo,
		auth:       authmdw.New(projectRepo, userRepo, projectService, identityFactory),
		pingDB:     pingDB,
		server: &http.Server{
			Addr:              fmt.Sprintf(":%d", cfg.Port),
			MaxHeaderBytes:    maxHeaderBytes,
			ReadHeaderTimeout: cfg.ReadTimeout,
			ReadTimeout:       cfg.ReadTimeout,
			WriteTimeout:      cfg.WriteTimeout,
			IdleTimeout:       cfg.IdleTimeout,
		},
		logger: logger.New("rest_server"),
	}
}

// Handler builds the server's HTTP handler: routes, middleware and CORS.
func (s *Server) Handler() http.Handler {
	r := mux.NewRouter()
	r.Use(
		// First, so the span covers the rest and trace context is extracted
		// before anything reads the request.
		otelmux.Middleware("shield"),
		nameFlow,
		recordMetrics,
		extendWriteDeadline(routeDeleteProject, projecthdl.DeleteProjectTimeout+deleteProjectWriteMargin),
		limitRate(s.config.RPS),
		prepare,
	)

	project := projecthdl.New(s.projectApp)
	shares := sharehdl.New(s.shareApp)
	// handle registers fn behind auth (nil for none), answering status.
	handle := func(method, path string, auth mux.MiddlewareFunc, status int, fn func(*http.Request) (any, error)) *mux.Route {
		h := api.Handle(status, fn)
		if auth != nil {
			h = auth(h)
		}
		return r.Handle(path, h).Methods(method)
	}
	secret, user := s.auth.AuthenticateAPISecret, s.auth.AuthenticateUser
	service := authmdw.AuthenticateServiceToken(s.config.ServiceToken)

	r.HandleFunc(routeHealthz, healthz(s.pingDB)).Methods(http.MethodGet)
	handle("POST", "/register", nil, 201, project.CreateProject)
	// Only lists the available methods, so it needs no authentication.
	handle("GET", "/storage-methods", nil, 200, shares.GetShareStorageMethods)

	handle("GET", "/project", secret, 200, project.GetProject)
	// A disabled project can still be deleted, so the Openfort API can purge it.
	handle("DELETE", "/project", s.auth.AuthenticateAPISecretAllowingDisabled, 204, project.DeleteProject).Name(routeDeleteProject)
	handle("POST", "/project/otp", secret, 200, project.RequestOTP)
	handle("GET", "/project/providers", secret, 200, project.GetProviders)
	handle("POST", "/project/providers", secret, 200, project.AddProviders)
	handle("GET", "/project/providers/{provider}", secret, 200, project.GetProvider)
	handle("PUT", "/project/providers/{provider}", secret, 200, project.UpdateProvider)
	handle("DELETE", "/project/providers/{provider}", secret, 200, project.DeleteProvider)
	handle("POST", "/project/encrypt", secret, 200, project.EncryptProjectShares)
	handle("POST", "/project/encryption-session", secret, 200, project.RegisterEncryptionSession)
	handle("POST", "/project/encryption-key", secret, 200, project.RegisterEncryptionKey)
	handle("POST", "/project/enable-2fa", secret, 200, project.Enable2FA)
	handle("POST", "/project/rotate-encryption-key/prepare", secret, 200, project.PrepareEncryptionKeyRotation)
	handle("POST", "/project/rotate-encryption-key/commit", secret, 200, project.CommitEncryptionKeyRotation)
	handle("POST", "/project/rotate-api-key/prepare", secret, 200, project.PrepareAPIKeyRotation)
	handle("POST", "/project/rotate-api-secret/prepare", secret, 200, project.PrepareAPISecretRotation)
	// The commits authenticate with the pending credential, or the current one.
	handle("POST", "/project/rotate-api-key/commit", s.auth.AuthenticateAPIKeyRotationCommit, 200, project.CommitAPIKeyRotation)
	handle("POST", "/project/rotate-api-secret/commit", s.auth.AuthenticateAPISecretRotationCommit, 200, project.CommitAPISecretRotation)

	handle("POST", "/internal/projects/disable", service, 204, project.DisableProject)
	handle("POST", "/internal/projects/enable", service, 204, project.EnableProject)

	handle("POST", "/user", secret, 201, createUser(s.users))
	handle("POST", "/admin/preregister", func(next http.Handler) http.Handler {
		return secret(s.auth.PreRegisterUser(next))
	}, 201, shares.PreRegisterShare)

	handle("GET", "/keychain", user, 200, shares.Keychain)
	handle("GET", "/shares", user, 200, shares.GetShare)
	handle("POST", "/shares", user, 201, shares.RegisterShare)
	handle("PUT", "/shares", user, 200, shares.UpdateShare)
	handle("DELETE", "/shares", user, 204, shares.DeleteShare)
	// Before /shares/{reference}, which would take "encryption" as a reference.
	handle("GET", "/shares/encryption", user, 200, shares.GetShareEncryption)
	handle("GET", "/shares/{reference}", user, 200, shares.GetShareByReference)
	handle("DELETE", "/shares/{reference}", user, 204, shares.DeleteShare)
	handle("POST", "/shares/encryption/reference/bulk", secret, 200, shares.GetSharesEncryptionForReferences)
	handle("POST", "/shares/encryption/user/bulk", secret, 200, shares.GetSharesEncryptionForUsers)
	handle("GET", "/shares/migration/export/{reference}", secret, 200, shares.ExportShare)
	handle("POST", "/shares/migration/import", secret, 201, shares.ImportShare)

	return cors.New(cors.Options{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions},
		AllowedHeaders: append([]string{
			"Access-Control-Allow-Origin",
			"Content-Type",
			authmdw.TokenHeader,
			authmdw.APIKeyHeader,
			authmdw.APISecretHeader,
			authmdw.AuthProviderHeader,
			authmdw.OpenfortProviderHeader,
			authmdw.OpenfortTokenTypeHeader,
			sharehdl.EncryptionPartHeader,
			sharehdl.EncryptionSessionHeader,
			requestIDHeader,
			// Sent by the iframe on every call of a flow: W3C trace context, the
			// flow name, and attributes only the API reads.
			"traceparent",
			flowNameHeader,
			"X-Openfort-User-Id",
			"X-Openfort-Chain-Id",
		}, strings.Split(s.config.CORSExtraAllowedHeaders, ",")...),
		MaxAge: s.config.CORSMaxAge,
	}).Handler(r)
}

// Start serves the API until Stop, and /metrics on its own port, which must
// not be exposed publicly: it has no authentication.
func (s *Server) Start(ctx context.Context) error {
	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())
	metricsServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", s.config.MetricsPort),
		Handler:           metricsMux,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		s.logger.InfoContext(ctx, "starting metrics server", slog.String("address", metricsServer.Addr))
		s.logger.ErrorContext(ctx, "metrics server stopped", logger.Error(metricsServer.ListenAndServe()))
	}()

	s.server.Handler = s.Handler()
	s.logger.InfoContext(ctx, "starting server", slog.String("address", s.server.Addr))
	return s.server.ListenAndServe()
}

// Stop stops the REST server gracefully
func (s *Server) Stop(ctx context.Context) error {
	return s.server.Shutdown(ctx)
}
