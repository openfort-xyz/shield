package project

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/openfort-xyz/shield/pkg/cypher"
)

type Project struct {
	ID             string
	Name           string
	APIKey         string
	APISecret      string
	EncryptionPart string
	Enable2FA      bool
	// SMSRateLimit and EmailRateLimit are set by GetWithRateLimit only.
	SMSRateLimit   int64
	EmailRateLimit int64
	// PendingAPISecret is the bcrypt hash of a prepared, not yet committed,
	// replacement API secret; it only authenticates the secret commit route.
	PendingAPISecret          *string
	PendingAPISecretExpiresAt *time.Time
	// DisabledAt is set when Openfort disables the project; every
	// project-authenticated route except project deletion then refuses it.
	DisabledAt *time.Time
}

type RateLimit struct {
	ProjectID            string
	SMSRequestsPerHour   int64
	EmailRequestsPerHour int64
}

// APISecretBytes returns the bytes an API secret is bcrypt-hashed as: new
// secrets are hex-encoded 32 bytes, legacy secrets are UUIDs used as is.
func APISecretBytes(apiSecret string) []byte {
	if decoded, err := hex.DecodeString(apiSecret); err == nil {
		return decoded
	}
	return []byte(apiSecret)
}

// ponytail: cleared when full; an LRU if one process ever sees more live secrets.
const maxVerified = 10_000

// verified holds fingerprints of (stored hash, secret) pairs that passed bcrypt, so
// a secret costs one bcrypt per process, not one per check. A rotated secret
// has a new stored hash and misses. Failures are never stored.
var (
	verifiedMu sync.Mutex
	verified   = map[[sha256.Size]byte]struct{}{}
)

// SecretMatches reports whether apiSecret is the one stored as hash.
func SecretMatches(hash, apiSecret string) bool {
	key := cypher.Fingerprint(hash, apiSecret)
	verifiedMu.Lock()
	_, ok := verified[key]
	verifiedMu.Unlock()
	if ok {
		return true
	}

	if bcrypt.CompareHashAndPassword([]byte(hash), APISecretBytes(apiSecret)) != nil {
		return false
	}

	verifiedMu.Lock()
	defer verifiedMu.Unlock()
	if len(verified) >= maxVerified {
		clear(verified)
	}
	verified[key] = struct{}{}
	return true
}
