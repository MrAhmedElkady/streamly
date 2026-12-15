// Package node defines the control-plane ↔ agent protocol. Messages are JSON
// envelopes over one authenticated WebSocket that the agent opens.
package node

import (
	"crypto/ed25519"
	"encoding/json"
	"time"

	"streamly/internal/broadcast"
	"streamly/internal/ffmpeg"
	"streamly/internal/monitoring"
	"streamly/internal/process"
)

const ProtocolVersion = 1

// Message types.
const (
	// handshake
	TypeChallenge = "challenge" // control → agent
	TypeAuth      = "auth"      // agent → control
	TypeHello     = "hello"     // agent → control, after auth
	TypeWelcome   = "welcome"   // control → agent

	// control → agent
	TypeRunStart    = "run.start"
	TypeRunStop     = "run.stop"
	TypeOverlayText = "overlay.text"
	TypeAgentUpdate = "agent.update" // install another release and restart
	TypeOverlayFile = "overlay.file" // replace an overlay image of a running run
	TypePreview     = "preview.file" // a file of a run's source preview (HLS)

	// agent → control
	TypeHeartbeat  = "heartbeat"
	TypeRunStarted = "run.started"
	TypeRunLive    = "run.live"
	TypeProgress   = "run.progress"
	TypeLogs       = "run.logs"
	TypeOutput     = "run.output"
	TypeExited     = "run.exited"
	TypeResult     = "result" // reply to a request with ID
)

type Envelope struct {
	ID      string          `json:"id,omitempty"` // set on requests that expect a result
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func Encode(id, typ string, payload any) ([]byte, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	return json.Marshal(Envelope{ID: id, Type: typ, Payload: raw})
}

// ---- handshake

type Challenge struct {
	Nonce []byte `json:"nonce"`
}

type Auth struct {
	ServerID  string `json:"server_id"`
	Signature []byte `json:"signature"` // ed25519(nonce || server_id)
}

// SignChallenge and VerifyChallenge bind the signature to this server id.
func SignChallenge(priv ed25519.PrivateKey, nonce []byte, serverID string) []byte {
	return ed25519.Sign(priv, append(append([]byte{}, nonce...), serverID...))
}

func VerifyChallenge(pub ed25519.PublicKey, nonce []byte, serverID string, sig []byte) bool {
	return len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, append(append([]byte{}, nonce...), serverID...), sig)
}

type HostInfo struct {
	Hostname      string               `json:"hostname"`
	OS            string               `json:"os"`
	Arch          string               `json:"arch"`
	GoVersion     string               `json:"go_version"`
	CPUModel      string               `json:"cpu_model"`
	CPUCores      int                  `json:"cpu_cores"`
	RAMTotalBytes int64                `json:"ram_total_bytes"`
	Capabilities  *ffmpeg.Capabilities `json:"capabilities,omitempty"`
	AgentVersion  string               `json:"agent_version,omitempty"` // release of the agent ("dev" for a build)
}

type Hello struct {
	Version    int      `json:"version"`
	Host       HostInfo `json:"host"`
	ActiveRuns []string `json:"active_runs"`
	// Features this agent understands; older agents send none.
	Features []string `json:"features,omitempty"`
}

// Agent features.
const (
	// FeatureOverlayFile: overlay images are replaced on air (overlay.file),
	// so saved overlays apply without a restart.
	FeatureOverlayFile = "overlay.file"
	// FeaturePreview: the agent serves a preview of a running run's source
	// from the connection it already holds (preview.file).
	FeaturePreview = "preview"
)

// Features is what this build of the agent supports.
var Features = []string{FeatureOverlayFile, FeaturePreview}

type Welcome struct {
	EgressAllow []string      `json:"egress_allow"`
	StopGrace   time.Duration `json:"stop_grace"`
	MaxRuns     int           `json:"max_runs"`
}

// ---- runs

// File is something the run needs from the control plane. Small generated
// files (overlay SVGs, text files) are inline; everything else is fetched
// from a signed URL and cached by Key.
type File struct {
	Path    string `json:"path"` // absolute path on the control plane (rewritten by the agent)
	Inline  []byte `json:"inline,omitempty"`
	URL     string `json:"url,omitempty"`
	Key     string `json:"key,omitempty"` // cache key (path+size+mtime hash)
	Size    int64  `json:"size"`
	Rewrite bool   `json:"rewrite,omitempty"` // text file whose contents reference other paths (concat lists)
}

type RunStart struct {
	Spec  broadcast.RunSpec `json:"spec"` // Env holds only portable keys (TZ)
	Files []File            `json:"files"`
}

type RunStarted struct {
	RunID    string           `json:"run_id"`
	Identity process.Identity `json:"identity"`
}

type Result struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// AgentUpdate asks the agent to install Version from Repo's releases.
type AgentUpdate struct {
	Version string `json:"version"`
	Repo    string `json:"repo"`
}

type RunRef struct {
	RunID string `json:"run_id"`
}

type OverlayText struct {
	RunID string `json:"run_id"`
	Path  string `json:"path"` // control-plane path of the text file
	Text  string `json:"text"`
}

// OverlayFile replaces an overlay file (a rendered layer PNG) atomically.
type OverlayFile struct {
	RunID string `json:"run_id"`
	Path  string `json:"path"` // control-plane path of the file
	Data  []byte `json:"data"`
}

// PreviewFile asks for a file of a run's source preview: index.m3u8 (which
// starts the preview when it isn't running) or a segment.
type PreviewFile struct {
	RunID string `json:"run_id"`
	Name  string `json:"name"`
}

// PreviewData answers PreviewFile. Pending: the preview runs but has no
// segment yet (ask again).
type PreviewData struct {
	Data    []byte `json:"data,omitempty"`
	Pending bool   `json:"pending,omitempty"`
}

type Heartbeat struct {
	Metrics    monitoring.Metrics `json:"metrics"`
	ActiveRuns []string           `json:"active_runs"`
}

type RunEvent struct {
	RunID       string                  `json:"run_id"`
	BroadcastID string                  `json:"broadcast_id"`
	Progress    *ffmpeg.Progress        `json:"progress,omitempty"`
	Lines       []ffmpeg.LogLine        `json:"lines,omitempty"`
	Output      *broadcast.OutputUpdate `json:"output,omitempty"`
	Exit        *broadcast.ExitReport   `json:"exit,omitempty"`
}
