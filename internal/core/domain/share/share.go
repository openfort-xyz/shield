package share

import (
	"fmt"
	"regexp"

	"github.com/openfort-xyz/shield/internal/core/domain/project"
)

// DefaultReference names a share stored without a reference.
const DefaultReference = "default"

// Entropy is how a share is encrypted, named as callers and the database
// name it.
type Entropy string

const (
	EntropyNone    Entropy = "none"
	EntropyUser    Entropy = "user"
	EntropyProject Entropy = "project"
	EntropyPasskey Entropy = "passkey"
)

// StorageMethodID is a row ID of shld_share_storage_methods.
type StorageMethodID int32

const (
	StorageMethodShield StorageMethodID = iota
	StorageMethodGoogleDrive
	StorageMethodICloud
)

func (s StorageMethodID) IsValid() bool {
	return s >= StorageMethodShield && s <= StorageMethodICloud
}

type StorageMethod struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

// EncryptionParameters describe how the user derived a user-entropy key.
type EncryptionParameters struct {
	Salt       string `json:"salt,omitempty"`
	Iterations int    `json:"iterations,omitempty"`
	Length     int    `json:"length,omitempty"`
	Digest     string `json:"digest,omitempty"`
}

// OrNil returns nil when no parameter is set.
func (p EncryptionParameters) OrNil() *EncryptionParameters {
	if p == (EncryptionParameters{}) {
		return nil
	}
	return &p
}

type PasskeyReference struct {
	PasskeyID  string `json:"passkey_id"`
	PasskeyEnv *PasskeyEnv
}

type PasskeyEnv struct {
	Name      *string `json:"name"`
	OS        *string `json:"os"`
	OSVersion *string `json:"osVersion"`
	Device    *string `json:"device"`
}

var passkeyEnvPattern = regexp.MustCompile(`^name=([^;]+);os=([^;]+);osVersion=([^;]+);device=([^;]+)$`)

// ParsePasskeyEnv reads the form Format stores; nil when s is not in it.
func ParsePasskeyEnv(s *string) *PasskeyEnv {
	if s == nil {
		return nil
	}
	m := passkeyEnvPattern.FindStringSubmatch(*s)
	if m == nil {
		return nil
	}
	return &PasskeyEnv{Name: &m[1], OS: &m[2], OSVersion: &m[3], Device: &m[4]}
}

// Format returns the stored form of the environment, nil for none.
func (e *PasskeyEnv) Format() *string {
	if e == nil {
		return nil
	}
	orUnknown := func(s *string) string {
		if s == nil {
			return "unknown"
		}
		return *s
	}
	s := fmt.Sprintf("name=%s;os=%s;osVersion=%s;device=%s",
		orUnknown(e.Name), orUnknown(e.OS), orUnknown(e.OSVersion), orUnknown(e.Device))
	return &s
}

// RecoveryInfo is how a share can be recovered.
type RecoveryInfo struct {
	Entropy    Entropy
	PasskeyID  *string
	PasskeyEnv *string
}

// EncryptionPart is an encryption session record: the project's half of the
// key, held for one use in the project it was minted for. UserID is the
// external user ID it was minted for.
type EncryptionPart struct {
	EncPart     string `json:"encryption_part"`
	ProjectID   string `json:"project_id"`
	ProviderID  string `json:"provider_id,omitempty"`
	UserID      string `json:"user_id"`
	OTPVerified bool   `json:"otp_verified"`
	SignupOnly  bool   `json:"signup_only,omitempty"`
}

// EncryptionSessionKey is the store key of a session. Session IDs reach the
// store from callers, and OTP records share it, so sessions get their own
// prefix.
func EncryptionSessionKey(sessionID string) string {
	return "encryption_session:" + sessionID
}

type Share struct {
	ID                   string
	Secret               string
	UserID               string
	KeychainID           *string
	Reference            *string
	Entropy              Entropy
	ShareStorageMethodID StorageMethodID
	EncryptionParameters *EncryptionParameters
	PasskeyReference     *PasskeyReference
	// EncryptionGuard, when set, makes persisting this share conditional on
	// the project's stored part being unchanged. Not persisted.
	EncryptionGuard *EncryptionGuard
	ExpectedUpdate  *UpdateState
}

type UpdateState struct {
	Entropy Entropy
	Secret  string
}

// EncryptionGuard records the stored part a project-entropy write encrypted
// under, so the write aborts if a key rotation replaced it in the meantime.
type EncryptionGuard struct {
	ProjectID  string
	StoredPart project.StoredPart
	// Migrated is whether the key came from the current reconstruction. A
	// migration changes the key without changing the stored part, so a write
	// under a pre-migration key also aborts if the project has a successful
	// migration row when the write takes its part-row lock. The
	// zero value is the pre-migration case, so a guard built without it for a
	// migrated project aborts rather than persists.
	Migrated bool
	// Key is the key the write encrypted under. A project can gain a key
	// check after the key was rebuilt without one (rotation prepare); the
	// write then persists only if Key matches it.
	Key string
}

func (s *Share) RequiresEncryption() bool {
	return s.Entropy == EntropyProject
}
