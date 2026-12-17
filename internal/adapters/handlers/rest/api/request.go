package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/openfort-xyz/shield/pkg/logger"
)

// ReadBody reads the request body. It fails with a 413 for a body over the
// server's limit and a 400 otherwise.
func ReadBody(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(r.Body)
	if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return nil, ErrBodyTooLarge(tooLarge.Limit)
	}
	if err != nil {
		return nil, ErrBadRequestWithMessage("failed to read request body")
	}
	return body, nil
}

// Decode reads the request's JSON body.
func Decode[T any](r *http.Request) (*T, error) {
	body, err := ReadBody(r)
	if err != nil {
		return nil, err
	}
	req := new(T)
	if err := json.Unmarshal(body, req); err != nil {
		return nil, ErrBadRequestWithMessage("failed to parse request body")
	}
	return req, nil
}

// Handle adapts fn to an http.Handler: it answers status with fn's result as
// JSON, with no body for nil, or fails with fn's error. It logs one line per
// request.
func Handle(status int, fn func(r *http.Request) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		resp, err := fn(r)
		var body []byte
		if err == nil && resp != nil {
			body, err = json.Marshal(resp)
		}
		if err != nil {
			Fail(w, r, err)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
		logger.New("rest").InfoContext(r.Context(), "request served",
			slog.String("method", r.Method), slog.String("route", Route(r)),
			slog.Int("status", status), slog.Duration("duration", time.Since(start)))
	})
}

// Fail answers the response for err and logs it with its cause: an error when
// it is Shield's failure, a warning when it is the caller's or the caller left.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	apiErr := FromError(err)
	RespondWithError(w, apiErr)

	level := slog.LevelWarn
	if apiErr.Status >= http.StatusInternalServerError && r.Context().Err() == nil {
		level = slog.LevelError
	}
	attrs := []slog.Attr{
		slog.String("method", r.Method), slog.String("route", Route(r)),
		slog.Int("status", apiErr.Status), slog.String("code", apiErr.Code),
	}
	if cause := cmp.Or(apiErr.cause, error(apiErr)); cause != nil {
		attrs = append(attrs, logger.Error(cause))
	}
	logger.New("rest").LogAttrs(r.Context(), level, "request failed", attrs...)
}

// Route returns the template of the matched route. Unlike the path, callers
// cannot make it take new values.
func Route(r *http.Request) string {
	if route := mux.CurrentRoute(r); route != nil {
		if tpl, err := route.GetPathTemplate(); err == nil {
			return tpl
		}
	}
	return "unmatched"
}
