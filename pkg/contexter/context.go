// Package contexter carries what a request authenticated as in its context.
// Getters return "" for a value that was not set.
package contexter

import "context"

type key int

const (
	requestID key = iota
	projectID
	apiKey
	apiSecret
	userID
	providerID
	externalUserID
	altExternalUserID
)

func get(ctx context.Context, k key) string {
	value, _ := ctx.Value(k).(string)
	return value
}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestID, id)
}

func GetRequestID(ctx context.Context) string { return get(ctx, requestID) }

func WithProjectID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, projectID, id)
}

func GetProjectID(ctx context.Context) string { return get(ctx, projectID) }

// WithAPIKey records the API key the request authenticated with.
func WithAPIKey(ctx context.Context, value string) context.Context {
	return context.WithValue(ctx, apiKey, value)
}

func GetAPIKey(ctx context.Context) string { return get(ctx, apiKey) }

// WithAPISecret records the API secret the request authenticated with; never
// log it.
func WithAPISecret(ctx context.Context, value string) context.Context {
	return context.WithValue(ctx, apiSecret, value)
}

func GetAPISecret(ctx context.Context) string { return get(ctx, apiSecret) }

func WithUserID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, userID, id)
}

func GetUserID(ctx context.Context) string { return get(ctx, userID) }

func WithProviderID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, providerID, id)
}

func GetProviderID(ctx context.Context) string { return get(ctx, providerID) }

// WithExternalUserID records the ID the auth provider names the user by.
func WithExternalUserID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, externalUserID, id)
}

func GetExternalUserID(ctx context.Context) string { return get(ctx, externalUserID) }

// WithAltExternalUserID records a second ID the auth provider issues for the
// authenticated user.
func WithAltExternalUserID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, altExternalUserID, id)
}

func GetAltExternalUserID(ctx context.Context) string { return get(ctx, altExternalUserID) }
