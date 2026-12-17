package sharehdl

import (
	"fmt"
	"testing"

	"github.com/openfort-xyz/shield/internal/core/domain/share"
)

func params(salt string, iterations, length int, digest string) share.EncryptionParameters {
	return share.EncryptionParameters{Salt: salt, Iterations: iterations, Length: length, Digest: digest}
}

func TestUserEntropyLegacySHALengths(t *testing.T) {
	for _, digest := range []string{"SHA-256", "SHA-512"} {
		for _, length := range []int{16, 32, 64, 128, 256, 512} {
			t.Run(fmt.Sprintf("%s/%d", digest, length), func(t *testing.T) {
				s := &Share{Secret: "ciphertext", Entropy: share.EntropyUser, EncryptionParameters: params("salt", 1000, length, digest)}
				if err := validateShare(s); err != nil {
					t.Fatalf("legacy metadata rejected: %v", err)
				}
				if s.Length != length || s.Digest != digest {
					t.Fatal("validation must preserve decryption metadata")
				}
			})
		}
	}
}

func TestUserEntropyRejectsInvalidParameters(t *testing.T) {
	for _, length := range []int{-256, 0, 15, 65, 127, 129, 513} {
		if err := validateUserEntropyParams(params("salt", 1000, length, "SHA-256")); err == nil {
			t.Errorf("accepted invalid length %d", length)
		}
	}
	for _, iterations := range []int{-1, 0} {
		if err := validateUserEntropyParams(params("salt", iterations, 256, "SHA-256")); err == nil {
			t.Errorf("accepted iterations %d", iterations)
		}
	}
	if validateUserEntropyParams(params("", 1000, 256, "SHA-256")) == nil ||
		validateUserEntropyParams(params("salt", 1000, 256, "unsupported")) == nil ||
		validateUserEntropyParams(params("salt", 1000, 256, "argon2")) == nil {
		t.Fatal("accepted invalid salt, digest or Argon2 length")
	}
}
