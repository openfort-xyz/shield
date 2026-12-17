package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
)

type Error struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
	Status  int    `json:"-"`
	cause   error
}

func (e *Error) Error() string {
	return e.Message
}

// Because returns the same response carrying the reason, which Fail logs and
// the caller never sees.
func (e *Error) Because(cause error) *Error {
	withCause := *e
	withCause.cause = cause
	return &withCause
}

func newError(status int, code, message string) *Error {
	return &Error{Message: message, Code: code, Status: status}
}

func RespondWithError(w http.ResponseWriter, err *Error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.Status)
	_ = json.NewEncoder(w).Encode(err)
}

// Errors the transport layer raises itself.
var (
	ErrProviderNotFound       = newError(http.StatusNotFound, "PV_NOT_FOUND", "Provider not found")
	ErrCookieFieldNameTooLong = newError(http.StatusBadRequest, "PV_CFG_INVALID", "Cookie field name must be at most 64 characters")
	ErrProviderClaimTooLong   = newError(http.StatusBadRequest, "PV_CFG_INVALID", "Audience and issuer must be at most 255 characters")

	ErrMissingUserID   = newError(http.StatusBadRequest, "US_ID_MISSING", "Missing user ID")
	ErrPreRegisterUser = newError(http.StatusInternalServerError, "US_PREREG_FAILED", "Failed to pre-register user")

	ErrProjectDisabled       = newError(http.StatusForbidden, "PJ_DISABLED", "This project has been disabled. If you believe this is a mistake, contact founders@openfort.io.")
	ErrMissingAPIKey         = newError(http.StatusUnauthorized, "A_MISSING", "Missing API key")
	ErrMissingAPISecret      = newError(http.StatusUnauthorized, "A_MISSING", "Missing API secret")
	ErrInvalidAPICredentials = newError(http.StatusUnauthorized, "A_INVALID", "Invalid API key or API secret")
	ErrInvalidToken          = newError(http.StatusUnauthorized, "A_INVALID", "Invalid token")
	ErrMissingAuthProvider   = newError(http.StatusUnauthorized, "A_MISSING", "Missing auth provider")
	ErrInvalidAuthProvider   = newError(http.StatusUnauthorized, "A_INVALID", "Invalid auth provider")
	ErrInvalidServiceToken   = newError(http.StatusUnauthorized, "A_INVALID", "Invalid service token")

	ErrServerBusy = newError(http.StatusTooManyRequests, "RATE_LIMIT", "Too many requests, retry later")
	ErrInternal   = newError(http.StatusInternalServerError, "INTERNAL", "Internal error")
)

// fromDomain holds the response for each public domain error.
var fromDomain = map[error]*Error{
	domainErrors.ErrProjectNotFound:            newError(http.StatusNotFound, "PJ_NOT_FOUND", "Project not found"),
	domainErrors.ErrProjectDisabled:            ErrProjectDisabled,
	domainErrors.ErrProjectDoesntHave2FA:       newError(http.StatusBadRequest, "OTP_NOT_SUPPORTED", "Project doesn't support 2FA"),
	domainErrors.ErrProject2FAAlreadyEnabled:   newError(http.StatusConflict, "OTP_ALREADY_ENABLED", "Project already has 2FA enabled"),
	domainErrors.ErrPendingAPIKeyNotProven:     newError(http.StatusConflict, "A_PENDING_NOT_PROVEN", "Commit the API key rotation with the pending key from prepare"),
	domainErrors.ErrAPIKeyRotationExpired:      newError(http.StatusConflict, "A_ROTATION_EXPIRED", "Pending API key rotation expired; call prepare again"),
	domainErrors.ErrNoPendingAPIKeyRotation:    newError(http.StatusConflict, "A_NO_PENDING", "No pending API key rotation for this key; call prepare again"),
	domainErrors.ErrAPIKeyRevoked:              ErrInvalidAPICredentials,
	domainErrors.ErrPendingAPISecretNotProven:  newError(http.StatusConflict, "A_PENDING_NOT_PROVEN", "Commit the API secret rotation with the pending secret from prepare"),
	domainErrors.ErrAPISecretRotationExpired:   newError(http.StatusConflict, "A_ROTATION_EXPIRED", "Pending API secret rotation expired; call prepare again"),
	domainErrors.ErrNoPendingAPISecretRotation: newError(http.StatusConflict, "A_NO_PENDING", "No pending API secret rotation for this secret; call prepare again"),
	domainErrors.ErrAPISecretRevoked:           ErrInvalidAPICredentials,

	domainErrors.ErrNoProviderSpecified:   newError(http.StatusBadRequest, "PV_MISSING", "Missing provider"),
	domainErrors.ErrProviderMismatch:      newError(http.StatusBadRequest, "PV_CFG_INVALID", "Invalid provider config"),
	domainErrors.ErrKeyTypeNotSpecified:   newError(http.StatusBadRequest, "PV_CFG_INVALID", "Missing key type"),
	domainErrors.ErrInvalidProviderConfig: newError(http.StatusBadRequest, "PV_CFG_INVALID", "Invalid provider config"),
	domainErrors.ErrJWKURLNotAllowed:      newError(http.StatusBadRequest, "PV_CFG_INVALID", "JWK URL not allowed: use https on a public host, or ask the operator to allowlist the host in JWK_ALLOWED_HOSTS"),
	domainErrors.ErrUnknownProviderType:   newError(http.StatusBadRequest, "PV_UNKNOWN", "Unknown provider type"),
	domainErrors.ErrProviderAlreadyExists: newError(http.StatusConflict, "PV_EXISTS", "Custom authentication already registered for this project"),
	domainErrors.ErrProviderNotFound:      ErrProviderNotFound,
	domainErrors.ErrJWKPemConflict:        newError(http.StatusConflict, "PV_CFG_INVALID", "JWK and PEM cannot be set at the same time"),
	domainErrors.ErrInvalidPemCertificate: newError(http.StatusBadRequest, "PV_CFG_INVALID", "Invalid PEM certificate"),

	domainErrors.ErrEncryptionPartNotFound:      newError(http.StatusConflict, "EC_MISSING", "Encryption not configured"),
	domainErrors.ErrEncryptionPartAlreadyExists: newError(http.StatusConflict, "EC_EXISTS", "Encryption part already exists"),
	domainErrors.ErrEncryptionPartRequired:      newError(http.StatusConflict, "EC_MISSING", "The requested share have project entropy and encryption part is required"),
	domainErrors.ErrInvalidEncryptionPart:       newError(http.StatusBadRequest, "EC_INVALID", "Invalid encryption part"),
	domainErrors.ErrInvalidEncryptionSession:    newError(http.StatusBadRequest, "EC_INVALID", "Invalid encryption session"),
	domainErrors.ErrEncryptionPartChanged:       newError(http.StatusConflict, "EC_ROTATED", "Encryption key was rotated during the request, retry with the current encryption part"),
	domainErrors.ErrNoPendingRotation:           newError(http.StatusConflict, "EC_NO_PENDING", "No pending encryption key rotation; call prepare first"),
	domainErrors.ErrRotationExpired:             newError(http.StatusConflict, "EC_ROTATION_EXPIRED", "Pending encryption key rotation expired; call prepare again"),
	domainErrors.ErrProjectNotMigrated:          newError(http.StatusConflict, "EC_NOT_MIGRATED", "Encryption key predates the current key-split scheme and cannot be rotated"),
	domainErrors.ErrUnverifiableEncryptionKey:   newError(http.StatusConflict, "EC_UNVERIFIABLE", "Encryption part cannot be verified: the project has no key check and no project share"),

	domainErrors.ErrShareChanged:            newError(http.StatusConflict, "SH_CHANGED", "Share changed during update"),
	domainErrors.ErrAmbiguousShareReference: newError(http.StatusConflict, "SH_AMBIGUOUS", "Share reference belongs to multiple users"),
	domainErrors.ErrShareNotFound:           newError(http.StatusNotFound, "SH_NOT_FOUND", "Share not found"),
	domainErrors.ErrShareAlreadyExists:      newError(http.StatusConflict, "SH_EXISTS", "Share already exists"),
	domainErrors.ErrProjectEntropyImport:    newError(http.StatusBadRequest, "SH_INVALID", "Project-entropy shares cannot be imported"),
	domainErrors.ErrUserNotFound:            newError(http.StatusNotFound, "US_NOT_FOUND", "User not found"),

	domainErrors.ErrOTPVerificationRequired:          newError(http.StatusPreconditionRequired, "OTP_MISSING", "OTP is required for this request"),
	domainErrors.ErrOTPRateLimitExceeded:             newError(http.StatusTooManyRequests, "OTP_RATE_LIMIT", "Rate limit exceeded to generate OTP"),
	domainErrors.ErrOTPExpired:                       newError(http.StatusUnprocessableEntity, "OTP_EXPIRED", "OTP is expired"),
	domainErrors.ErrOTPInvalidated:                   newError(http.StatusBadRequest, "OTP_INVALIDATED", "OTP invalidated after max failed attempts"),
	domainErrors.ErrOTPInvalid:                       newError(http.StatusBadRequest, "OTP_INVALID", "Received otp is invalid"),
	domainErrors.ErrOTPMissing:                       newError(http.StatusBadRequest, "OTP_REQUESTED_BUT_NOT_SENT", "OTP was requested but not sent"),
	domainErrors.ErrEmailIsInvalid:                   newError(http.StatusBadRequest, "EMAIL_INVALID", "Provided Email is invalid"),
	domainErrors.ErrPhoneNumberIsInvalid:             newError(http.StatusBadRequest, "PHONE_INVALID", "Provided phone number is invalid"),
	domainErrors.ErrMissingNotificationService:       newError(http.StatusInternalServerError, "MISSING_NOTIFICATION_SERV", "Missing notification service"),
	domainErrors.ErrUserContactInformationMismatch:   newError(http.StatusBadRequest, "USER_CONTACTS_MISMATCH", "User contact information mismatch"),
	domainErrors.ErrNoUserContactInformationProvided: newError(http.StatusBadRequest, "OTP_USER_INFO_MISSING", "Missing user information like email or phone number"),
}

// FromError returns the response for err: an *Error as is, a public domain
// error's response, or ErrInternal for anything else.
func FromError(err error) *Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	e, ok := fromDomain[domainErrors.Public(err)]
	if !ok {
		e = ErrInternal
	}
	return e.Because(err)
}

func ErrBadRequestWithMessage(message string) *Error {
	return newError(http.StatusBadRequest, "BAD_REQUEST", message)
}

func ErrBodyTooLarge(limit int64) *Error {
	return newError(http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", fmt.Sprintf("Request body exceeds %d bytes", limit))
}
