// Inspiration for this OTP implementation was taken from this project https://github.com/Paella-Labs/tee-ts/tree/main
// Main idea and core data flow taken from there and rewritten in Golang.

// Package otp issues and verifies one-time passwords.
package otp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/otp"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
)

// Config holds the limits that make guessing a 9-digit code impractical: an
// OTP dies after MaxFailedAttempts wrong codes, and after MaxInvalidated dead
// OTPs within LockoutWindow a user gets no new one. At the defaults that is
// 36 guesses a day against 1,000,000,000 codes.
type Config struct {
	Expiry            time.Duration
	MaxFailedAttempts int
	MaxInvalidated    int
	LockoutWindow     time.Duration
}

var DefaultConfig = Config{
	Expiry:            5 * time.Minute,
	MaxFailedAttempts: 3,
	MaxInvalidated:    3,
	LockoutWindow:     6 * time.Hour,
}

type Clock interface {
	Now() time.Time
}

type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }

// Service issues and verifies OTPs.
type Service struct {
	store repositories.EncryptionPartsRepository
	cfg   Config
	clock Clock

	// mu makes reading an OTP and counting a failed attempt one step.
	// Without it concurrent guesses all read the same count, and any number
	// of them fit in MaxFailedAttempts.
	mu sync.Mutex
	// invalidated holds when each user's OTPs died of failed attempts.
	invalidated map[string][]time.Time
}

func New(store repositories.EncryptionPartsRepository, cfg Config, clock Clock) *Service {
	return &Service{store: store, cfg: cfg, clock: clock, invalidated: make(map[string][]time.Time)}
}

// recordKey scopes an OTP record and its counters to one project's user. External
// user IDs are unique only within a project, and OTP records share their
// store with encryption sessions, hence the prefix. Project IDs are UUIDs, so
// the first colon after the prefix ends the project ID.
func recordKey(projectID, userID string) string {
	return "otp:" + projectID + ":" + userID
}

// GenerateOTP replaces the user's pending OTP with a new one and returns it.
// With skipVerification, VerifyOTP later accepts the record without a code.
func (s *Service) GenerateOTP(ctx context.Context, projectID, userID string, skipVerification bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := recordKey(projectID, userID)
	s.forgetOld()
	if len(s.invalidated[key]) >= s.cfg.MaxInvalidated {
		return "", errors.ErrOTPRateLimitExceeded
	}

	// A new code does not forgive wrong guesses at the one it replaces, or
	// asking for one after every second guess would never reach the limit.
	var failedAttempts int
	pending, err := s.load(ctx, key)
	if err == nil {
		failedAttempts = pending.FailedAttempts
	} else if !stderrors.Is(err, errors.ErrDataInDBNotFound) {
		return "", err
	}

	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000_000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%09d", n)
	return code, s.save(ctx, key, &otp.Request{
		OTP:              code,
		CreatedAt:        s.clock.Now().UnixMilli(),
		FailedAttempts:   failedAttempts,
		SkipVerification: skipVerification,
	}, s.cfg.Expiry)
}

// forgetOld drops invalidations that left the lockout window.
func (s *Service) forgetOld() {
	start := s.clock.Now().Add(-s.cfg.LockoutWindow)
	for key, times := range s.invalidated {
		for len(times) > 0 && times[0].Before(start) {
			times = times[1:]
		}
		if len(times) == 0 {
			delete(s.invalidated, key)
		} else {
			s.invalidated[key] = times
		}
	}
}

func (s *Service) load(ctx context.Context, key string) (*otp.Request, error) {
	data, err := s.store.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	request := new(otp.Request)
	return request, json.Unmarshal([]byte(data), request)
}

// save stores the record for a second longer than it is valid, so a late code
// is reported as expired rather than unknown.
func (s *Service) save(ctx context.Context, key string, request *otp.Request, validFor time.Duration) error {
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	return s.store.Set(ctx, key, string(data), validFor+time.Second)
}

// VerifyOTP consumes the user's pending OTP if code matches it. It returns
// ErrDataInDBNotFound when none is pending.
func (s *Service) VerifyOTP(ctx context.Context, projectID, userID string, code *string) (*otp.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := recordKey(projectID, userID)
	request, err := s.load(ctx, key)
	if err != nil {
		return nil, err
	}
	if request.SkipVerification {
		return request, s.store.Delete(ctx, key)
	}

	if code == nil {
		return nil, errors.ErrOTPMissing
	}
	age := s.clock.Now().Sub(time.UnixMilli(request.CreatedAt))
	if age > s.cfg.Expiry {
		return nil, stderrors.Join(errors.ErrOTPExpired, s.store.Delete(ctx, key))
	}
	if subtle.ConstantTimeCompare([]byte(request.OTP), []byte(*code)) == 1 {
		return request, s.store.Delete(ctx, key)
	}

	request.FailedAttempts++
	if request.FailedAttempts >= s.cfg.MaxFailedAttempts {
		s.invalidated[key] = append(s.invalidated[key], s.clock.Now())
		return nil, stderrors.Join(errors.ErrOTPInvalidated, s.store.Delete(ctx, key))
	}
	if err := s.save(ctx, key, request, s.cfg.Expiry-age); err != nil {
		return nil, err
	}
	return nil, errors.ErrOTPInvalid
}

// DeleteOTP removes the user's pending OTP, if there is one.
func (s *Service) DeleteOTP(ctx context.Context, projectID, userID string) error {
	err := s.store.Delete(ctx, recordKey(projectID, userID))
	if stderrors.Is(err, errors.ErrDataInDBNotFound) {
		return nil
	}
	return err
}
