package project

import (
	"encoding/base64"
	"time"

	sss "github.com/openfort-xyz/shamir-secret-sharing-go"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
)

// StoredPart is the half of a project's encryption key that Shield stores.
type StoredPart string

// ProjectPart is the half of a project's encryption key the project holds.
// It is a distinct type from StoredPart because combining the two in the
// wrong order, or with a part from another split, silently yields a key
// nobody holds.
type ProjectPart string //nolint:revive // "project part" is the domain term; project.Part would be ambiguous next to StoredPart

// KeyCheck identifies an encryption key without revealing it.
type KeyCheck string

// EncryptionKey is a project's stored encryption state. KeyCheck is nil for
// keys created before key checks existed; such keys cannot be verified.
type EncryptionKey struct {
	Part     StoredPart
	KeyCheck *KeyCheck
}

// PendingEncryptionKey is a prepared, not yet committed, replacement key.
type PendingEncryptionKey struct {
	Part      StoredPart
	KeyCheck  KeyCheck
	ExpiresAt time.Time
}

// EncryptedShare is a project-entropy share's ciphertext.
type EncryptedShare struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

// EncryptionKeyRotation is a project's encryption state as seen by a
// rotation, read under a lock on the project's encryption part rows.
type EncryptionKeyRotation struct {
	Current  EncryptionKey
	Pending  *PendingEncryptionKey
	Migrated bool
}

// PreparedRotation is what preparing a rotation stores: the pending key, and
// the current key's check (set for keys that predate key checks).
type PreparedRotation struct {
	Pending         PendingEncryptionKey
	CurrentKeyCheck KeyCheck
}

// CommittedRotation is what committing a rotation stores: the new current
// key and every project share re-encrypted under it.
type CommittedRotation struct {
	Key    EncryptionKey
	Shares []EncryptedShare
}

// PrepareRotationFunc decides a rotation's pending key. loadShares returns
// the project's live project-entropy shares.
type PrepareRotationFunc func(state EncryptionKeyRotation, loadShares func() ([]EncryptedShare, error)) (*PreparedRotation, error)

// CommitRotationFunc decides a rotation's outcome; nil means nothing to change.
type CommitRotationFunc func(state EncryptionKeyRotation, shares []EncryptedShare) (*CommittedRotation, error)

// APIKeyRotation is a project's API-key state as seen by a rotation commit,
// read under a lock on the project row. The secret is a bcrypt hash.
type APIKeyRotation struct {
	APIKey           string
	APISecretHash    string
	PendingAPIKey    *string
	PendingExpiresAt *time.Time
}

// CommitAPIKeyRotationFunc decides whether the pending key replaces the
// current one.
type CommitAPIKeyRotationFunc func(state APIKeyRotation) (swap bool, err error)

// APISecretRotation is a project's API-secret state as seen by a rotation
// commit, read under a lock on the project row. Secrets are bcrypt hashes.
type APISecretRotation struct {
	APIKey           string
	APISecretHash    string
	PendingHash      *string
	PendingExpiresAt *time.Time
}

// CheckAPISecretFunc vets a request's credentials against the project row
// read under lock: they may have been rotated since the request authenticated.
type CheckAPISecretFunc func(state APISecretRotation) error

// StillCurrent fails with ErrAPIKeyRevoked or ErrAPISecretRevoked when the
// key or secret a request authenticated with is no longer the project's.
func StillCurrent(apiKey, apiSecret string) CheckAPISecretFunc {
	return func(state APISecretRotation) error {
		if apiKey != state.APIKey {
			return domainErrors.ErrAPIKeyRevoked
		}
		if !SecretMatches(state.APISecretHash, apiSecret) {
			return domainErrors.ErrAPISecretRevoked
		}
		return nil
	}
}

// CommitAPISecretRotationFunc decides whether the pending secret replaces
// the current one.
type CommitAPISecretRotationFunc func(state APISecretRotation) (swap bool, err error)

const (
	maxSplitAttempts = 5
	// partLength is a coordinate byte followed by one byte per byte of the
	// 32-byte key.
	partLength = 33
)

// SplitKey splits a base64 encryption key into Shield's and the project's
// half, after checking that the halves rebuild it.
func SplitKey(key string) (StoredPart, ProjectPart, error) {
	rawKey, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return "", "", err
	}
	for range maxSplitAttempts {
		parts, err := sss.Split(2, 2, rawKey)
		if err != nil {
			return "", "", err
		}
		if len(parts) != 2 {
			return "", "", domainErrors.ErrFailedToSplitKey
		}
		storedPart := StoredPart(base64.StdEncoding.EncodeToString(parts[0]))
		projectPart := ProjectPart(base64.StdEncoding.EncodeToString(parts[1]))
		if rebuilt, err := ReconstructKey(storedPart, projectPart); err == nil && rebuilt == key {
			return storedPart, projectPart, nil
		}
	}
	return "", "", domainErrors.ErrFailedToSplitKey
}

// ReconstructKey rebuilds a key from its halves. It cannot tell a wrong half
// from the right one; only the key check or a decryption can.
func ReconstructKey(storedPart StoredPart, projectPart ProjectPart) (string, error) {
	rawStored, rawProject, err := decodeParts(storedPart, projectPart)
	if err != nil {
		return "", err
	}
	// Old keys were stored without their coordinate byte.
	if len(rawStored) == partLength-1 {
		rawStored = append([]byte{1}, rawStored...)
	}
	if len(rawProject) == partLength-1 {
		rawProject = append([]byte{2}, rawProject...)
	}

	// Combine panics on two parts with the same coordinate and indexes past the
	// end of a part shorter than the first. A part on coordinate 0 is the key
	// itself, so combining it would ignore the other part.
	if len(rawStored) != partLength || len(rawProject) != partLength ||
		rawStored[0] == rawProject[0] || rawStored[0] == 0 || rawProject[0] == 0 {
		return "", domainErrors.ErrInvalidEncryptionPart
	}
	combined, err := sss.Combine([][]byte{rawStored, rawProject})
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(combined), nil
}

// ReconstructLegacyKey rebuilds the key of a project that never migrated to
// ReconstructKey's scheme. That scheme combined its halves at coordinates 0
// and 1, and interpolating at 0 returns the value at 0: the key is the stored
// half alone.
func ReconstructLegacyKey(storedPart StoredPart, projectPart ProjectPart) (string, error) {
	rawStored, rawProject, err := decodeParts(storedPart, projectPart)
	if err != nil {
		return "", err
	}
	if len(rawStored) != len(rawProject) {
		return "", domainErrors.ErrInvalidEncryptionPart
	}
	return string(storedPart), nil
}

func decodeParts(storedPart StoredPart, projectPart ProjectPart) (rawStored, rawProject []byte, err error) {
	if rawStored, err = base64.StdEncoding.DecodeString(string(storedPart)); err != nil {
		return nil, nil, err
	}
	rawProject, err = base64.StdEncoding.DecodeString(string(projectPart))
	return rawStored, rawProject, err
}
