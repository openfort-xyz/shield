package shareapp

import "github.com/openfort-xyz/shield/internal/core/ports/factories"

type options struct {
	key                   factories.KeySource
	preregistration       bool
	recoveryChangeSession string
}

// Option is one input of a request. An empty value is the same as none.
type Option func(*options)

func newOptions(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

func WithEncryptionPart(encryptionPart string) Option {
	return func(o *options) { o.key.Part = encryptionPart }
}

func WithEncryptionSession(encryptionSession string) Option {
	return func(o *options) { o.key.Session = encryptionSession }
}

func WithRecoveryChangeSession(sessionID string) Option {
	return func(o *options) { o.recoveryChangeSession = sessionID }
}

// AsPreregistration marks registration authenticated with the project's API secret.
func AsPreregistration() Option {
	return func(o *options) { o.preregistration = true }
}
