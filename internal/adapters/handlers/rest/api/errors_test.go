package api

import (
	"errors"
	"fmt"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"net/http"
	"testing"
)

// Clients branch on the status and code of errors.
func TestFromError(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{domainErrors.ErrInvalidEncryptionPart, http.StatusBadRequest, "EC_INVALID"},
		{domainErrors.ErrNoPendingRotation, http.StatusConflict, "EC_NO_PENDING"},
		{domainErrors.ErrRotationExpired, http.StatusConflict, "EC_ROTATION_EXPIRED"},
		{domainErrors.ErrProjectNotMigrated, http.StatusConflict, "EC_NOT_MIGRATED"},
		{domainErrors.ErrUnverifiableEncryptionKey, http.StatusConflict, "EC_UNVERIFIABLE"},
		{domainErrors.ErrPendingAPIKeyNotProven, http.StatusConflict, "A_PENDING_NOT_PROVEN"},
		{domainErrors.ErrAPIKeyRotationExpired, http.StatusConflict, "A_ROTATION_EXPIRED"},
		{domainErrors.ErrNoPendingAPIKeyRotation, http.StatusConflict, "A_NO_PENDING"},
		{domainErrors.ErrPendingAPISecretNotProven, http.StatusConflict, "A_PENDING_NOT_PROVEN"},
		{domainErrors.ErrAPISecretRotationExpired, http.StatusConflict, "A_ROTATION_EXPIRED"},
		{domainErrors.ErrNoPendingAPISecretRotation, http.StatusConflict, "A_NO_PENDING"},
		{domainErrors.ErrAPISecretRevoked, http.StatusUnauthorized, "A_INVALID"},
		{domainErrors.ErrEncryptionPartChanged, http.StatusConflict, "EC_ROTATED"},
		{domainErrors.ErrEncryptionPartNotFound, http.StatusConflict, "EC_MISSING"},
		{domainErrors.ErrProjectEntropyImport, http.StatusBadRequest, "SH_INVALID"},
		{domainErrors.ErrAmbiguousShareReference, http.StatusConflict, "SH_AMBIGUOUS"},
		{errors.New("connection refused"), http.StatusInternalServerError, "INTERNAL"},
		{fmt.Errorf("wrapped: %w", domainErrors.ErrRotationExpired), http.StatusConflict, "EC_ROTATION_EXPIRED"},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			got := FromError(tt.err)
			if got.Status != tt.status || got.Code != tt.code {
				t.Errorf("FromError(%v) = %d %s, want %d %s", tt.err, got.Status, got.Code, tt.status, tt.code)
			}
		})
	}
}
