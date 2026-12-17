package memory

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
)

func TestStore(t *testing.T) {
	ctx := context.Background()
	s := New().(*store)
	missing := func(err error) bool { return errors.Is(err, domainErrors.ErrDataInDBNotFound) }

	_ = s.Set(ctx, "expired", "v", -time.Second)
	if _, err := s.Get(ctx, "expired"); !missing(err) {
		t.Errorf("Get of an expired entry: err = %v", err)
	}
	if err := s.Delete(ctx, "expired"); !missing(err) {
		t.Errorf("Delete of an expired entry: err = %v", err)
	}

	// One-time use rests on this: one of many concurrent deletes wins.
	_ = s.Set(ctx, "session", "v", time.Minute)
	if v, err := s.Get(ctx, "session"); v != "v" || err != nil {
		t.Errorf("Get = %q, %v", v, err)
	}
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.Delete(ctx, "session") == nil {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Errorf("%d concurrent deletes succeeded, want 1", won.Load())
	}

	_ = s.Set(ctx, "unread", "v", -time.Second)
	s.lastSweep = time.Now().Add(-sweepInterval)
	_ = s.Set(ctx, "other", "v", time.Minute)
	if _, ok := s.entries["unread"]; ok {
		t.Error("an entry that expired unread was not swept")
	}
}
