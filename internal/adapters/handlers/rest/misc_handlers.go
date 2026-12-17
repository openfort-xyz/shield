package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/logger"
)

type healthStatus struct {
	Status string        `json:"status"`
	At     string        `json:"at"`
	Checks []healthCheck `json:"checks"`
}

type healthCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// healthz reports whether the database answers. It pings at most once a
// second: the route is public and not rate limited, so a flood must not reach
// the connection pool.
func healthz(ping func(ctx context.Context) error) http.HandlerFunc {
	var (
		mu     sync.Mutex
		at     time.Time
		status string
	)
	return func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		if time.Since(at) > time.Second {
			// Not the caller's context: its cancellation says nothing about the
			// database, and the result is shared.
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			status = "healthy"
			if err := ping(ctx); err != nil {
				status = "unhealthy"
				logger.New("healthz").ErrorContext(ctx, "database unavailable", logger.Error(err))
			}
			cancel()
			at = time.Now()
		}
		resp := healthStatus{
			Status: status,
			At:     at.UTC().Format(time.RFC3339),
			Checks: []healthCheck{{Name: "database", Status: status}},
		}
		mu.Unlock()

		if resp.Status != "healthy" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(resp)
	}
}

type createUserRequest struct {
	ExternalUserID string `json:"external_user_id"`
	ProviderID     string `json:"provider_id"`
}

type createUserResponse struct {
	UserID string `json:"user_id"`
}

func createUser(users repositories.UserRepository) func(r *http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		req, err := api.Decode[createUserRequest](r)
		if err != nil {
			return nil, err
		}
		if req.ExternalUserID == "" {
			return nil, api.ErrBadRequestWithMessage("external_user_id is required")
		}
		if req.ProviderID == "" {
			return nil, api.ErrBadRequestWithMessage("provider_id is required")
		}
		usr, err := users.GetOrCreate(r.Context(), contexter.GetProjectID(r.Context()), req.ExternalUserID, req.ProviderID)
		if err != nil {
			return nil, err
		}
		return createUserResponse{UserID: usr.ID}, nil
	}
}
