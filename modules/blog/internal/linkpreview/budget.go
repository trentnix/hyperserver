package linkpreview

import (
	"sync"
	"time"
)

// Budget limits preview requests per account. Its zero value is ready for
// concurrent use. Share one budget across the application.
type Budget struct {
	mu      sync.Mutex
	windows map[string]budgetWindow
}

type budgetWindow struct {
	until time.Time
	count int
}

// Allow counts an admitted request against the account's one-minute window.
// It rejects requests after ten admissions and tracks at most 1024 active accounts.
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
