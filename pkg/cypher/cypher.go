package cypher

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/openfort-xyz/shield/pkg/random"
)

// ErrAuthenticationFailed is returned by Decrypt when the ciphertext does not
// authenticate under the given key: the key is wrong or the data was altered.
var ErrAuthenticationFailed = errors.New("authentication failed")

// newGCM returns AES-GCM under a base64 key.
func newGCM(key string) (cipher.AEAD, error) {
	keyBytes, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt returns base64(nonce || AES-GCM ciphertext) of plaintext.
func Encrypt(plaintext, key string) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce, err := random.GenerateRandomBytes(gcm.NonceSize())
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plaintext), nil)), nil
}

// Decrypt reverses Encrypt. It fails with ErrAuthenticationFailed when key is
// not the one the text was encrypted under.
func Decrypt(encrypted, key string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	plaintext, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrAuthenticationFailed, err)
	}
	return string(plaintext), nil
}

const keyCheckDomain = "openfort-shield/encryption-key-check/v1"

// KeyCheck returns a value that identifies an encryption key without
// revealing it: hex(HMAC-SHA256(key, domain)). Storing it lets a
// reconstructed key be verified before use, which Shamir combine cannot do.
func KeyCheck(key string) (string, error) {
	keyBytes, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, keyBytes)
	mac.Write([]byte(keyCheckDomain))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyKeyCheck reports in constant time whether key produces keyCheck.
func VerifyKeyCheck(key, keyCheck string) bool {
	got, err := KeyCheck(key)
	if err != nil {
		return false
	}
	return hmac.Equal([]byte(got), []byte(keyCheck))
}

var processKey = func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key) // never fails: crypto/rand aborts the process instead
	return key
}()

// Fingerprint identifies parts within this process. It is keyed with a random
// per-process key, so a leaked fingerprint cannot be used to guess the secrets
// behind it. Only the last part may contain NUL bytes.
func Fingerprint(parts ...string) [sha256.Size]byte {
	mac := hmac.New(sha256.New, processKey)
	mac.Write([]byte(strings.Join(parts, "\x00")))
	return [sha256.Size]byte(mac.Sum(nil))
}
