package api

import (
	"encoding/json"
	"net/http"
	"sort"

	"remote-browser-isolation/internal/auth"
	"remote-browser-isolation/internal/stats"
	"remote-browser-isolation/internal/ws"
)

// HandleGetSessions returns all tracked sessions as a JSON array.
func HandleGetSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	sessions := stats.GlobalTracker.GetAllSessions()

	// Sort sessions by StartTime descending (newest first)
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].StartTime.After(sessions[j].StartTime)
	})

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(sessions); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

type kickRequest struct {
	SessionID string `json:"session_id"`
	Notify    bool   `json:"notify"`
	Reason    string `json:"reason"`
}

// HandleKickSession forcibly disconnects an active session
func HandleKickSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req kickRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Invalid request payload"}`, http.StatusBadRequest)
		return
	}

	if ws.GlobalHandler == nil {
		http.Error(w, `{"error": "Websocket handler not initialized"}`, http.StatusInternalServerError)
		return
	}

	sess := stats.GlobalTracker.GetSession(req.SessionID)
	if sess != nil && sess.Username != "" {
		auth.SetStatus(sess.Username, auth.StatusKicked)
	}

	success := ws.GlobalHandler.DisconnectSession(req.SessionID, req.Notify, req.Reason)
	if !success {
		// Even if not active in WS, mark it as offline in stats just in case
		stats.GlobalTracker.EndSession(req.SessionID)
		http.Error(w, `{"error": "Session not found or already offline"}`, http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"success": true}`))
}
