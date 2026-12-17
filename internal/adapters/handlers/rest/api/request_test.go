package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/pkg/logger/logtest"
)

// Every request leaves one record, an error only when Shield failed, and the
// cause reaches the log but never the caller.
func TestHandle_LogsOncePerRequest(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		status   int
		severity string
		cause    string
	}{
		{"served", nil, http.StatusOK, "INFO", ""},
		{"missing share", fmt.Errorf("reference %q: %w", "ref-1", domainErrors.ErrShareNotFound), http.StatusNotFound, "WARNING", `reference "ref-1": share not found`},
		{"refused token", ErrInvalidToken.Because(errors.New("token is expired")), http.StatusUnauthorized, "WARNING", "token is expired"},
		{"repository failure", errors.New("connection refused"), http.StatusInternalServerError, "ERROR", "connection refused"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := logtest.Start(slog.LevelInfo)
			defer logs.Stop()
			rec := httptest.NewRecorder()
			Handle(http.StatusOK, func(*http.Request) (any, error) { return nil, tt.err }).
				ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			records := logs.Records()
			if len(records) != 1 || records[0].Severity != tt.severity {
				t.Fatalf("records = %v, want one %s", records, tt.severity)
			}
			if got := records[0].Attr("error"); got != tt.cause {
				t.Errorf("logged error = %q, want %q", got, tt.cause)
			}
			if tt.cause != "" && strings.Contains(rec.Body.String(), tt.cause) {
				t.Errorf("response %q exposes the cause", rec.Body)
			}
		})
	}
}
