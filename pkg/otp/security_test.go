package otp

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/openfort-xyz/shield/internal/adapters/repositories/memory"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
)

// Concurrent guesses must count one by one: if they all read the same count,
// any number of them fits in the limit.
func TestVerifyOTP_ConcurrentGuessesAreCounted(t *testing.T) {
	ctx := context.Background()
	for range 20 {
		s := New(memory.New(), DefaultConfig, RealClock{})
		if _, err := s.GenerateOTP(ctx, "project", "user", false); err != nil {
			t.Fatal(err)
		}
		var compared atomic.Int32
		var wg sync.WaitGroup
		for range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				wrong := "not-a-code"
				_, err := s.VerifyOTP(ctx, "project", "user", &wrong)
				if errors.Is(err, domainErrors.ErrOTPInvalid) || errors.Is(err, domainErrors.ErrOTPInvalidated) {
					compared.Add(1)
				}
			}()
		}
		wg.Wait()
		if n := compared.Load(); int(n) != DefaultConfig.MaxFailedAttempts {
			t.Fatalf("%d guesses were compared with one OTP, want %d", n, DefaultConfig.MaxFailedAttempts)
		}
	}
}

// Asking for a new code after every second wrong guess must still end in the
// lockout.
func TestGenerateOTP_KeepsFailedAttempts(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), DefaultConfig, RealClock{})
	wrong, guesses := "not-a-code", 0
	for {
		if _, err := s.GenerateOTP(ctx, "project", "user", false); errors.Is(err, domainErrors.ErrOTPRateLimitExceeded) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		for range DefaultConfig.MaxFailedAttempts - 1 {
			if _, err := s.VerifyOTP(ctx, "project", "user", &wrong); errors.Is(err, domainErrors.ErrOTPInvalidated) {
				guesses++
				break
			}
			guesses++
		}
		if guesses > 100 {
			t.Fatal("100 wrong guesses without a lockout")
		}
	}
	if limit := DefaultConfig.MaxFailedAttempts * DefaultConfig.MaxInvalidated; guesses > limit {
		t.Errorf("%d wrong guesses before the lockout, want at most %d", guesses, limit)
	}
}
