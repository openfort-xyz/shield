package di

import (
	"net/http"
	"sync"
	"testing"
)

// Concurrent requests serialize on the project row instead of deadlocking on a
// lock upgrade. One that reads the project after another committed is told 2FA
// is already enabled.
func TestEnable2FA_ConcurrentRequests_HTTP(t *testing.T) {
	const requests = 8
	c, apiKey, _ := newProject(t)

	statuses := make([]int, requests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			statuses[i] = c.do(http.MethodPost, "/project/enable-2fa", apiKey, nil).Status
		}()
	}
	close(start)
	wg.Wait()

	enabled := 0
	for i, status := range statuses {
		switch status {
		case http.StatusOK:
			enabled++
		case http.StatusConflict:
		default:
			t.Errorf("request %d: status %d, want 200 or 409", i, status)
		}
	}
	if enabled == 0 {
		t.Error("no request enabled 2FA")
	}
}
