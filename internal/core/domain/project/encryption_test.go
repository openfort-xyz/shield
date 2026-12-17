package project

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/pkg/random"
)

func split(t *testing.T) (key string, stored, proj []byte) {
	t.Helper()
	key, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatal(err)
	}
	storedPart, projectPart, err := SplitKey(key)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	return key, decode(t, string(storedPart)), decode(t, string(projectPart))
}

func decode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func encode(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func reconstruct(t *testing.T, stored, proj []byte) (key string, err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Reconstruct panicked: %v", r)
		}
	}()
	return ReconstructKey(StoredPart(encode(stored)), ProjectPart(encode(proj)))
}

func TestReconstructKey_RejectsMalformedProjectPart(t *testing.T) {
	_, stored, proj := split(t)

	sameCoordinate := bytes.Clone(proj)
	sameCoordinate[0] = stored[0]

	tests := []struct {
		name string
		part []byte
	}{
		{"coordinate of the stored part", sameCoordinate},
		{"longer than a part", append(bytes.Clone(proj), 0)},
		{"shorter than a part", proj[:20]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := reconstruct(t, stored, tt.part); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
				t.Fatalf("err = %v, want ErrInvalidEncryptionPart", err)
			}
		})
	}
}

func TestReconstructKey_ValidParts(t *testing.T) {
	key, stored, proj := split(t)

	tests := []struct {
		name   string
		stored []byte
		proj   []byte
	}{
		{"current parts", stored, proj},
		{"legacy 32-byte parts", stored[1:], proj[1:]},
		{"legacy stored part, current project part", stored[1:], proj},
		{"current stored part, legacy project part", stored, proj[1:]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := reconstruct(t, tt.stored, tt.proj)
			if err != nil || got != key {
				t.Fatalf("Reconstruct = %q, %v, want the split key", got, err)
			}
		})
	}
}

// A part on coordinate 0 carries the key itself, so combining it with any
// other part returns that part's bytes.
func TestReconstructKey_RejectsCoordinateZero(t *testing.T) {
	_, stored, proj := split(t)
	_, otherStored, _ := split(t)
	chosen := append([]byte{0}, bytes.Repeat([]byte{7}, 32)...)

	for i, stored := range [][]byte{stored, otherStored} {
		got, err := reconstruct(t, stored, chosen)
		if err == nil && got == encode(chosen[1:]) {
			t.Errorf("stored part %d, project part on coordinate 0: key = the caller's own bytes %q", i, got)
		} else if !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
			t.Errorf("stored part %d, project part on coordinate 0: Reconstruct = %q, %v, want ErrInvalidEncryptionPart", i, got, err)
		}
	}

	if got, err := reconstruct(t, chosen, proj); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
		t.Fatalf("stored part on coordinate 0: Reconstruct = %q, %v, want ErrInvalidEncryptionPart", got, err)
	}
}

// Projects that never migrated encrypt under the key their original library
// rebuilt. These parts and key came from it.
func TestReconstructLegacyKey(t *testing.T) {
	const (
		stored = "V8EvCBBQnSZ5HtB0AQvYDB+i3/RpRo+YuEWZU0hrF5Y="
		proj   = "rYFPKgfMXBq5/HI6/fIOpq3XJGJeK7PWi0Hrf8SZQEI="
		key    = "V8EvCBBQnSZ5HtB0AQvYDB+i3/RpRo+YuEWZU0hrF5Y="
	)
	if got, err := ReconstructLegacyKey(stored, proj); err != nil || got != key {
		t.Errorf("ReconstructLegacyKey = %q, %v, want %q", got, err, key)
	}
	for _, size := range []int{0, 1, 31, 33} {
		if _, err := ReconstructLegacyKey(stored, ProjectPart(encode(make([]byte, size)))); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
			t.Errorf("%d-byte project part: err = %v, want ErrInvalidEncryptionPart", size, err)
		}
	}
	if _, err := ReconstructLegacyKey(stored, "not base64!"); err == nil {
		t.Error("accepted a project part that is not base64")
	}
}
