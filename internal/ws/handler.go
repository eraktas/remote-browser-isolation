package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"remote-browser-isolation/internal/browser"
	"remote-browser-isolation/internal/middleware"
	"remote-browser-isolation/internal/stats"
	"remote-browser-isolation/internal/stream"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// InputMessage, frontend'den gelen input eventlerinin JSON formatı.
type InputMessage struct {
	Type    string  `json:"type"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Button  string  `json:"button,omitempty"`
	Buttons int64   `json:"buttons,omitempty"`
	Key     string  `json:"key,omitempty"`
	Code    string  `json:"code,omitempty"`
	Text    string  `json:"text,omitempty"`
	DeltaX  float64 `json:"deltaX,omitempty"`
	DeltaY  float64 `json:"deltaY,omitempty"`
	URL     string  `json:"url,omitempty"`
}

type SignalMessage struct {
	Type      string               `json:"type"`
	SDP       string               `json:"sdp,omitempty"`
	Candidate *stream.ICECandidate `json:"candidate,omitempty"`
	Error     string               `json:"error,omitempty"`
	Text      string               `json:"text,omitempty"`
	SessionID string               `json:"sessionId,omitempty"`
}

type client struct {
	conn        *websocket.Conn
	mu          sync.Mutex
	cleanupOnce sync.Once
	sessionID   string
	debugPort   int

	// Isolation resources
	displayNum    int
	xvfbCmd       *exec.Cmd
	pulseModuleID string
	pulseSinkName string

	webrtcID string
	webrtcPC stream.PeerConnection
	videoGst *stream.PipelineProcess
	audioGst *stream.AudioPipelineProcess

	browser    *browser.Manager
	screencast *browser.ScreencastService
}

func (c *client) writeJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteJSON(v)
}

func (c *client) writeBinary(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteMessage(websocket.BinaryMessage, data)
}

// Handler, WebSocket bağlantılarını yönetir.
type Handler struct {
	clients        map[string]*client
	nextSession    atomic.Uint64
	nextDebugPort  atomic.Uint64
	nextDisplayNum atomic.Uint64
	debugPortBase  int
	webrtcManager  *stream.WebRTCManager
	mu             sync.Mutex
}

// GlobalHandler holds the singleton reference for API access if needed
var GlobalHandler *Handler

// NewHandler yeni bir WebSocket handler oluşturur.
func NewHandler(webrtcManager *stream.WebRTCManager, debugPortBase int) *Handler {
	if debugPortBase <= 0 {
		debugPortBase = 9222
	}
	h := &Handler{
		clients:       make(map[string]*client),
		debugPortBase: debugPortBase,
		webrtcManager: webrtcManager,
	}
	h.nextDisplayNum.Store(100)
	GlobalHandler = h
	return h
}

// DisconnectSession forcibly closes a user session by its ID. It returns true if the session was found and active.
func (h *Handler) DisconnectSession(sessionID string, notify bool, reason string) bool {
	h.mu.Lock()
	cl, exists := h.clients[sessionID]
	h.mu.Unlock()

	if !exists || cl == nil {
		return false
	}

	// Sending a special "kicked" message to the frontend so it can display a black screen
	if cl.conn != nil {
		log.Printf("Disconnecting session %s with notify=%v reason=%s", sessionID, notify, reason)

		h.mu.Lock()
		_ = cl.conn.WriteJSON(map[string]interface{}{
			"type":   "kicked",
			"notify": notify,
			"reason": reason,
		})
		h.mu.Unlock()

		// Wait long enough to ensure the TCP buffer flushes the JSON payload to the browser
		time.Sleep(500 * time.Millisecond)

		// Send standard WS close frame
		h.mu.Lock()
		_ = cl.conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "Session Terminated by Admin"))
		h.mu.Unlock()

		time.Sleep(100 * time.Millisecond)

		// Triggering cleanupClient indirectly by closing the WebSocket connection.
		// The read loop in ServeHTTP will error out and run cleanup.
		cl.conn.Close()
	}
	return true
}

// ServeHTTP, WebSocket upgrade ve bağlantı yönetimini sağlar.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("WebSocket upgrade hatası:", err)
		return
	}

	cl := &client{
		conn:      conn,
		sessionID: h.newSessionID(),
	}

	if err := h.startIsolatedSession(cl); err != nil {
		log.Printf("Session başlatma hatası. session_id=%s err=%v", cl.sessionID, err)
		_ = cl.writeJSON(SignalMessage{Type: "session_error", Error: "failed to start isolated browser session"})
		h.cleanupClient(cl)
		return
	}

	// İstemciyi kaydet
	h.mu.Lock()
	h.clients[cl.sessionID] = cl
	activeClients := len(h.clients)
	h.mu.Unlock()

	log.Printf("Yeni istemci bağlandı. session_id=%s active_sessions=%d debug_port=%d", cl.sessionID, activeClients, cl.debugPort)

	if err := cl.writeJSON(SignalMessage{Type: "session_assigned", SessionID: cl.sessionID}); err != nil {
		log.Printf("Session ID gönderim hatası. session_id=%s err=%v", cl.sessionID, err)
		h.cleanupClient(cl)
		return
	}

	// Extract User Cookie to tag the session
	var username string
	if cookie, err := r.Cookie(middleware.UserCookieName); err == nil {
		username = middleware.ExtractUserFromToken(cookie.Value)
	}

	stats.GlobalTracker.StartSession(cl.sessionID, username)

	go h.streamSessionFrames(cl)

	defer func() {
		h.cleanupClient(cl)
		log.Printf("İstemci ayrıldı. session_id=%s", cl.sessionID)
	}()

	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				log.Printf("WebSocket okuma hatası. session_id=%s err=%v", cl.sessionID, err)
			}
			break
		}

		h.handleMessage(cl, message)
	}
}

func (h *Handler) startIsolatedSession(cl *client) error {
	if cl == nil {
		return fmt.Errorf("client is nil")
	}

	cl.debugPort = h.newDebugPort()
	cl.displayNum = h.newDisplayNum()
	displayStr := fmt.Sprintf(":%d", cl.displayNum)
	cl.pulseSinkName = fmt.Sprintf("sess_%s", cl.sessionID)

	// 1. Start Xvfb (Virtual Display)
	cl.xvfbCmd = exec.Command("Xvfb", displayStr, "-screen", "0", "1920x1080x24", "-ac", "+extension", "RANDR")
	if err := cl.xvfbCmd.Start(); err != nil {
		return fmt.Errorf("failed to start Xvfb: %w", err)
	}

	// Wait for Xvfb to become ready
	time.Sleep(500 * time.Millisecond)

	// 2. Load PulseAudio Null Sink for this session
	out, err := exec.Command("pactl", "load-module", "module-null-sink", fmt.Sprintf("sink_name=%s", cl.pulseSinkName), "sink_properties=device.description=Session_"+cl.sessionID).Output()
	if err != nil {
		return fmt.Errorf("failed to create pulse null sink: %w", err)
	}
	cl.pulseModuleID = strings.TrimSpace(string(out))

	// 3. Start Browser attached to the isolated display and pulse sink
	cl.browser = browser.NewWithDebugPort(cl.debugPort, displayStr, cl.pulseSinkName)
	if err := cl.browser.Start(); err != nil {
		return fmt.Errorf("browser start failed: %w", err)
	}

	allocURL := fmt.Sprintf("ws://127.0.0.1:%d/", cl.debugPort)
	cl.screencast = browser.NewScreencastServiceWithAllocatorURL(allocURL)
	cl.screencast.OnURLChange = func(url string) {
		stats.GlobalTracker.UpdateURL(cl.sessionID, url)
	}
	if err := cl.screencast.Start(); err != nil {
		cl.browser.Stop()
		cl.browser = nil
		return fmt.Errorf("screencast start failed: %w", err)
	}

	// 4. Setup Dedicated WebRTC Peer Connection
	return h.setupWebRTC(cl, displayStr)
}

// setupWebRTC allocates a fresh PeerConnection and GStreamer pipelines for cl.
// It tears down any previously running PC and pipelines first.
func (h *Handler) setupWebRTC(cl *client, displayStr string) error {
	// Tear down old resources if this is a re-setup.
	if cl.webrtcPC != nil {
		_ = cl.webrtcPC.Close()
		cl.webrtcPC = nil
		cl.webrtcID = ""
	}
	if cl.videoGst != nil {
		_ = cl.videoGst.Stop()
		cl.videoGst = nil
	}
	if cl.audioGst != nil {
		_ = cl.audioGst.Stop()
		cl.audioGst = nil
	}

	pcID, pc, videoPort, audioPort, err := h.webrtcManager.NewPeerConnection(
		func(c stream.ICECandidate) {
			_ = cl.writeJSON(SignalMessage{Type: "webrtc_ice_candidate", Candidate: &c})
		},
		func(state stream.PeerConnectionState) {
			log.Printf("Session %s WebRTC state: %s", cl.sessionID, state)
		},
	)
	if err != nil {
		return fmt.Errorf("failed to allocate webrtc pc: %w", err)
	}
	cl.webrtcID = pcID
	cl.webrtcPC = pc

	videoCfg := stream.DefaultPipelineConfig()
	videoCfg.DisplayName = displayStr
	videoCfg.Output = stream.OutputRTP
	videoCfg.RTPPort = videoPort
	videoCfg.Codec = stream.CodecVP8

	vGst, err := stream.NewPipelineProcess(videoCfg)
	if err == nil {
		cl.videoGst = vGst
		_ = cl.videoGst.Start(context.Background())
	}

	audioCfg := stream.DefaultAudioPipelineConfig()
	audioCfg.SourceDevice = cl.pulseSinkName + ".monitor"
	audioCfg.RTPPort = audioPort
	aGst, err := stream.NewAudioPipelineProcess(audioCfg)
	if err == nil {
		cl.audioGst = aGst
		_ = cl.audioGst.Start(context.Background())
	}

	return nil
}

func (h *Handler) streamSessionFrames(cl *client) {
	if cl == nil || cl.screencast == nil {
		return
	}

	for imgData := range cl.screencast.ImgChan {
		if err := cl.writeBinary(imgData); err != nil {
			log.Printf("Frame gönderim hatası. session_id=%s err=%v", cl.sessionID, err)
			h.cleanupClient(cl)
			return
		}
	}
}

func (h *Handler) cleanupClient(cl *client) {
	if cl == nil {
		return
	}

	cl.cleanupOnce.Do(func() {
		h.mu.Lock()
		delete(h.clients, cl.sessionID)
		activeClients := len(h.clients)
		h.mu.Unlock()

		if cl.screencast != nil {
			cl.screencast.Stop()
		}
		if cl.browser != nil {
			cl.browser.Stop()
		}

		if cl.videoGst != nil {
			_ = cl.videoGst.Stop()
		}
		if cl.audioGst != nil {
			_ = cl.audioGst.Stop()
		}

		if cl.pulseModuleID != "" {
			_ = exec.Command("pactl", "unload-module", cl.pulseModuleID).Run()
		}

		if cl.xvfbCmd != nil && cl.xvfbCmd.Process != nil {
			_ = cl.xvfbCmd.Process.Kill()
			_, _ = cl.xvfbCmd.Process.Wait()
		}

		if cl.webrtcPC != nil {
			_ = cl.webrtcPC.Close()
		}

		_ = cl.conn.Close()

		stats.GlobalTracker.EndSession(cl.sessionID)
		log.Printf("Session cleanup tamamlandı. session_id=%s active_sessions=%d", cl.sessionID, activeClients)
	})
}

func (h *Handler) newSessionID() string {
	seq := h.nextSession.Add(1)
	return fmt.Sprintf("sess-%d-%d", time.Now().UnixNano(), seq)
}

func (h *Handler) newDebugPort() int {
	seq := h.nextDebugPort.Add(1) - 1
	return h.debugPortBase + int(seq)
}

func (h *Handler) newDisplayNum() int {
	return int(h.nextDisplayNum.Add(1))
}

func (h *Handler) handleMessage(cl *client, raw []byte) {
	var base struct {
		Type      string               `json:"type"`
		SDP       string               `json:"sdp,omitempty"`
		Candidate *stream.ICECandidate `json:"candidate,omitempty"`
	}
	if err := json.Unmarshal(raw, &base); err != nil {
		log.Printf("JSON parse hatası. session_id=%s err=%v", cl.sessionID, err)
		return
	}

	switch base.Type {
	case "webrtc_offer":
		h.handleWebRTCOffer(cl, base.SDP)
	case "webrtc_ice_candidate":
		if cl.webrtcPC != nil && base.Candidate != nil {
			if err := cl.webrtcPC.AddICECandidate(*base.Candidate); err != nil {
				log.Printf("WebRTC ice error. session=%s err=%v", cl.sessionID, err)
			}
		}
	default:
		h.handleInput(cl, raw)
	}
}

func (h *Handler) handleWebRTCOffer(cl *client, offerSDP string) {
	if cl == nil {
		return
	}

	// Recreate PC + GStreamer pipelines on every offer (handles ICE restart / reconnect).
	// displayStr is stored on the client from session init.
	displayStr := fmt.Sprintf(":%d", cl.displayNum)
	if err := h.setupWebRTC(cl, displayStr); err != nil {
		log.Printf("WebRTC setup error on re-offer. session=%s err=%v", cl.sessionID, err)
		return
	}

	if err := cl.webrtcPC.SetRemoteDescription(offerSDP); err != nil {
		log.Printf("WebRTC bindRemote error. session=%s err=%v", cl.sessionID, err)
		return
	}

	answerSDP, err := cl.webrtcPC.CreateAnswer()
	if err != nil {
		log.Printf("WebRTC createAnswer error. session=%s err=%v", cl.sessionID, err)
		return
	}

	_ = cl.writeJSON(SignalMessage{
		Type: "webrtc_answer",
		SDP:  answerSDP,
	})
}

// handleInput, gelen JSON mesajını parse edip ilgili CDP komutuna yönlendirir.
func (h *Handler) handleInput(cl *client, raw []byte) {
	if cl == nil || cl.screencast == nil {
		return
	}

	var msg InputMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		log.Printf("JSON parse hatası. session_id=%s err=%v", cl.sessionID, err)
		return
	}

	var err error
	switch msg.Type {
	case "mousemove", "mousedown", "mouseup":
		err = cl.screencast.DispatchMouseEvent(msg.Type, msg.X, msg.Y, msg.Button, msg.Buttons)
	case "keydown", "keyup":
		err = cl.screencast.DispatchKeyEvent(msg.Type, msg.Key, msg.Code)
	case "scroll":
		err = cl.screencast.DispatchScrollEvent(msg.X, msg.Y, msg.DeltaX, msg.DeltaY)
	case "navigate":
		if msg.URL == "" {
			log.Printf("Navigate: URL boş, atlanıyor. session_id=%s", cl.sessionID)
			return
		}
		err = cl.screencast.Navigate(msg.URL)
	case "navigate_back":
		err = cl.screencast.NavigateBack()
	case "navigate_forward":
		err = cl.screencast.NavigateForward()
	case "navigate_reload":
		err = cl.screencast.Reload()
	case "clipboard_paste":
		if msg.Text == "" {
			return
		}
		err = cl.screencast.InsertText(msg.Text)
	case "clipboard_copy_request":
		text, copyErr := cl.screencast.GetSelectedText()
		if copyErr != nil {
			log.Printf("Clipboard copy hatası. session_id=%s err=%v", cl.sessionID, copyErr)
			return
		}
		if err := cl.writeJSON(SignalMessage{Type: "clipboard_data", Text: text}); err != nil {
			log.Printf("Clipboard verisi gönderim hatası. session_id=%s err=%v", cl.sessionID, err)
		}
		return
	default:
		log.Printf("Bilinmeyen input tipi. session_id=%s type=%s", cl.sessionID, msg.Type)
	}

	if err != nil {
		log.Printf("Input dispatch hatası. session_id=%s type=%s err=%v", cl.sessionID, msg.Type, err)
	}
}
