// Package factories declares what applications and middleware need built.
package factories

import (
	"context"

	"github.com/openfort-xyz/shield/internal/core/domain/authentication"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
)

// KeySource is the caller's half of a project's encryption key: the part
// itself, or a session holding it. A part wins over a session.
type KeySource struct {
	Part    string
	Session string
	Policy  EncryptionSessionPolicy
}

// String names the input the half comes from, so an error about a mismatch
// points at the right one.
func (s KeySource) String() string {
	if s.Part != "" {
		return "encryption part"
	}
	return "encryption session"
}

// EncryptionSessionPolicy is what a session must prove before use. Anything
// but OTPOptional also rules out a bare part.
type EncryptionSessionPolicy uint8

const (
	OTPOptional EncryptionSessionPolicy = iota
	OTPRequired
	OTPOrSignup
)

type EncryptionFactory interface {
	// RebuildKey reconstructs the project's key from the caller's half and
	// consumes the session it came from. When the project stores a key check,
	// a key that does not match it fails with ErrInvalidEncryptionPart. The
	// returned guard holds the key and makes a write persist only if the
	// stored part it used is still current (see sharerepo.checkGuard).
	RebuildKey(ctx context.Context, projectID string, source KeySource) (*share.EncryptionGuard, error)
	// GrantRecoveryChange records the share version read with a verified OTP
	// session, so that session may change how the share is recovered.
	GrantRecoveryChange(ctx context.Context, sessionID, shareID, ciphertext string) error
	// ConsumeRecoveryChange uses up that grant, or fails with
	// ErrOTPVerificationRequired or ErrInvalidEncryptionSession.
	ConsumeRecoveryChange(ctx context.Context, sessionID, shareID, ciphertext string) error
}

type IdentityFactory interface {
	CreateCustomIdentity(ctx context.Context, projectID string) (Identity, error)
	// sessionCookie is the raw Cookie header of a cookie-session request, empty for bearer requests.
	CreateOpenfortIdentity(ctx context.Context, projectID string, authenticationProvider, tokenType *string, sessionCookie string) (Identity, error)
}

type Identity interface {
	GetProviderID() string
	GetCookieFieldName() string
	Identify(ctx context.Context, token string) (authentication.Identity, error)
}
