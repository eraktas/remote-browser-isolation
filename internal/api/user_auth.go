package api

import (
	"encoding/json"
	"net/http"

	"remote-browser-isolation/internal/auth"
	"remote-browser-isolation/internal/middleware"
)

type userAuthRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// HandleUserRegister registers a new standard user
func HandleUserRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req userAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Invalid request payload"}`, http.StatusBadRequest)
		return
	}

	if req.Username == "" || req.Password == "" {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error": "Username and password required"}`))
		return
	}

	err := auth.Register(req.Username, req.Password)
	if err != nil {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error": "User already exists"}`))
		return
	}

	w.WriteHeader(http.StatusCreated)
	w.Write([]byte(`{"success": true}`))
}

// HandleUserLogin authenticates a user and handles access requests for kicked users
func HandleUserLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req userAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Invalid request payload"}`, http.StatusBadRequest)
		return
	}

	user, err := auth.Authenticate(req.Username, req.Password)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error": "Invalid credentials"}`))
		return
	}

	// Check if user is kicked
	if user.Status == auth.StatusKicked {
		// Log an access request for the admin
		auth.CreateRequest(user.Username)
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error": "Your account has been suspended. An access request has been sent to the admin. Please wait for approval."}`))
		return
	}

	// Active user! Set cookie.
	// We use a different cookie name for standard users.
	token := middleware.GenerateToken(user.Username)

	http.SetCookie(w, &http.Cookie{
		Name:     middleware.UserCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   86400, // 24 hours
	})

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"success": true}`))
}

// HandleUserLogout clears the user authentication cookie
func HandleUserLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     middleware.UserCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   false,
		MaxAge:   -1, // Delete immediately
	})

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"success": true}`))
}
