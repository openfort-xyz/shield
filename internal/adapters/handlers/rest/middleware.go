package rest

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/logger"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/time/rate"
)

const (
	requestIDHeader = "X-Request-ID"
	flowNameHeader  = "X-Openfort-Flow-Name"

	// maxBodyBytes covers the largest legitimate body, a bulk encryption lookup
	// of 100 IDs of up to 255 characters each, with room for JSON escaping.
	maxBodyBytes = 256 << 10
	// maxRequestIDLen and maxFlowNameLen bound caller-chosen values that end up
	// in every log line and in span names.
	maxRequestIDLen = 128
	maxFlowNameLen  = 64

	// rateLimitBurst requests pass at once; later ones wait their turn for at
	// most rateLimitMaxWait, which leaves half the default WriteTimeout to
	// answer. Anything that would wait longer is refused right away, so a flood
	// cannot queue requests without bound.
	rateLimitBurst   = 10
	rateLimitMaxWait = 5 * time.Second
)

var (
	requestCount = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total number of HTTP requests",
	}, []string{"method", "path", "status"})
	requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "Histogram of response time for handler in seconds",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "path", "status"})
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach the connection.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// recordMetrics labels requests with the route template, never the path: a
// label per caller-chosen share reference would grow memory without bound.
func recordMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)

		labels := []string{r.Method, api.Route(r), strconv.Itoa(sw.status)}
		requestCount.WithLabelValues(labels...).Inc()
		requestDuration.WithLabelValues(labels...).Observe(time.Since(start).Seconds())
	})
}

// nameFlow renames the server span to the iframe's flow name (such as
// "embedded.create"), which Grafana shows as the trace's label.
func nameFlow(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := r.Header.Get(flowNameHeader); name != "" && len(name) <= maxFlowNameLen {
			trace.SpanFromContext(r.Context()).SetName(name)
		}
		next.ServeHTTP(w, r)
	})
}

// extendWriteDeadline lets the route named name run for d past the
// server-wide WriteTimeout, after which net/http drops the response and
// closes the connection.
func extendWriteDeadline(name string, d time.Duration) mux.MiddlewareFunc {
	log := logger.New("deadline_middleware")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if route := mux.CurrentRoute(r); route != nil && route.GetName() == name {
				if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d)); err != nil {
					log.WarnContext(r.Context(), "could not extend write deadline", slog.String("route", name), logger.Error(err))
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// limitRate admits rps requests per second, every one when rps is zero.
// Health checks are exempt, so a flood cannot fail the readiness probe and
// take the pod out of service.
func limitRate(rps int) mux.MiddlewareFunc {
	limiter := rate.NewLimiter(rate.Limit(rps), rateLimitBurst)
	return func(next http.Handler) http.Handler {
		if rps == 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if api.Route(r) != routeHealthz {
				ctx, cancel := context.WithTimeout(r.Context(), rateLimitMaxWait)
				err := limiter.Wait(ctx)
				cancel()
				if err != nil {
					w.Header().Set("Retry-After", "1")
					api.Fail(w, r, api.ErrServerBusy)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// prepare sets the request ID and JSON content type and caps the body. The
// cap applies when the body is read, so authentication still answers first.
func prepare(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get(requestIDHeader)
		if requestID == "" || len(requestID) > maxRequestIDLen {
			requestID = uuid.Must(uuid.NewV7()).String()
		}
		w.Header().Set(requestIDHeader, requestID)
		w.Header().Set("Content-Type", "application/json")
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r.WithContext(contexter.WithRequestID(r.Context(), requestID)))
	})
}
