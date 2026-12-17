package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Callers choose the reference in /shares/{reference}, without authenticating
// first. Each must not add series: they are never freed.
func TestMetrics_PathsDoNotAddSeries(t *testing.T) {
	h := newTestHandler(t, &Config{RPS: 0})
	get := func(path string) { h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil)) }

	get("/shares/first")
	before := testutil.CollectAndCount(requestCount)
	for i := range 100 {
		get(fmt.Sprintf("/shares/ref-%d", i))
	}
	if added := testutil.CollectAndCount(requestCount) - before; added != 0 {
		t.Errorf("100 references added %d series, want 0", added)
	}
}

// A flood must neither queue without bound nor fail the readiness probe.
func TestRateLimit_FloodIsRefusedAndHealthzStaysUp(t *testing.T) {
	h := newTestHandler(t, &Config{RPS: 1})
	const flood = 50
	codes := make(chan int, flood)
	start := time.Now()
	for range flood {
		go func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/project", nil))
			codes <- rec.Code
		}()
	}

	refused := 0
	// 10 pass at once and at most 5 more may wait for their turn.
	for range flood - rateLimitBurst - 5 {
		if code := <-codes; code == http.StatusTooManyRequests {
			refused++
		}
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("refusals took %s, want them at once", elapsed)
	}
	if refused == 0 {
		t.Error("no request was refused")
	}

	start = time.Now()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || time.Since(start) > time.Second {
		t.Errorf("healthz during the flood: %d after %s, want 200 at once", rec.Code, time.Since(start))
	}
}

func TestHealthz_SharesOnePingPerSecond(t *testing.T) {
	var pings atomic.Int32
	down := errors.New("connection refused")
	h := healthz(func(context.Context) error { pings.Add(1); return down })
	for range 100 {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"name":"database","status":"unhealthy"`) {
			t.Fatalf("got %d %s, want 503 naming the database", rec.Code, rec.Body)
		}
	}
	if n := pings.Load(); n != 1 {
		t.Errorf("%d pings for 100 checks, want 1", n)
	}
}

// The request ID is repeated in every log line of the request.
func TestRequestID_OversizedIsReplaced(t *testing.T) {
	h := newTestHandler(t, &Config{RPS: 0})
	for _, tt := range []struct {
		id   string
		kept bool
	}{{"caller-id", true}, {strings.Repeat("x", maxRequestIDLen), true}, {strings.Repeat("x", maxRequestIDLen+1), false}, {"", false}} {
		req := httptest.NewRequest(http.MethodGet, "/project", nil)
		req.Header.Set(requestIDHeader, tt.id)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get(requestIDHeader); got == "" || (got == tt.id) != tt.kept {
			t.Errorf("%d-byte request ID answered with %q, kept = %v", len(tt.id), got, tt.kept)
		}
	}
}
