package projectapp

import (
	"sync"
	"time"
)

type Clock interface {
	Now() time.Time
}

type RequestTracker struct {
	mu       sync.RWMutex
	requests map[string]*ProjectRequestData
	clock    Clock
}

type ProjectRequestData struct {
	count  int64
	window time.Time
}

func NewRequestTracker(clock Clock) *RequestTracker {
	rt := &RequestTracker{
		requests: make(map[string]*ProjectRequestData),
		clock:    clock,
	}

	go rt.cleanupWorker()
	return rt
}

func (rt *RequestTracker) TrackRequest(projectID string, rateLimit int64) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	now := rt.clock.Now()
	currentWindow := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())

	data, exists := rt.requests[projectID]
	if !exists || data.window.Before(currentWindow) {
		rt.requests[projectID] = &ProjectRequestData{
			count:  1,
			window: currentWindow,
		}
		return true
	}

	if data.count >= rateLimit {
		return false
	}

	data.count++
	return true
}

func (rt *RequestTracker) cleanupWorker() {
	for range time.Tick(time.Minute) {
		rt.cleanupOldEntries()
	}
}

func (rt *RequestTracker) cleanupOldEntries() {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	now := rt.clock.Now()
	currentWindow := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())

	for projectID, data := range rt.requests {
		if data.window.Before(currentWindow) {
			delete(rt.requests, projectID)
		}
	}
}
