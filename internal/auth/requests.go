package auth

import (
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

// AccessRequest represents a pending login attempt from a kicked user
type AccessRequest struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

var (
	reqMu    sync.RWMutex
	requests = make(map[string]*AccessRequest)
)

// CreateRequest adds a new access request, replacing any existing one for the same user
func CreateRequest(username string) *AccessRequest {
	reqMu.Lock()
	defer reqMu.Unlock()

	// Delete old request for the same user if exists
	var oldID string
	for id, req := range requests {
		if req.Username == username {
			oldID = id
			break
		}
	}
	if oldID != "" {
		delete(requests, oldID)
	}

	req := &AccessRequest{
		ID:        uuid.New().String(),
		Username:  username,
		CreatedAt: time.Now(),
	}
	requests[req.ID] = req
	fmt.Printf("[AUTH] Created new access request for %s\n", username)
	return req
}

// GetRequests returns a list of all pending requests
func GetRequests() []*AccessRequest {
	reqMu.RLock()
	defer reqMu.RUnlock()

	list := make([]*AccessRequest, 0, len(requests))
	for _, req := range requests {
		list = append(list, req)
	}
	return list
}

// ResolveRequest applies the admin's decision to a request
func ResolveRequest(id string, approve bool) {
	reqMu.Lock()
	defer reqMu.Unlock()

	req, exists := requests[id]
	if !exists {
		return
	}

	if approve {
		SetStatus(req.Username, StatusActive)
		fmt.Printf("[AUTH] Approved access request for %s\n", req.Username)
	} else {
		fmt.Printf("[AUTH] Rejected access request for %s\n", req.Username)
	}
	delete(requests, id)
}
