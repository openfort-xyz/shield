// Package errors holds Shield's sentinel errors. Public ones may be named to
// an API caller (api.FromError maps each to its response); the rest are
// reported to callers as ErrInternal.
package errors

import "errors"

type publicError struct{ msg string }

func (e *publicError) Error() string { return e.msg }

func public(msg string) error { return &publicError{msg} }

// Public reduces err to the public sentinel it wraps, or ErrInternal.
func Public(err error) error {
	if err == nil {
		return nil
	}
	if p, ok := errors.AsType[*publicError](err); ok {
		return p
	}
	return ErrInternal
}

var (
	ErrInternal = public("internal error")

	ErrProjectNotFound            = public("project not found")
	ErrProjectDisabled            = public("project is disabled")
	ErrProjectDoesntHave2FA       = public("project doesn't have 2FA enabled")
	ErrProject2FAAlreadyEnabled   = public("project already has 2FA enabled")
	ErrPendingAPIKeyNotProven     = public("commit must be authenticated with the pending API key")
	ErrAPIKeyRotationExpired      = public("pending API key rotation expired")
	ErrNoPendingAPIKeyRotation    = public("no pending API key rotation")
	ErrAPIKeyRevoked              = public("API key was rotated")
	ErrPendingAPISecretNotProven  = public("commit must be authenticated with the pending API secret")
	ErrAPISecretRotationExpired   = public("pending API secret rotation expired")
	ErrNoPendingAPISecretRotation = public("no pending API secret rotation")
	ErrAPISecretRevoked           = public("API secret was rotated")

	ErrNoProviderSpecified   = public("no provider specified")
	ErrProviderMismatch      = public("provider mismatch")
	ErrKeyTypeNotSpecified   = public("key type not specified")
	ErrInvalidProviderConfig = public("invalid provider config")
	ErrJWKURLNotAllowed      = public("JWK URL not allowed")
	ErrUnknownProviderType   = public("unknown provider type")
	ErrProviderAlreadyExists = public("custom authentication already registered for this project")
	ErrProviderNotFound      = public("custom authentication not found")
	ErrJWKPemConflict        = public("jwk and pem cannot be set at the same time")
	ErrInvalidPemCertificate = public("invalid PEM certificate")

	// ErrEncryptionPartNotFound means the project has no encryption key.
	ErrEncryptionPartNotFound      = public("encryption part not found")
	ErrEncryptionPartAlreadyExists = public("encryption part already exists")
	ErrEncryptionPartRequired      = public("encryption part is required")
	ErrInvalidEncryptionPart       = public("invalid encryption part")
	ErrInvalidEncryptionSession    = public("invalid encryption session")
	ErrEncryptionPartChanged       = public("encryption part changed during request")
	ErrNoPendingRotation           = public("no pending encryption key rotation")
	ErrRotationExpired             = public("pending encryption key rotation expired")
	ErrProjectNotMigrated          = public("project encryption key is not migrated yet")
	ErrUnverifiableEncryptionKey   = public("encryption part cannot be verified: the project has no key check and no project share")

	ErrShareChanged            = public("share changed during update")
	ErrAmbiguousShareReference = public("share reference belongs to multiple users")
	ErrShareNotFound           = public("share not found")
	ErrShareAlreadyExists      = public("share already exists")
	ErrProjectEntropyImport    = public("project-entropy shares cannot be imported")
	ErrUserNotFound            = public("user not found")

	ErrOTPVerificationRequired          = public("otp verification required")
	ErrOTPRateLimitExceeded             = public("rate limit exceeded")
	ErrOTPExpired                       = public("otp was expired")
	ErrOTPInvalidated                   = public("otp invalidated after max failed attempts")
	ErrOTPInvalid                       = public("received otp is invalid")
	ErrOTPMissing                       = public("otp is missing")
	ErrEmailIsInvalid                   = public("email is invalid")
	ErrPhoneNumberIsInvalid             = public("phone number is invalid")
	ErrMissingNotificationService       = public("cannot generate OTP because notification service is absent")
	ErrUserContactInformationMismatch   = public("user contact information mismatch")
	ErrNoUserContactInformationProvided = public("no user contact information provided")
)

// Not public.
var (
	ErrDatabaseUnavailable      = errors.New("database unavailable")
	ErrKeychainNotFound         = errors.New("keychain not found")
	ErrUserContactNotFound      = errors.New("user contact information not found")
	ErrDataInDBNotFound         = errors.New("data in DB not found")
	ErrReconstructedKeyMismatch = errors.New("reconstructed key mismatch")
	ErrProjectPartRequired      = errors.New("project part is required")
	ErrDatabasePartRequired     = errors.New("database part is required")
	ErrFailedToSplitKey         = errors.New("failed to split key")
	ErrProviderNotConfigured    = errors.New("provider not configured")
	ErrProviderConfigMismatch   = errors.New("provider config mismatch")
	ErrProviderMisconfigured    = errors.New("provider misconfigured")
	ErrUnexpectedStatusCode     = errors.New("unexpected status code")
	ErrCertTypeNotSupported     = errors.New("certificate type not supported")
	ErrSessionExpired           = errors.New("session expired")
	ErrInvalidToken             = errors.New("invalid token")
)
