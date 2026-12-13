package api

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type Error struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
	Status  int    `json:"-"`
}

func (e *Error) Error() string {
	return e.Message
}

func RespondWithError(w http.ResponseWriter, err *Error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.Status)
	_ = json.NewEncoder(w).Encode(err)
}

var (
	ErrProjectNotFound = &Error{"Project not found", "PJ_NOT_FOUND", http.StatusNotFound}
	ErrProjectDisabled = &Error{"This project has been disabled. If you believe this is a mistake, contact founders@openfort.io.", "PJ_DISABLED", http.StatusForbidden}

	ErrUnknownProviderType   = &Error{"Unknown provider type", "PV_UNKNOWN", http.StatusBadRequest}
	ErrMissingProvider       = &Error{"Missing provider", "PV_MISSING", http.StatusBadRequest}
	ErrProviderNotFound      = &Error{"Provider not found", "PV_NOT_FOUND", http.StatusNotFound}
	ErrInvalidProviderConfig = &Error{"Invalid provider config", "PV_CFG_INVALID", http.StatusBadRequest}
	ErrJWKURLNotAllowed      = &Error{"JWK URL not allowed: use https on a public host, or ask the operator to allowlist the host in JWK_ALLOWED_HOSTS", "PV_CFG_INVALID", http.StatusBadRequest}
	ErrMissingKeyType        = &Error{"Missing key type", "PV_CFG_INVALID", http.StatusBadRequest}
	ErrProviderAlreadyExists = &Error{"Custom authentication already registered for this project", "PV_EXISTS", http.StatusConflict}
	ErrMissingUserID         = &Error{"Missing user ID", "US_ID_MISSING", http.StatusBadRequest}

	ErrShareChanged            = &Error{"Share changed during update", "SH_CHANGED", http.StatusConflict}
	ErrAmbiguousShareReference = &Error{"Share reference belongs to multiple users", "SH_AMBIGUOUS", http.StatusConflict}
	ErrShareNotFound           = &Error{"Share not found", "SH_NOT_FOUND", http.StatusNotFound}
	ErrShareAlreadyExists      = &Error{"Share already exists", "SH_EXISTS", http.StatusConflict}

	ErrPreRegisterUser = &Error{"Failed to pre-register user", "US_PREREG_FAILED", http.StatusInternalServerError}

	ErrUserNotFound                = &Error{"User not found", "US_NOT_FOUND", http.StatusNotFound}
	ErrExternalUserNotFound        = &Error{"External user not found", "US_EXT_NOT_FOUND", http.StatusNotFound}
	ErrExternalUserAlreadyExists   = &Error{"External user already exists", "US_EXT_EXISTS", http.StatusConflict}
	ErrEncryptionPartRequired      = &Error{"The requested share have project entropy and encryption part is required", "EC_MISSING", http.StatusConflict}
	ErrEncryptionNotConfigured     = &Error{"Encryption not configured", "EC_MISSING", http.StatusConflict}
	ErrJWKPemConflict              = &Error{"JWK and PEM cannot be set at the same time", "PV_CFG_INVALID", http.StatusConflict}
	ErrInvalidPemCertificate       = &Error{"Invalid PEM certificate", "PV_CFG_INVALID", http.StatusBadRequest}
	ErrCookieFieldNameTooLong      = &Error{"Cookie field name must be at most 64 characters", "PV_CFG_INVALID", http.StatusBadRequest}
	ErrProviderClaimTooLong        = &Error{"Audience and issuer must be at most 255 characters", "PV_CFG_INVALID", http.StatusBadRequest}
	ErrInvalidEncryptionPart       = &Error{"Invalid encryption part", "EC_INVALID", http.StatusBadRequest}
	ErrInvalidEncryptionSession    = &Error{"Invalid encryption session", "EC_INVALID", http.StatusBadRequest}
	ErrProjectEntropyImport        = &Error{"Project-entropy shares cannot be imported", "SH_INVALID", http.StatusBadRequest}
	ErrEncryptionPartChanged       = &Error{"Encryption key was rotated during the request, retry with the current encryption part", "EC_ROTATED", http.StatusConflict}
	ErrNoPendingRotation           = &Error{"No pending encryption key rotation; call prepare first", "EC_NO_PENDING", http.StatusConflict}
	ErrRotationExpired             = &Error{"Pending encryption key rotation expired; call prepare again", "EC_ROTATION_EXPIRED", http.StatusConflict}
	ErrPendingAPIKeyNotProven      = &Error{"Commit the API key rotation with the pending key from prepare", "A_PENDING_NOT_PROVEN", http.StatusConflict}
	ErrAPIKeyRotationExpired       = &Error{"Pending API key rotation expired; call prepare again", "A_ROTATION_EXPIRED", http.StatusConflict}
	ErrNoPendingAPIKeyRotation     = &Error{"No pending API key rotation for this key; call prepare again", "A_NO_PENDING", http.StatusConflict}
	ErrPendingAPISecretNotProven   = &Error{"Commit the API secret rotation with the pending secret from prepare", "A_PENDING_NOT_PROVEN", http.StatusConflict}
	ErrAPISecretRotationExpired    = &Error{"Pending API secret rotation expired; call prepare again", "A_ROTATION_EXPIRED", http.StatusConflict}
	ErrNoPendingAPISecretRotation  = &Error{"No pending API secret rotation for this secret; call prepare again", "A_NO_PENDING", http.StatusConflict}
	ErrUnverifiableEncryptionKey   = &Error{"Encryption part cannot be verified: the project has no key check and no project share", "EC_UNVERIFIABLE", http.StatusConflict}
	ErrProjectNotMigrated          = &Error{"Encryption key predates the current key-split scheme and cannot be rotated", "EC_NOT_MIGRATED", http.StatusConflict}
	ErrEncryptionPartAlreadyExists = &Error{"Encryption part already exists", "EC_EXISTS", http.StatusConflict}

	ErrMissingAPIKey         = &Error{"Missing API key", "A_MISSING", http.StatusUnauthorized}
	ErrMissingAPISecret      = &Error{"Missing API secret", "A_MISSING", http.StatusUnauthorized}
	ErrInvalidAPICredentials = &Error{"Invalid API key or API secret", "A_INVALID", http.StatusUnauthorized}
	ErrMissingToken          = &Error{"Missing token", "A_MISSING", http.StatusUnauthorized}
	ErrInvalidToken          = &Error{"Invalid token", "A_INVALID", http.StatusUnauthorized}
	ErrMissingAuthProvider   = &Error{"Missing auth provider", "A_MISSING", http.StatusUnauthorized}
	ErrInvalidAuthProvider   = &Error{"Invalid auth provider", "A_INVALID", http.StatusUnauthorized}
	ErrInvalidServiceToken   = &Error{"Invalid service token", "A_INVALID", http.StatusUnauthorized}

	ErrOTPRequired              = &Error{"OTP is required for this request", "OTP_MISSING", http.StatusPreconditionRequired}
	ErrOTPRateLimitExceeded     = &Error{"Rate limit exceeded to generate OTP", "OTP_RATE_LIMIT", http.StatusTooManyRequests}
	ErrOTPExpired               = &Error{"OTP is expired", "OTP_EXPIRED", http.StatusUnprocessableEntity}
	ErrOTPInvalidated           = &Error{"OTP invalidated after max failed attempts", "OTP_INVALIDATED", http.StatusBadRequest}
	ErrOTPInvalid               = &Error{"Received otp is invalid", "OTP_INVALID", http.StatusBadRequest}
	ErrOTPUserInfoMissing       = &Error{"Missing user information like email or phone number", "OTP_USER_INFO_MISSING", http.StatusBadRequest}
	ErrOTPMissing               = &Error{"OTP was requested but not sent", "OTP_REQUESTED_BUT_NOT_SENT", http.StatusBadRequest}
	ErrProjectDoesntHave2FA     = &Error{"Project doesn't support 2FA", "OTP_NOT_SUPPORTED", http.StatusBadRequest}
	ErrProject2FAAlreadyEnabled = &Error{"Project already has 2FA enabled", "OTP_ALREADY_ENABLED", http.StatusConflict}
	ErrOTPRecordNotFound        = &Error{"OTP record not found for user", "OTP_RECORD_NOT_FOUND", http.StatusNotFound}

	ErrUserContactInformationMismatch = &Error{"User contact information mismatch", "USER_CONTACTS_MISMATCH", http.StatusBadRequest}

	ErrEmailIsInvalid       = &Error{"Provided Email is invalid", "EMAIL_INVALID", http.StatusBadRequest}
	ErrPhoneNumberIsInvalid = &Error{"Provided phone number is invalid", "PHONE_INVALID", http.StatusBadRequest}

	ErrMissingNotificationService = &Error{"Missing notification service", "MISSING_NOTIFICATION_SERV", http.StatusInternalServerError}

	ErrInternal = &Error{"Internal error", "INTERNAL", http.StatusInternalServerError}
)

func ErrBadRequestWithMessage(message string) *Error {
	return &Error{message, "BAD_REQUEST", http.StatusBadRequest}
}

func ErrBodyTooLarge(limit int64) *Error {
	return &Error{fmt.Sprintf("Request body exceeds %d bytes", limit), "BODY_TOO_LARGE", http.StatusRequestEntityTooLarge}
}
