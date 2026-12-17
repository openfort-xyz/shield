// Package memory keeps short-lived secrets in the process, never on disk.
package memory

import (
	"context"
	"sync"
	"time"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
)

// sweepInterval is how often Set drops entries that expired unread.
const sweepInterval = time.Minute

type entry struct {
	value   string
	expires time.Time
}

type store struct {
	mu        sync.Mutex
	entries   map[string]entry
	lastSweep time.Time
}

// New returns an empty store. Everything that reads a key must share the
// instance that set it.
func New() repositories.EncryptionPartsRepository {
	return &store{entries: make(map[string]entry), lastSweep: time.Now()}
}

func (s *store) Get(_ context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[key]
	if !ok || !time.Now().Before(e.expires) {
		return "", domainErrors.ErrDataInDBNotFound
	}
	return e.value, nil
}

func (s *store) Set(_ context.Context, key, value string, ttl time.Duration) error {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.lastSweep) >= sweepInterval {
		for k, e := range s.entries {
			if !now.Before(e.expires) {
				delete(s.entries, k)
			}
		}
		s.lastSweep = now
	}
	s.entries[key] = entry{value: value, expires: now.Add(ttl)}
	return nil
}

func (s *store) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[key]
	delete(s.entries, key)
	if !ok || !time.Now().Before(e.expires) {
		return domainErrors.ErrDataInDBNotFound
	}
	return nil
}
