package projectsvc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"

	"github.com/google/uuid"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/internal/core/ports/services"
	"golang.org/x/crypto/bcrypt"
)

type cacheEntry struct {
	project   *project.Project
	expiresAt time.Time
}

type service struct {
	repo     repositories.ProjectRepository
	cost     int
	cache    map[string]*cacheEntry
	cacheMu  sync.RWMutex
	cacheTTL time.Duration
	// evictions counts API-key evictions; a lookup that started before one
	// must not cache what it read, or it could re-cache a revoked key.
	evictions uint64
}

var _ services.ProjectService = (*service)(nil)

func New(repo repositories.ProjectRepository, cacheTTL time.Duration) services.ProjectService {
	return &service{
		repo:     repo,
		cost:     bcrypt.DefaultCost,
		cache:    make(map[string]*cacheEntry),
		cacheTTL: cacheTTL,
	}
}

func (s *service) Create(ctx context.Context, name string, enable2fa bool) (*project.Project, error) {
	apiSecret, secretHash, err := s.newAPISecret()
	if err != nil {
		return nil, err
	}

	proj := &project.Project{
		Name:      name,
		APIKey:    uuid.NewString(),
		APISecret: secretHash,
		Enable2FA: enable2fa,
	}

	err = s.repo.Create(ctx, proj)
	if err != nil {
		return nil, err
	}

	proj.APISecret = apiSecret
	return proj, nil
}

// newAPISecret returns a random API secret (hex-encoded 32 bytes) and the
// bcrypt hash that is stored in its place.
func (s *service) newAPISecret() (secret, hash string, err error) {
	secretBytes := make([]byte, 32)
	if _, err := rand.Read(secretBytes); err != nil {
		return "", "", err
	}
	hashed, err := bcrypt.GenerateFromPassword(secretBytes, s.cost)
	if err != nil {
		return "", "", err
	}
	return hex.EncodeToString(secretBytes), string(hashed), nil
}

func (s *service) GetByAPIKey(ctx context.Context, apiKey string) (*project.Project, error) {
	s.cacheMu.RLock()
	entry, ok := s.cache[apiKey]
	if ok && time.Now().Before(entry.expiresAt) {
		s.cacheMu.RUnlock()
		return entry.project, nil
	}
	evictions := s.evictions
	s.cacheMu.RUnlock()

	if ok {
		s.cacheMu.Lock()
		if s.cache[apiKey] == entry {
			delete(s.cache, apiKey)
		}
		s.cacheMu.Unlock()
	}

	proj, err := s.repo.GetByAPIKey(ctx, apiKey)
	if err != nil {
		return nil, err
	}

	s.cacheMu.Lock()
	if s.evictions == evictions {
		s.cache[apiKey] = &cacheEntry{
			project:   proj,
			expiresAt: time.Now().Add(s.cacheTTL),
		}
	}
	s.cacheMu.Unlock()

	return proj, nil
}

func (s *service) SetDisabled(ctx context.Context, apiKey string, disabled bool) error {
	if err := s.repo.SetDisabled(ctx, apiKey, disabled); err != nil {
		return err
	}

	// The cache is per process: other replicas keep serving the cached
	// project until their entry expires (cacheTTL).
	s.evict(apiKey)
	return nil
}

func (s *service) evict(apiKey string) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	delete(s.cache, apiKey)
	s.evictions++
}

func (s *service) PrepareAPIKeyRotation(ctx context.Context, projectID, presentedKey, presentedSecret string, expiresAt time.Time) (string, error) {
	apiKey := uuid.NewString()
	if err := s.repo.SetPendingAPIKey(ctx, projectID, apiKey, expiresAt, project.StillCurrent(presentedKey, presentedSecret)); err != nil {
		return "", err
	}
	return apiKey, nil
}

// CommitAPIKeyRotation decides under the project row lock, so a secret
// commit that landed after authentication revokes presentedSecret here too.
func (s *service) CommitAPIKeyRotation(ctx context.Context, projectID, presentedKey, presentedSecret string) (string, bool, error) {
	var oldKey string
	committed := false
	err := s.repo.CommitAPIKeyRotation(ctx, projectID, func(state project.APIKeyRotation) (bool, error) {
		if !project.SecretMatches(state.APISecretHash, presentedSecret) {
			return false, domainErrors.ErrAPISecretRevoked
		}
		pending := state.PendingAPIKey != nil && state.PendingExpiresAt != nil
		expired := pending && time.Now().After(*state.PendingExpiresAt)
		switch {
		case pending && !expired && *state.PendingAPIKey == presentedKey:
			oldKey, committed = state.APIKey, true
			return true, nil
		case expired && *state.PendingAPIKey == presentedKey:
			return false, domainErrors.ErrAPIKeyRotationExpired
		case presentedKey != state.APIKey:
			return false, domainErrors.ErrNoPendingAPIKeyRotation
		case pending && !expired:
			return false, domainErrors.ErrPendingAPIKeyNotProven
		case expired:
			return false, domainErrors.ErrAPIKeyRotationExpired
		default:
			return false, nil
		}
	})
	if err != nil {
		return "", false, err
	}

	if committed {
		// The cache is per process: other replicas keep accepting the old
		// key on cached routes until their entry expires (cacheTTL).
		s.evict(oldKey)
	}
	return presentedKey, committed, nil
}

// PrepareAPISecretRotation re-checks the presented key and secret under the
// project row lock: a request that authenticated just before a commit must not
// mint a new secret from the one that commit revoked.
func (s *service) PrepareAPISecretRotation(ctx context.Context, projectID, presentedKey, presentedSecret string, expiresAt time.Time) (string, error) {
	secret, hash, err := s.newAPISecret()
	if err != nil {
		return "", err
	}
	if err := s.repo.SetPendingAPISecret(ctx, projectID, hash, expiresAt, project.StillCurrent(presentedKey, presentedSecret)); err != nil {
		return "", err
	}
	return secret, nil
}

// CommitAPISecretRotation decides under the project row lock, so a concurrent
// prepare or commit cannot change the state between the check and the swap.
// The API-key cache needs no eviction: the secret check never reads it.
func (s *service) CommitAPISecretRotation(ctx context.Context, projectID, presentedKey, presentedSecret string) (bool, error) {
	committed := false
	err := s.repo.CommitAPISecretRotation(ctx, projectID, func(state project.APISecretRotation) (bool, error) {
		if presentedKey != state.APIKey {
			return false, domainErrors.ErrAPIKeyRevoked
		}
		pending := state.PendingHash != nil && state.PendingExpiresAt != nil
		expired := pending && time.Now().After(*state.PendingExpiresAt)
		isPending := pending && project.SecretMatches(*state.PendingHash, presentedSecret)
		switch {
		case isPending && !expired:
			committed = true
			return true, nil
		case isPending:
			return false, domainErrors.ErrAPISecretRotationExpired
		case !project.SecretMatches(state.APISecretHash, presentedSecret):
			return false, domainErrors.ErrNoPendingAPISecretRotation
		case pending && !expired:
			return false, domainErrors.ErrPendingAPISecretNotProven
		case expired:
			return false, domainErrors.ErrAPISecretRotationExpired
		default:
			return false, nil
		}
	})
	return committed, err
}
