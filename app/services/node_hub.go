package services

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/goravel/framework/support/carbon"
	"golang.org/x/mod/semver"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/broadcast"
	"streamly/internal/buildinfo"
	"streamly/internal/ffmpeg"
	"streamly/internal/node"
	"streamly/internal/process"
	"streamly/internal/sqlitedb"
)

// LocalNodeID tags processes started by the control plane itself.
const LocalNodeID = "control"

// Runner is a machine that can run broadcasts: this server (the local engine)
// or a connected agent.
type Runner interface {
	Start(spec broadcast.RunSpec) (process.Identity, error)
	Stop(runID string) error
	Snapshot(runID string) (broadcast.Snapshot, bool)
	Logs(runID string) []ffmpeg.LogLine
	IsTracked(runID string) bool
	ActiveCount() int
	SetText(runID, path, text string) error
}

type localRunner struct{ e *broadcast.Engine }

func (l localRunner) Start(s broadcast.RunSpec) (process.Identity, error) { return l.e.Start(s) }
func (l localRunner) Stop(id string) error                                { return l.e.Stop(id) }
func (l localRunner) Snapshot(id string) (broadcast.Snapshot, bool)       { return l.e.Snapshot(id) }
func (l localRunner) Logs(id string) []ffmpeg.LogLine                     { return l.e.Logs(id) }
func (l localRunner) IsTracked(id string) bool                            { return l.e.IsTracked(id) }
func (l localRunner) ActiveCount() int                                    { return len(l.e.Active()) }
func (l localRunner) SetText(_, path, text string) error                  { return atomicWrite(path, text) }

func atomicWrite(path, text string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var ErrServerOffline = errors.New("that server is not connected")

// RunnerFor returns the runner for a server id ("" or the local id = this server).
func RunnerFor(serverID string) (Runner, error) {
	p := platform.Get()
	if serverID == "" || serverID == p.LocalServerID() {
		return localRunner{e: p.Engine()}, nil
	}
	if r := Nodes().get(serverID); r != nil {
		return r, nil
	}
	return nil, ErrServerOffline
}

// ---------------------------------------------------------------- hub

type NodeHub struct {
	p     *platform.Platform
	mu    sync.Mutex
	nodes map[string]*RemoteNode
}

var (
	hubOnce     sync.Once
	hubInstance *NodeHub
)

func Nodes() *NodeHub {
	hubOnce.Do(func() { hubInstance = &NodeHub{p: platform.Get(), nodes: map[string]*RemoteNode{}} })
	return hubInstance
}

func (h *NodeHub) get(id string) *RemoteNode {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.nodes[id]
}

// Connected reports whether a remote server has a live connection.
func (h *NodeHub) Connected(id string) bool { return h.get(id) != nil }

// ConnectedCount is the number of agents connected to this control plane.
func (h *NodeHub) ConnectedCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.nodes)
}

// ---- enrollment

func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

// CreateEnrollmentToken returns a single-use token valid for 30 minutes.
func (h *NodeHub) CreateEnrollmentToken(userID string) (string, time.Time, error) {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	token := "stk_" + hex.EncodeToString(b)
	exp := time.Now().Add(30 * time.Minute).UTC()
	_, err := facades.Orm().Query().Exec(`INSERT INTO server_enrollment_tokens (id, token_hash, created_by, expires_at) VALUES (?, ?, ?, ?)`,
		models.NewID(), hashToken(token), userID, exp)
	return token, exp, err
}

type EnrollRequest struct {
	Token     string        `json:"token"`
	Name      string        `json:"name"`
	PublicKey []byte        `json:"public_key"`
	Host      node.HostInfo `json:"host"`
}

// Enroll trades a token and a public key for a server id.
func (h *NodeHub) Enroll(in EnrollRequest, ip string) (string, error) {
	if len(in.PublicKey) != ed25519.PublicKeySize {
		return "", fieldError("public_key", "Invalid public key.")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = in.Host.Hostname
	}
	if name == "" || len(name) > 80 {
		return "", fieldError("name", "Give the server a name up to 80 characters.")
	}
	id := models.NewID()
	var claimed string
	err := facades.Orm().Query().Raw(`UPDATE server_enrollment_tokens SET used_at = now(), used_by_server_id = NULL
		WHERE token_hash = ? AND used_at IS NULL AND expires_at > now() RETURNING id`, hashToken(in.Token)).Scan(&claimed)
	if err != nil || claimed == "" {
		return "", &ConflictError{Message: "That enrollment token is invalid, used or expired. Create a new one in Streamly."}
	}
	capsJSON, _ := json.Marshal(in.Host.Capabilities)
	version := ""
	if in.Host.Capabilities != nil {
		version = in.Host.Capabilities.Version
	}
	_, err = facades.Orm().Query().Exec(`INSERT INTO streaming_servers (id, name, kind, hostname, ip_address, os, arch, go_version, ffmpeg_version,
		cpu_model, cpu_cores, ram_total_bytes, capabilities, public_key, status, max_concurrent_runs, agent_version)
		VALUES (?, ?, 'remote', ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', 10, ?)`,
		id, name, in.Host.Hostname, ip, in.Host.OS, in.Host.Arch, in.Host.GoVersion, version, in.Host.CPUModel, in.Host.CPUCores,
		in.Host.RAMTotalBytes, string(capsJSON), in.PublicKey, in.Host.AgentVersion)
	if err != nil {
		if sqlitedb.IsUnique(err, "streaming_servers.name") {
			return "", fieldError("name", "A server with that name already exists.")
		}
		return "", err
	}
	_, _ = facades.Orm().Query().Exec(`UPDATE server_enrollment_tokens SET used_by_server_id = ? WHERE id = ?`, id, claimed)
	return id, nil
}

// PanelRelease is the release this panel runs ("" for a development build).
func PanelRelease() string {
	if semver.IsValid(buildinfo.Version) {
		return buildinfo.Version
	}
	return ""
}

// AgentInstallScriptURL is the installer of the release this panel runs
// (the latest one for a development build); `--agent` installs the agent.
func AgentInstallScriptURL() string {
	repo := facades.Config().GetString("streamly.update_repo", "MrAhmedElkady/streamly")
	if semver.IsValid(buildinfo.Version) {
		return "https://github.com/" + repo + "/releases/download/" + buildinfo.Version + "/install.sh"
	}
	return "https://github.com/" + repo + "/releases/latest/download/install.sh"
}

// UpdateAgent asks a remote server's agent to install the release this
// panel runs; it restarts by itself (systemd) and reconnects.
func (h *NodeHub) UpdateAgent(id string) (string, error) {
	var s models.StreamingServer
	if err := facades.Orm().Query().Where("id", id).First(&s); err != nil || s.ID == "" {
		return "", ErrNotFound
	}
	if s.Kind != "remote" {
		return "", &ConflictError{Message: "This server is updated with the panel (Settings → Updates)."}
	}
	version := buildinfo.Version
	if !semver.IsValid(version) {
		return "", &ConflictError{Message: "This panel is a development build; update the agent by hand (install.sh --agent --upgrade)."}
	}
	if s.AgentVersion == version {
		return "", &ConflictError{Message: "The agent already runs " + version + "."}
	}
	var active int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_runs WHERE server_id = ? AND status IN ('starting','live','reconnecting','stopping')`, id).Scan(&active)
	if active > 0 {
		return "", &ConflictError{Message: "Stop the broadcasts running on this server first: the agent restarts to update."}
	}
	n := h.get(id)
	if n == nil {
		return "", &ConflictError{Message: "The server is offline. On it, run: sudo systemctl restart streamly-agent"}
	}
	res, err := n.request(node.TypeAgentUpdate, node.AgentUpdate{Version: version, Repo: facades.Config().GetString("streamly.update_repo", "MrAhmedElkady/streamly")}, 6*time.Minute)
	if err != nil {
		return "", err
	}
	if !res.OK {
		return "", &ConflictError{Message: "The agent couldn't update: " + res.Error}
	}
	return version, nil
}

// Remove deletes a remote server and drops its connection.
func (h *NodeHub) Remove(id string) error {
	var s models.StreamingServer
	if err := facades.Orm().Query().Where("id", id).First(&s); err != nil || s.ID == "" {
		return ErrNotFound
	}
	if s.Kind != "remote" {
		return &ConflictError{Message: "This server can't be removed."}
	}
	var active int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_runs WHERE server_id = ? AND status IN ('starting','live','reconnecting','stopping')`, id).Scan(&active)
	if active > 0 {
		return &ConflictError{Message: "Stop the broadcasts running on this server first."}
	}
	if n := h.get(id); n != nil {
		n.close("server removed")
	}
	_, err := facades.Orm().Query().Exec(`UPDATE streaming_servers SET deleted_at = now(), status = 'disabled', name = name || ' (removed ' || id || ')' WHERE id = ?`, id)
	return err
}

// ---- file links for agents

func (h *NodeHub) fileSecret(serverID string) []byte {
	m := hmac.New(sha256.New, []byte(facades.Config().GetString("app.key")))
	m.Write([]byte("agent-files:" + serverID))
	return m.Sum(nil)
}

func (h *NodeHub) signFile(serverID, path string, exp int64) string {
	m := hmac.New(sha256.New, h.fileSecret(serverID))
	m.Write([]byte(fmt.Sprintf("%s|%s|%d", serverID, path, exp)))
	return hex.EncodeToString(m.Sum(nil))
}

// VerifyFile checks a signed file link and that the path is one agents may read.
func (h *NodeHub) VerifyFile(serverID, path, expStr, sig string) error {
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return errors.New("link expired")
	}
	if !hmac.Equal([]byte(h.signFile(serverID, path, exp)), []byte(sig)) {
		return errors.New("bad signature")
	}
	return h.allowedPath(path)
}

func (h *NodeHub) allowedPath(path string) error {
	clean := filepath.Clean(path)
	if clean != path || !filepath.IsAbs(path) {
		return errors.New("bad path")
	}
	root, _ := filepath.Abs(h.p.MediaRoot)
	runs := filepath.Join(filepath.Dir(root), "overlay-runs")
	for _, base := range []string{root, runs} {
		if strings.HasPrefix(clean, base+string(os.PathSeparator)) {
			return nil
		}
	}
	for _, f := range Fonts() {
		if f.path == clean {
			return nil
		}
	}
	return errors.New("path not shareable")
}

// fileManifest lists what a remote run needs: generated overlay files inline,
// fonts and media through signed links. Concat lists are inlined and marked
// for path rewriting.
func (h *NodeHub) fileManifest(serverID string, spec broadcast.RunSpec, publicURL string) ([]node.File, error) {
	seen := map[string]bool{}
	var files []node.File
	add := func(path string, rewrite bool) error {
		if path == "" || seen[path] {
			return nil
		}
		seen[path] = true
		if err := h.allowedPath(path); err != nil {
			return fmt.Errorf("%s can't be sent to the server: %w", filepath.Base(path), err)
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		f := node.File{Path: path, Size: info.Size(), Rewrite: rewrite}
		if info.Size() <= 2<<20 && (rewrite || strings.Contains(path, string(os.PathSeparator)+"overlay-runs"+string(os.PathSeparator))) {
			if f.Inline, err = os.ReadFile(path); err != nil {
				return err
			}
		} else {
			exp := time.Now().Add(6 * time.Hour).Unix()
			q := url.Values{"server": {serverID}, "path": {path}, "exp": {strconv.FormatInt(exp, 10)}, "sig": {h.signFile(serverID, path, exp)}}
			f.URL = strings.TrimRight(publicURL, "/") + "/agent/v1/files?" + q.Encode()
			k := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())))
			f.Key = hex.EncodeToString(k[:16]) + filepath.Ext(path)
		}
		files = append(files, f)
		return nil
	}
	for _, g := range spec.Groups {
		in := g.Pipeline.Input
		switch in.Type {
		case ffmpeg.InputFile:
			if err := add(in.URL, false); err != nil {
				return nil, err
			}
		case ffmpeg.InputConcat:
			if err := add(in.URL, true); err != nil {
				return nil, err
			}
			data, _ := os.ReadFile(in.URL)
			for _, line := range strings.Split(string(data), "\n") {
				if p, ok := strings.CutPrefix(strings.TrimSpace(line), "file '"); ok {
					if err := add(strings.TrimSuffix(p, "'"), false); err != nil {
						return nil, err
					}
				}
			}
		}
		for _, ex := range g.Pipeline.ExtraInputs {
			if err := add(ex.Path, false); err != nil {
				return nil, err
			}
		}
	}
	for _, p := range spec.Files {
		if err := add(p, false); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// ---------------------------------------------------------------- connections

// Serve handles one agent WebSocket: challenge-response, then messages until
// it disconnects. The agent always dials out, so nodes need no open ports.
func (h *NodeHub) Serve(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // agents send no Origin
	if err != nil {
		return
	}
	conn.SetReadLimit(64 << 20)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()

	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)
	if b, _ := node.Encode("", node.TypeChallenge, node.Challenge{Nonce: nonce}); conn.Write(ctx, websocket.MessageText, b) != nil {
		return
	}
	actx, acancel := context.WithTimeout(ctx, 10*time.Second)
	_, data, err := conn.Read(actx)
	acancel()
	if err != nil {
		return
	}
	var env node.Envelope
	var auth node.Auth
	if json.Unmarshal(data, &env) != nil || env.Type != node.TypeAuth || json.Unmarshal(env.Payload, &auth) != nil {
		_ = conn.Close(websocket.StatusPolicyViolation, "auth expected")
		return
	}
	var srv models.StreamingServer
	if err := facades.Orm().Query().Where("id", auth.ServerID).Where("kind", "remote").First(&srv); err != nil || srv.ID == "" ||
		!node.VerifyChallenge(srv.PublicKey, nonce, auth.ServerID, auth.Signature) {
		h.p.Logger.Warn("agent authentication failed", "server_id", auth.ServerID, "ip", r.RemoteAddr)
		_ = conn.Close(websocket.StatusPolicyViolation, "authentication failed")
		return
	}

	n := &RemoteNode{hub: h, id: srv.ID, name: srv.Name, conn: conn, ctx: ctx, pending: map[string]chan node.Result{},
		runs: map[string]*remoteRun{}, publicURL: requestBase(r)}
	h.mu.Lock()
	if old := h.nodes[srv.ID]; old != nil {
		old.close("replaced by a new connection")
	}
	h.nodes[srv.ID] = n
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.nodes[srv.ID] == n {
			delete(h.nodes, srv.ID)
		}
		h.mu.Unlock()
		h.p.Logger.Info("agent disconnected", "server", srv.Name)
	}()
	h.p.Logger.Info("agent connected", "server", srv.Name)
	n.readLoop()
}

func requestBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	if u := facades.Config().GetString("streamly.public_url"); u != "" {
		return u
	}
	return scheme + "://" + r.Host
}

// RemoteNode is a connected agent. It forwards commands and turns the
// agent's events into the same hooks the local engine calls.
type RemoteNode struct {
	hub       *NodeHub
	id, name  string
	conn      *websocket.Conn
	ctx       context.Context
	publicURL string
	writeMu   sync.Mutex
	mu        sync.Mutex
	pending   map[string]chan node.Result
	runs      map[string]*remoteRun
	closed    bool

	features map[string]bool // what the agent understands (Hello)

	evMu   sync.Mutex
	events []runEvent
	evWake chan struct{}
}

type remoteRun struct {
	broadcastID string
	snapshot    broadcast.Snapshot
	logs        []ffmpeg.LogLine
	exited      bool
}

func (n *RemoteNode) send(id, typ string, payload any) error {
	b, err := node.Encode(id, typ, payload)
	if err != nil {
		return err
	}
	n.writeMu.Lock()
	defer n.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(n.ctx, 30*time.Second)
	defer cancel()
	return n.conn.Write(ctx, websocket.MessageText, b)
}

func (n *RemoteNode) request(typ string, payload any, timeout time.Duration) (node.Result, error) {
	id := models.NewID()
	ch := make(chan node.Result, 1)
	n.mu.Lock()
	n.pending[id] = ch
	n.mu.Unlock()
	defer func() { n.mu.Lock(); delete(n.pending, id); n.mu.Unlock() }()
	if err := n.send(id, typ, payload); err != nil {
		return node.Result{}, ErrServerOffline
	}
	select {
	case r := <-ch:
		return r, nil
	case <-time.After(timeout):
		return node.Result{}, errors.New("the server didn't answer in time")
	case <-n.ctx.Done():
		return node.Result{}, ErrServerOffline
	}
}

func (n *RemoteNode) close(reason string) {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return
	}
	n.closed = true
	n.mu.Unlock()
	_ = n.conn.Close(websocket.StatusNormalClosure, reason)
}

func (n *RemoteNode) Start(spec broadcast.RunSpec) (process.Identity, error) {
	files, err := n.hub.fileManifest(n.id, spec, n.publicURL)
	if err != nil {
		return process.Identity{}, err
	}
	// Only portable environment travels; the agent builds its own (proxy, PATH).
	// no_proxy carries the RTMP(S) endpoints that must bypass that proxy.
	var env []string
	for _, kv := range spec.Env {
		if strings.HasPrefix(kv, "TZ=") || strings.HasPrefix(kv, "no_proxy=") {
			env = append(env, kv)
		}
	}
	spec.Env = env
	n.mu.Lock()
	n.runs[spec.RunID] = &remoteRun{broadcastID: spec.BroadcastID, snapshot: broadcast.Snapshot{RunID: spec.RunID, BroadcastID: spec.BroadcastID, StartedAt: time.Now().UTC()}}
	n.mu.Unlock()
	res, err := n.request(node.TypeRunStart, node.RunStart{Spec: spec, Files: files}, 10*time.Minute)
	if err == nil && !res.OK {
		err = errors.New(res.Error)
	}
	if err != nil {
		n.mu.Lock()
		delete(n.runs, spec.RunID)
		n.mu.Unlock()
		return process.Identity{}, err
	}
	var started node.RunStarted
	_ = json.Unmarshal(res.Data, &started)
	return started.Identity, nil
}

func (n *RemoteNode) Stop(runID string) error {
	res, err := n.request(node.TypeRunStop, node.RunRef{RunID: runID}, 30*time.Second)
	if err != nil {
		return err
	}
	if !res.OK {
		return broadcast.ErrRunNotFound
	}
	return nil
}

func (n *RemoteNode) SetText(runID, path, text string) error {
	res, err := n.request(node.TypeOverlayText, node.OverlayText{RunID: runID, Path: path, Text: text}, 15*time.Second)
	if err != nil {
		return err
	}
	if !res.OK {
		return errors.New(res.Error)
	}
	return nil
}

// Has reports whether the agent understands a feature (node.Feature*).
func (n *RemoteNode) Has(feature string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.features[feature]
}

// SetFile replaces an overlay file (a layer PNG) of a run on the agent.
func (n *RemoteNode) SetFile(runID, path string, data []byte) error {
	res, err := n.request(node.TypeOverlayFile, node.OverlayFile{RunID: runID, Path: path, Data: data}, 20*time.Second)
	if err != nil {
		return err
	}
	if !res.OK {
		return errors.New(res.Error)
	}
	return nil
}

// PreviewFile fetches a file of the Studio preview of a run's source.
func (n *RemoteNode) PreviewFile(runID, name string) (node.PreviewData, error) {
	res, err := n.request(node.TypePreview, node.PreviewFile{RunID: runID, Name: name}, 20*time.Second)
	if err != nil {
		return node.PreviewData{}, err
	}
	if !res.OK {
		return node.PreviewData{}, errors.New(res.Error)
	}
	var d node.PreviewData
	_ = json.Unmarshal(res.Data, &d)
	return d, nil
}

// RemoteHas reports whether a connected remote server supports a feature.
func RemoteHas(serverID, feature string) bool {
	n := Nodes().get(serverID)
	return n != nil && n.Has(feature)
}

func (n *RemoteNode) Snapshot(runID string) (broadcast.Snapshot, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	r, ok := n.runs[runID]
	if !ok {
		return broadcast.Snapshot{}, false
	}
	return r.snapshot, true
}

func (n *RemoteNode) Logs(runID string) []ffmpeg.LogLine {
	n.mu.Lock()
	defer n.mu.Unlock()
	if r, ok := n.runs[runID]; ok {
		return append([]ffmpeg.LogLine(nil), r.logs...)
	}
	return nil
}

func (n *RemoteNode) IsTracked(runID string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	r, ok := n.runs[runID]
	return ok && !r.exited
}

func (n *RemoteNode) ActiveCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := 0
	for _, r := range n.runs {
		if !r.exited {
			c++
		}
	}
	return c
}

// runEvent is an agent event waiting for the event worker.
type runEvent struct {
	typ string
	ev  node.RunEvent
}

// queueEvent hands a run event to the worker. The read loop must never run
// the hooks itself: a hook can send a request to this agent (an exit report
// that ends a restart starts the broadcast again), and the answer to that
// request can only arrive through the read loop. Running it inline
// deadlocked the connection: no answers, no heartbeats, "offline".
func (n *RemoteNode) queueEvent(typ string, ev node.RunEvent) {
	n.evMu.Lock()
	n.events = append(n.events, runEvent{typ: typ, ev: ev})
	n.evMu.Unlock()
	select {
	case n.evWake <- struct{}{}:
	default:
	}
}

// eventWorker runs the hooks of queued events in arrival order.
func (n *RemoteNode) eventWorker(bs *BroadcastService) {
	for {
		n.evMu.Lock()
		batch := n.events
		n.events = nil
		n.evMu.Unlock()
		for _, e := range batch {
			n.onRunEvent(bs, e.typ, e.ev)
		}
		if len(batch) > 0 {
			continue
		}
		select {
		case <-n.evWake:
		case <-n.ctx.Done():
			// Events that arrived just before the disconnect still count
			// (an exit report is not sent twice).
			n.evMu.Lock()
			batch := n.events
			n.events = nil
			n.evMu.Unlock()
			for _, e := range batch {
				n.onRunEvent(bs, e.typ, e.ev)
			}
			return
		}
	}
}

// keepalive pings the agent; a connection that stops answering (a dead
// NAT entry, a frozen peer) is closed so the agent dials again at once
// instead of looking connected while nothing gets through.
func (n *RemoteNode) keepalive() {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			ctx, cancel := context.WithTimeout(n.ctx, 45*time.Second)
			err := n.conn.Ping(ctx)
			cancel()
			if err != nil && n.ctx.Err() == nil {
				n.hub.p.Logger.Warn("agent stopped answering; dropping the connection", "server", n.name, "error", err)
				_ = n.conn.CloseNow()
				return
			}
		case <-n.ctx.Done():
			return
		}
	}
}

func (n *RemoteNode) readLoop() {
	bs := Broadcasts()
	n.evWake = make(chan struct{}, 1)
	go n.eventWorker(bs)
	go n.keepalive()
	for {
		_, data, err := n.conn.Read(n.ctx)
		if err != nil {
			return
		}
		var env node.Envelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case node.TypeResult:
			var res node.Result
			_ = json.Unmarshal(env.Payload, &res)
			n.mu.Lock()
			ch := n.pending[env.ID]
			n.mu.Unlock()
			if ch != nil {
				ch <- res
			}
		case node.TypeHello:
			var h node.Hello
			_ = json.Unmarshal(env.Payload, &h)
			n.onHello(h)
		case node.TypeHeartbeat:
			var hb node.Heartbeat
			_ = json.Unmarshal(env.Payload, &hb)
			RecordHeartbeat(n.id, hb.Metrics, len(hb.ActiveRuns))
		case node.TypeRunLive, node.TypeProgress, node.TypeLogs, node.TypeOutput, node.TypeExited:
			var ev node.RunEvent
			if json.Unmarshal(env.Payload, &ev) != nil {
				continue
			}
			n.queueEvent(env.Type, ev)
		}
	}
}

func (n *RemoteNode) onHello(h node.Hello) {
	n.mu.Lock()
	n.features = map[string]bool{}
	for _, f := range h.Features {
		n.features[f] = true
	}
	n.mu.Unlock()
	capsJSON, _ := json.Marshal(h.Host.Capabilities)
	version := ""
	if h.Host.Capabilities != nil {
		version = h.Host.Capabilities.Version
	}
	_, _ = facades.Orm().Query().Exec(`UPDATE streaming_servers SET hostname = ?, os = ?, arch = ?, go_version = ?, ffmpeg_version = ?, cpu_model = ?,
		cpu_cores = ?, ram_total_bytes = ?, capabilities = ?, agent_version = ?, status = 'online', last_heartbeat_at = now(), updated_at = now() WHERE id = ?`,
		h.Host.Hostname, h.Host.OS, h.Host.Arch, h.Host.GoVersion, version, h.Host.CPUModel, h.Host.CPUCores, h.Host.RAMTotalBytes, string(capsJSON),
		h.Host.AgentVersion, n.id)
	// Re-attach runs the agent kept going while we were apart; stop the ones
	// that ended here meanwhile (e.g. stopped while the server was offline).
	var stale []string
	n.mu.Lock()
	for _, runID := range h.ActiveRuns {
		var status string
		_ = facades.Orm().Query().Raw(`SELECT status FROM broadcast_runs WHERE id = ?`, runID).Scan(&status)
		if status != "starting" && status != "live" && status != "reconnecting" && status != "stopping" {
			stale = append(stale, runID)
			continue
		}
		if _, ok := n.runs[runID]; !ok {
			var bid string
			_ = facades.Orm().Query().Raw(`SELECT broadcast_id FROM broadcast_runs WHERE id = ?`, runID).Scan(&bid)
			n.runs[runID] = &remoteRun{broadcastID: bid, snapshot: broadcast.Snapshot{RunID: runID, BroadcastID: bid}}
		}
	}
	n.mu.Unlock()
	for _, runID := range stale {
		go func(id string) { _, _ = n.request(node.TypeRunStop, node.RunRef{RunID: id}, 30*time.Second) }(runID)
	}
	cfg := facades.Config()
	_ = n.send("", node.TypeWelcome, node.Welcome{EgressAllow: cfgStrings(cfg.Get("streamly.egress_allow")), StopGrace: n.hub.p.StopGrace, MaxRuns: 10})
	n.hub.p.Hub.Publish("overview", "server.status", map[string]any{"server_id": n.id, "status": "online"}, false)
	_ = carbon.Now()
}

func cfgStrings(v any) []string {
	if s, ok := v.([]string); ok {
		return s
	}
	return nil
}

func (n *RemoteNode) onRunEvent(bs *BroadcastService, typ string, ev node.RunEvent) {
	n.mu.Lock()
	r, ok := n.runs[ev.RunID]
	if !ok {
		r = &remoteRun{broadcastID: ev.BroadcastID, snapshot: broadcast.Snapshot{RunID: ev.RunID, BroadcastID: ev.BroadcastID}}
		n.runs[ev.RunID] = r
	}
	switch typ {
	case node.TypeRunLive:
		now := time.Now().UTC()
		r.snapshot.LiveAt = &now
	case node.TypeProgress:
		if ev.Progress != nil {
			r.snapshot.Progress = *ev.Progress
		}
	case node.TypeLogs:
		r.logs = append(r.logs, ev.Lines...)
		if over := len(r.logs) - 5000; over > 0 {
			r.logs = append(r.logs[:0:0], r.logs[over:]...)
		}
	case node.TypeOutput:
		if ev.Output != nil {
			if r.snapshot.Outputs == nil {
				r.snapshot.Outputs = map[string]broadcast.OutputUpdate{}
			}
			r.snapshot.Outputs[ev.Output.DestinationID] = *ev.Output
		}
	case node.TypeExited:
		r.exited = true
		r.snapshot.Exited = true
	}
	n.mu.Unlock()

	switch typ {
	case node.TypeRunLive:
		bs.RunLive(ev.RunID, ev.BroadcastID)
	case node.TypeProgress:
		if ev.Progress != nil {
			bs.RunProgress(ev.RunID, ev.BroadcastID, *ev.Progress)
		}
	case node.TypeLogs:
		bs.RunLogs(ev.RunID, ev.BroadcastID, ev.Lines)
	case node.TypeOutput:
		if ev.Output != nil {
			bs.RunOutput(ev.RunID, ev.BroadcastID, *ev.Output)
		}
	case node.TypeExited:
		if ev.Exit != nil {
			bs.RunExited(*ev.Exit)
		}
	}
}

// ServerEdit is what the owner can change about a server.
type ServerEdit struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Edit renames a server and sets its description.
func (h *NodeHub) Edit(id string, in ServerEdit) error {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 80 {
		return fieldError("name", "Give the server a name up to 80 characters.")
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 1000 {
		return fieldError("description", "Keep the description under 1000 characters.")
	}
	res, err := facades.Orm().Query().Exec(`UPDATE streaming_servers SET name = ?, description = ?, updated_at = now() WHERE id = ? AND deleted_at IS NULL`, name, desc, id)
	if err != nil {
		if sqlitedb.IsUnique(err, "streaming_servers.name") {
			return fieldError("name", "A server with that name already exists.")
		}
		return err
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
