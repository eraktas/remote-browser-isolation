//go:build pion

package stream

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"sync"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"
)

// pionPeerConnection implements the PeerConnection interface
type pionPeerConnection struct {
	pc        *webrtc.PeerConnection
	id        string
	m         *WebRTCManager
	videoConn net.PacketConn
	audioConn net.PacketConn
	closed    bool
	mu        sync.Mutex
}

func (p *pionPeerConnection) SetRemoteDescription(sdp string) error {
	return p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp})
}

func (p *pionPeerConnection) CreateAnswer() (string, error) {
	answer, err := p.pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	if err := p.pc.SetLocalDescription(answer); err != nil {
		return "", err
	}
	gatherComplete := webrtc.GatheringCompletePromise(p.pc)
	<-gatherComplete
	return p.pc.LocalDescription().SDP, nil
}

func (p *pionPeerConnection) AddICECandidate(candidate ICECandidate) error {
	return p.pc.AddICECandidate(webrtc.ICECandidateInit{
		Candidate:     candidate.Candidate,
		SDPMid:        ptrOrNil(candidate.SDPMid),
		SDPMLineIndex: uint16Ptr(candidate.SDPMLineIndex),
		UsernameFragment: func() *string {
			if candidate.UsernameFrag == "" {
				return nil
			}
			v := candidate.UsernameFrag
			return &v
		}(),
	})
}

func (p *pionPeerConnection) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()

	if p.videoConn != nil {
		_ = p.videoConn.Close()
	}
	if p.audioConn != nil {
		_ = p.audioConn.Close()
	}
	
	err := p.pc.Close()
	if p.m != nil {
		p.m.RemovePeerConnection(p.id)
	}
	return err
}

// WebRTCManager creates and tracks PeerConnections.
type WebRTCManager struct {
	mu     sync.Mutex
	conns  map[string]*pionPeerConnection
	nextID int
	api    *webrtc.API
}

func NewWebRTCManager() *WebRTCManager {
	m := &webrtc.MediaEngine{}
	_ = m.RegisterDefaultCodecs()
	se := webrtc.SettingEngine{}

	// FIX: Önceden min==max==50000 (tek port) idi; ICE multiple candidate üretirse port bulunamıyor.
	minPort := uint16(envInt("WEBRTC_ICE_PORT_MIN", 50000))
	maxPort := uint16(envInt("WEBRTC_ICE_PORT_MAX", 50100))
	if minPort > 0 && maxPort >= minPort {
		if err := se.SetEphemeralUDPPortRange(minPort, maxPort); err != nil {
			fmt.Printf("warning: failed to set ICE UDP port range: %v\n", err)
		}
	}
	se.SetIncludeLoopbackCandidate(true)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)

	if publicIP := os.Getenv("WEBRTC_PUBLIC_IP"); publicIP != "" {
		se.SetNAT1To1IPs([]string{publicIP}, webrtc.ICECandidateTypeHost)
	}

	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(m),
		webrtc.WithSettingEngine(se),
	)

	return &WebRTCManager{
		conns: make(map[string]*pionPeerConnection),
		api:   api,
	}
}

// Stop closes all active peer connections managed by this manager.
func (m *WebRTCManager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, pc := range m.conns {
		_ = pc.Close()
	}
	m.conns = make(map[string]*pionPeerConnection)
	return nil
}

// NewPeerConnection initializes WebRTC, binding ephemeral UDP ports for video and audio RTP traffic.
func (m *WebRTCManager) NewPeerConnection(onICE func(ICECandidate), onState func(PeerConnectionState)) (id string, pc PeerConnection, videoPort, audioPort int, err error) {
	cfg := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{{
			URLs: []string{"stun:stun.l.google.com:19302"},
		}},
	}

	rawPC, err := m.api.NewPeerConnection(cfg)
	if err != nil {
		return "", nil, 0, 0, fmt.Errorf("failed to create peer connection: %w", err)
	}

	// 1. Create Tracks
	videoTrack, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000},
		"video",
		"rbi",
	)
	if err != nil {
		_ = rawPC.Close()
		return "", nil, 0, 0, fmt.Errorf("failed to create local track: %w", err)
	}

	videoSender, err := rawPC.AddTrack(videoTrack)
	if err != nil {
		_ = rawPC.Close()
		return "", nil, 0, 0, fmt.Errorf("failed to add local video track: %w", err)
	}

	audioTrack, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2},
		"audio",
		"rbi",
	)
	if err != nil {
		_ = rawPC.Close()
		return "", nil, 0, 0, fmt.Errorf("failed to create local audio track: %w", err)
	}
	
	audioSender, err := rawPC.AddTrack(audioTrack)
	if err != nil {
		_ = rawPC.Close()
		return "", nil, 0, 0, fmt.Errorf("failed to add local audio track: %w", err)
	}

	// Read RTCP flow from senders
	go func() {
		rtcpBuf := make([]byte, 1500)
		for {
			if _, _, readErr := videoSender.Read(rtcpBuf); readErr != nil {
				return
			}
		}
	}()
	go func() {
		rtcpBuf := make([]byte, 1500)
		for {
			if _, _, readErr := audioSender.Read(rtcpBuf); readErr != nil {
				return
			}
		}
	}()

	// 2. Bind ephemeral UDP ports for RTP
	vConn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		_ = rawPC.Close()
		return "", nil, 0, 0, fmt.Errorf("failed to listen on udp for video: %w", err)
	}
	vPort := vConn.LocalAddr().(*net.UDPAddr).Port

	aConn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		_ = vConn.Close()
		_ = rawPC.Close()
		return "", nil, 0, 0, fmt.Errorf("failed to listen on udp for audio: %w", err)
	}
	aPort := aConn.LocalAddr().(*net.UDPAddr).Port

	m.mu.Lock()
	m.nextID++
	id = fmt.Sprintf("pc-%d", m.nextID)
	
	wrapper := &pionPeerConnection{
		pc:        rawPC,
		id:        id,
		m:         m,
		videoConn: vConn,
		audioConn: aConn,
	}
	m.conns[id] = wrapper
	m.mu.Unlock()

	// 3. Setup callbacks
	rawPC.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		ci := c.ToJSON()
		onICE(ICECandidate{
			Candidate:     ci.Candidate,
			SDPMid:        deRefString(ci.SDPMid),
			SDPMLineIndex: deRefUint16(ci.SDPMLineIndex),
			UsernameFrag:  deRefString(ci.UsernameFragment),
		})
	})

	rawPC.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		onState(PeerConnectionState(state.String()))
		if state == webrtc.PeerConnectionStateFailed ||
			state == webrtc.PeerConnectionStateClosed ||
			state == webrtc.PeerConnectionStateDisconnected {
			_ = wrapper.Close()
		}
	})

	// 4. Start forwarders
	go m.forwardRTP(vConn, videoTrack, wrapper)
	go m.forwardRTP(aConn, audioTrack, wrapper)

	return id, wrapper, vPort, aPort, nil
}

func (m *WebRTCManager) RemovePeerConnection(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.conns, id)
}

func (m *WebRTCManager) forwardRTP(conn net.PacketConn, track *webrtc.TrackLocalStaticRTP, pc *pionPeerConnection) {
	buf := make([]byte, 1600)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		if _, writeErr := track.Write(buf[:n]); writeErr != nil {
			_ = pc.Close()
			return
		}
	}
}



func ptrOrNil(v string) *string {
	if v == "" {
		return nil
	}
	vv := v
	return &vv
}

func uint16Ptr(v uint16) *uint16 {
	if v == 0 {
		return nil
	}
	vv := v
	return &vv
}

func deRefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func deRefUint16(v *uint16) uint16 {
	if v == nil {
		return 0
	}
	return *v
}

func envInt(name string, fallback int) int {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
