package middleware

import (
	"net/http"
	"strings"

	"remote-browser-isolation/internal/auth"
)

const AuthCookieName = "rbi_admin_auth"
const UserCookieName = "rbi_user_auth"

// RequireAuth wraps an http.Handler to ensure the user is authenticated via cookie.
// If not authenticated, it returns 401 Unauthorized for API requests or redirects to /login.html for HTML requests.
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(AuthCookieName)

		isAuthenticated := false
		if err == nil && cookie != nil && cookie.Value != "" {
			isAuthenticated = ValidateToken(cookie.Value)
		}

		// If authenticated, proceed
		if isAuthenticated {
			next.ServeHTTP(w, r)
			return
		}

		// Unauthenticated
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, `{"error": "Unauthorized"}`, http.StatusUnauthorized)
			return
		}

		// For HTML pages or unknown routes, redirect to login
		http.Redirect(w, r, "/login.html", http.StatusFound)
	})
}

// RequireUserAuth wraps an http.Handler to ensure the standard user is authenticated.
func RequireUserAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(UserCookieName)

		isAuthenticated := false
		if err == nil && cookie != nil && cookie.Value != "" {
			if ValidateToken(cookie.Value) {
				username := ExtractUserFromToken(cookie.Value)
				user, userErr := auth.GetUser(username)
				if userErr == nil && user.Status == auth.StatusActive {
					isAuthenticated = true
				}
			}
		}

		if isAuthenticated {
			next.ServeHTTP(w, r)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/api/ws") || strings.HasPrefix(r.URL.Path, "/ws") {
			http.Error(w, "Unauthorized WS access", http.StatusUnauthorized)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, `{"error": "Unauthorized user"}`, http.StatusUnauthorized)
			return
		}

		http.Redirect(w, r, "/user-login.html", http.StatusFound)
	})
}
