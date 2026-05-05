package main

import (
	"log"
	"net/http"
	"os"
	"strconv"

	"remote-browser-isolation/internal/api"
	"remote-browser-isolation/internal/middleware"
	"remote-browser-isolation/internal/stream"
	"remote-browser-isolation/internal/ws"
)

func main() {
	webrtcManager := stream.NewWebRTCManager()
	defer func() {
		if err := webrtcManager.Stop(); err != nil {
			log.Printf("WebRTC manager durdurma hatası: %v", err)
		}
	}()

	// 2. WebSocket Handler — per-session isolated browser instances
	wsHandler := ws.NewHandler(webrtcManager, envInt("CDP_DEBUG_PORT_BASE", 9222))

	// 3. HTTP Routes

	// Authentication - Admin
	http.HandleFunc("/api/auth/login", api.HandleLogin)
	http.HandleFunc("/api/auth/logout", api.HandleLogout)

	// Authentication - User
	http.HandleFunc("/api/auth/user/register", api.HandleUserRegister)
	http.HandleFunc("/api/auth/user/login", api.HandleUserLogin)
	http.HandleFunc("/api/auth/user/logout", api.HandleUserLogout)

	// Protected API
	http.Handle("/api/admin/sessions", middleware.RequireAuth(http.HandlerFunc(api.HandleGetSessions)))
	http.Handle("/api/admin/sessions/kick", middleware.RequireAuth(http.HandlerFunc(api.HandleKickSession)))

	// Access Requests API
	http.Handle("/api/admin/requests", middleware.RequireAuth(http.HandlerFunc(api.HandleGetRequests)))
	http.Handle("/api/admin/requests/approve", middleware.RequireAuth(http.HandlerFunc(api.HandleApproveRequest)))
	http.Handle("/api/admin/requests/reject", middleware.RequireAuth(http.HandlerFunc(api.HandleRejectRequest)))

	// Static Files with specific protection for admin & index
	http.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/admin.html" || r.URL.Path == "/admin" {
			middleware.RequireAuth(http.FileServer(http.Dir("./frontend"))).ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			middleware.RequireUserAuth(http.FileServer(http.Dir("./frontend"))).ServeHTTP(w, r)
			return
		}
		http.FileServer(http.Dir("./frontend")).ServeHTTP(w, r)
	}))

	// Protected WebSocket
	http.Handle("/ws", middleware.RequireUserAuth(wsHandler))

	// 4. Sunucuyu başlat
	log.Println("Sunucu hazır! http://localhost:8080")
	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal("Sunucu hatası:", err)
	}
}

func envInt(name string, fallback int) int {
	if value := os.Getenv(name); value != "" {
		parsed, err := strconv.Atoi(value)
		if err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}
