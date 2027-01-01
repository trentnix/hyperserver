package linkpreview

import (
	"sync"
	"time"
)

// One bounded, per-application budget follows accounts rather than IP addresses.
// Expired windows are removed on admission. Active accounts are never evicted.
type Budget struct {
	mu      sync.Mutex
	windows map[string]budgetWindow
}

type budgetWindow struct {
	until time.Time
	count int
}

func (b *Budget) Allow(id string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, window := range b.windows {
		if !now.Before(window.until) {
			delete(b.windows, key)
		}
	}
	window, exists := b.windows[id]
	if window.count >= 10 || !exists && len(b.windows) >= 1024 {
		return false
	}
	if b.windows == nil {
		b.windows = make(map[string]budgetWindow)
	}
	if !exists {
		window.until = now.Add(time.Minute)
	}
	window.count++
	b.windows[id] = window
	return true
}
