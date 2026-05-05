package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// UserStatus represents the connection permission state of a user
type UserStatus string

const (
	StatusActive UserStatus = "active"
	StatusKicked UserStatus = "kicked"
)

// User holds the account details for standard users
type User struct {
	Username     string
	PasswordHash string
	Status       UserStatus
	CreatedAt    time.Time
}

var (
	userMu             sync.RWMutex
	users              = make(map[string]*User)
	ErrUserExists      = errors.New("user already exists")
	ErrUserNotFound    = errors.New("user not found")
	ErrInvalidPassword = errors.New("invalid password")
)

// Register creates a new user account
func Register(username, password string) error {
	userMu.Lock()
	defer userMu.Unlock()

	if _, exists := users[username]; exists {
		return ErrUserExists
	}

	users[username] = &User{
		Username:     username,
		PasswordHash: hashPassword(password),
		Status:       StatusActive,
		CreatedAt:    time.Now(),
	}
	return nil
}

// Authenticate verifies password and returns the User object
func Authenticate(username, password string) (*User, error) {
	userMu.RLock()
	defer userMu.RUnlock()

	u, exists := users[username]
	if !exists {
		return nil, ErrUserNotFound
	}
	if u.PasswordHash != hashPassword(password) {
		return nil, ErrInvalidPassword
	}
	return u, nil
}

// GetUser retrieves a user without password check
func GetUser(username string) (*User, error) {
	userMu.RLock()
	defer userMu.RUnlock()
	u, exists := users[username]
	if !exists {
		return nil, ErrUserNotFound
	}
	return u, nil
}

// SetStatus updates a user's permission state
func SetStatus(username string, status UserStatus) {
	userMu.Lock()
	defer userMu.Unlock()
	if u, exists := users[username]; exists {
		u.Status = status
	}
}

func hashPassword(password string) string {
	h := sha256.Sum256([]byte(password))
	return hex.EncodeToString(h[:])
}
