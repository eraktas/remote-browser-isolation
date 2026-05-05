package stats

import (
	"sync"
	"time"
)

// Session represents a user's isolated browser session
type Session struct {
	ID        string     `json:"id"`
	Username  string     `json:"username"`
	StartTime time.Time  `json:"start_time"`
	EndTime   *time.Time `json:"end_time,omitempty"`
	ActiveURL string     `json:"active_url"`
	Status    string     `json:"status"` // "Active" veya "Offline"
}

// Tracker manages in-memory session statistics
type Tracker struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

var GlobalTracker = &Tracker{
	sessions: make(map[string]*Session),
}

// StartSession creates a new session record
func (t *Tracker) StartSession(id string, username string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.sessions[id] = &Session{
		ID:        id,
		Username:  username,
		StartTime: time.Now(),
		Status:    "Active",
		ActiveURL: "about:blank", // Default initial URL
	}
}

// EndSession marks a session as Offline and sets the end time
func (t *Tracker) EndSession(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if sess, exists := t.sessions[id]; exists {
		now := time.Now()
		sess.EndTime = &now
		sess.Status = "Offline"
	}
}

// UpdateURL updates the active section/URL for a given session
func (t *Tracker) UpdateURL(id string, url string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if sess, exists := t.sessions[id]; exists && sess.Status == "Active" {
		sess.ActiveURL = url
	}
}

// GetAllSessions returns a snapshot of all sessions
func (t *Tracker) GetAllSessions() []Session {
	t.mu.RLock()
	defer t.mu.RUnlock()

	result := make([]Session, 0, len(t.sessions))
	for _, s := range t.sessions {
		// Dereference pointer to avoid accidental mutations outside
		result = append(result, *s)
	}
	return result
}

// GetSession retrieves a single session by its ID
func (t *Tracker) GetSession(id string) *Session {
	t.mu.RLock()
	defer t.mu.RUnlock()

	if s, exists := t.sessions[id]; exists {
		// Return a copy to prevent external mutation
		copySess := *s
		return &copySess
	}
	return nil
}
