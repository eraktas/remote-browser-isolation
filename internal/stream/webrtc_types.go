package stream

// PeerConnectionState abstracts connection states from underlying WebRTC engine.
type PeerConnectionState string

const (
	PeerConnectionStateConnected    PeerConnectionState = "connected"
	PeerConnectionStateDisconnected PeerConnectionState = "disconnected"
	PeerConnectionStateFailed       PeerConnectionState = "failed"
	PeerConnectionStateClosed       PeerConnectionState = "closed"
)

// ICECandidate is websocket-serializable candidate payload.
type ICECandidate struct {
	Candidate     string `json:"candidate"`
	SDPMid        string `json:"sdpMid,omitempty"`
	SDPMLineIndex uint16 `json:"sdpMLineIndex,omitempty"`
	UsernameFrag  string `json:"usernameFragment,omitempty"`
}

// PeerConnection defines the server-side behavior needed by ws signaling.
type PeerConnection interface {
	SetRemoteDescription(sdp string) error
	CreateAnswer() (string, error)
	AddICECandidate(candidate ICECandidate) error
	Close() error
}
