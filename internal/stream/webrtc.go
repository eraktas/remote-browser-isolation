//go:build !pion

package stream

import (
	"errors"
)

// WebRTCManager is the entrypoint used by ws.Handler.
type WebRTCManager struct{}

func NewWebRTCManager() *WebRTCManager {
	return &WebRTCManager{}
}

func (m *WebRTCManager) Stop() error {
	return nil
}

func (m *WebRTCManager) NewPeerConnection(_ func(ICECandidate), _ func(PeerConnectionState)) (string, PeerConnection, int, int, error) {
	return "", nil, 0, 0, errors.New("pion integration is disabled in this build; rebuild with `-tags pion`")
}

func (m *WebRTCManager) RemovePeerConnection(_ string) {}
