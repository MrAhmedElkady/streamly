// Package agent runs a remote Streamly node: `streamly agent enroll` and
// `streamly agent run`. It uses only internal packages (no database):
// the control plane owns all state, the agent owns FFmpeg.
package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"streamly/internal/broadcast"
	"streamly/internal/buildinfo"
	"streamly/internal/ffmpeg"
	"streamly/internal/monitoring"
	"streamly/internal/node"
	"streamly/internal/process"
	"streamly/internal/security"
)

type Config struct {
	ServerURL  string `json:"server_url"`
	ServerID   string `json:"server_id"`
	PrivateKey []byte `json:"private_key"`
	Name       string `json:"name"`
}

// SystemConfigPath is where install.sh --agent keeps the agent's identity
// (and, next to it, its cache and logs).
const SystemConfigPath = "/var/lib/streamly-agent/config.json"

func defaultConfigPath() string {
	if p := os.Getenv("STREAMLY_AGENT_CONFIG"); p != "" {
		return p
	}
	if _, err := os.Stat(filepath.Dir(SystemConfigPath)); err == nil {
		return SystemConfigPath
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "streamly-agent", "config.json")
	}
	return "streamly-agent.json"
}

const usage = `Streamly agent: runs broadcasts for a Streamly panel on this machine.

The easy way (installs FFmpeg, the agent and a service, and connects it):
  curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | sudo bash -s -- --agent --server URL --token TOKEN
  (copy the exact command from the panel: Servers → Add server)

By hand:
  streamly-agent enroll --server URL --token TOKEN [--name NAME]   connect to the panel (once)
  streamly-agent run                                              run (keep it running, e.g. with systemd)
  streamly-agent version

Options: --config PATH (default /var/lib/streamly-agent/config.json when it exists),
         --ffmpeg PATH, --ffprobe PATH
`

// Main is the entry point for `streamly agent <command>`.
func Main(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("streamly-agent", buildinfo.Version)
		return 0
	}
	fs := flag.NewFlagSet("agent "+args[0], flag.ContinueOnError)
	configPath := fs.String("config", defaultConfigPath(), "config file")
	server := fs.String("server", "", "control plane URL, e.g. https://streamly.example.com")
	token := fs.String("token", "", "enrollment token from Streamly (Servers → Add server)")
	name := fs.String("name", "", "name shown in Streamly (default: hostname)")
	ffmpegPath := fs.String("ffmpeg", "ffmpeg", "ffmpeg binary")
	ffprobePath := fs.String("ffprobe", "ffprobe", "ffprobe binary")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	switch args[0] {
	case "enroll":
		if err := Enroll(*configPath, *server, *token, *name, *ffmpegPath, *ffprobePath); err != nil {
			fmt.Fprintln(os.Stderr, "enroll failed:", err)
			return 1
		}
		fmt.Println("Enrolled. Start it with: streamly-agent run --config", *configPath)
		fmt.Println("(install.sh --agent does all of this and runs it as a service.)")
		return 0
	case "run":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := Run(ctx, *configPath, *ffmpegPath, *ffprobePath, logger); err != nil {
			fmt.Fprintln(os.Stderr, "agent stopped:", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
	return 2
}

func hostInfo(ffmpegPath, ffprobePath string) node.HostInfo {
	h, _ := os.Hostname()
	caps, _ := ffmpeg.Detect(context.Background(), ffmpeg.ExecRunner{}, ffmpegPath, ffprobePath)
	m := monitoring.NewCollector("/").Sample()
	return node.HostInfo{Hostname: h, OS: runtime.GOOS, Arch: runtime.GOARCH, GoVersion: runtime.Version(),
		CPUModel: cpuModel(), CPUCores: runtime.NumCPU(), RAMTotalBytes: m.RAMTotalBytes, Capabilities: caps,
		AgentVersion: buildinfo.Version}
}

func cpuModel() string {
	b, _ := os.ReadFile("/proc/cpuinfo")
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Enroll generates a key pair, registers it with the control plane and
// writes the config (mode 0600).
func Enroll(configPath, serverURL, token, name, ffmpegPath, ffprobePath string) error {
	if serverURL == "" || token == "" {
		return errors.New("--server and --token are required")
	}
	u, err := url.Parse(strings.TrimRight(serverURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("--server must be an http(s) URL")
	}
	if u.Scheme == "http" && !isLoopback(u.Hostname()) {
		fmt.Fprintln(os.Stderr, "warning: using plain HTTP; stream keys will cross the network unencrypted. Use https in production.")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"token": token, "name": name, "public_key": pub, "host": hostInfo(ffmpegPath, ffprobePath)})
	resp, err := http.Post(u.String()+"/agent/v1/enroll", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		Data struct {
			ServerID string `json:"server_id"`
		} `json:"data"`
		Error struct {
			Message string              `json:"message"`
			Fields  map[string][]string `json:"fields"`
		} `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusCreated {
		msg := out.Error.Message
		for _, f := range out.Error.Fields {
			msg += " " + strings.Join(f, " ")
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	cfg := Config{ServerURL: u.String(), ServerID: out.Data.ServerID, PrivateKey: priv, Name: name}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return os.WriteFile(configPath, b, 0o600)
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// ---------------------------------------------------------------- runtime

type Agent struct {
	cfg         Config
	dataDir     string
	ffmpegPath  string
	ffprobePath string
	logger      *slog.Logger
	engine      *broadcast.Engine
	collector   *monitoring.Collector

	mu      sync.Mutex
	conn    *websocket.Conn
	connCtx context.Context
	policy  *security.Policy
	proxy   *security.EgressProxy
	runs    map[string]map[string]string // runID → control-plane path → local path
	outbox  [][]byte                     // exit reports waiting for a connection
	prev    previews
}

func Run(ctx context.Context, configPath, ffmpegPath, ffprobePath string, logger *slog.Logger) error {
	b, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("read config (enroll first: streamly-agent enroll --server URL --token TOKEN): %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil || cfg.ServerID == "" || len(cfg.PrivateKey) != ed25519.PrivateKeySize {
		return errors.New("config is invalid; enroll again")
	}
	a := &Agent{cfg: cfg, dataDir: filepath.Join(filepath.Dir(configPath), "data"), ffmpegPath: ffmpegPath, ffprobePath: ffprobePath,
		logger: logger, runs: map[string]map[string]string{}, prev: previews{live: map[string]*tapPreview{}}}
	a.collector = monitoring.NewCollector(a.dataDir)
	_ = os.MkdirAll(filepath.Join(a.dataDir, "cache"), 0o750)
	a.engine, err = broadcast.NewEngine(broadcast.Config{NodeID: cfg.ServerID, FFmpegPath: ffmpegPath, LogDir: filepath.Join(a.dataDir, "logs")}, a)
	if err != nil {
		return err
	}
	// Our processes from a previous agent run lost their pipes: stop them.
	if found, err := process.Scan(cfg.ServerID); err == nil {
		for runID, id := range found {
			logger.Warn("stopping orphaned ffmpeg from a previous agent run", "run_id", runID, "pid", id.PID)
			_ = process.KillOrphan(id, 10*time.Second)
		}
	}
	a.policy, _ = security.NewPolicy(nil)
	if a.proxy, err = security.StartEgressProxy(a.policy, logger); err != nil {
		return err
	}

	go a.heartbeatLoop(ctx)
	go a.reapPreviews()
	backoff := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := a.session(ctx)
		if ctx.Err() != nil {
			break
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		logger.Warn("disconnected from control plane; streams keep running", "error", err, "retry_in", backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
		}
		backoff = min(backoff*2, 30*time.Second)
	}
	logger.Info("shutting down; stopping broadcasts")
	sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a.engine.StopAll(sctx)
	return nil
}

func (a *Agent) wsURL() string {
	u, _ := url.Parse(a.cfg.ServerURL)
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = "/agent/v1/connect"
	return u.String()
}

func (a *Agent) session(ctx context.Context) error {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	conn, _, err := websocket.Dial(dctx, a.wsURL(), nil)
	cancel()
	if err != nil {
		return err
	}
	conn.SetReadLimit(256 << 20)
	defer conn.CloseNow()

	_, data, err := conn.Read(ctx)
	if err != nil {
		return err
	}
	var env node.Envelope
	var ch node.Challenge
	if json.Unmarshal(data, &env) != nil || env.Type != node.TypeChallenge || json.Unmarshal(env.Payload, &ch) != nil {
		return errors.New("expected a challenge")
	}
	sig := node.SignChallenge(ed25519.PrivateKey(a.cfg.PrivateKey), ch.Nonce, a.cfg.ServerID)
	if err := a.write(ctx, conn, "", node.TypeAuth, node.Auth{ServerID: a.cfg.ServerID, Signature: sig}); err != nil {
		return err
	}
	var active []string
	for _, s := range a.engine.Active() {
		active = append(active, s.RunID)
	}
	if err := a.write(ctx, conn, "", node.TypeHello, node.Hello{Version: node.ProtocolVersion, Host: hostInfo(a.ffmpegPath, a.ffprobePath), ActiveRuns: active, Features: node.Features}); err != nil {
		return err
	}

	a.mu.Lock()
	a.conn, a.connCtx = conn, ctx
	queued := a.outbox
	a.outbox = nil
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.conn = nil; a.mu.Unlock() }()
	for _, b := range queued {
		_ = conn.Write(ctx, websocket.MessageText, b)
	}
	a.logger.Info("connected to control plane", "server_id", a.cfg.ServerID)

	// A connection the panel stopped answering is dropped and dialled
	// again; streams keep running meanwhile.
	pctx, pcancel := context.WithCancel(ctx)
	defer pcancel()
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				c, cancel := context.WithTimeout(pctx, 45*time.Second)
				err := conn.Ping(c)
				cancel()
				if err != nil && pctx.Err() == nil {
					a.logger.Warn("control plane stopped answering; reconnecting", "error", err)
					_ = conn.CloseNow()
					return
				}
			case <-pctx.Done():
				return
			}
		}
	}()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var env node.Envelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		go a.handle(ctx, conn, env)
	}
}

var writeMu sync.Mutex

func (a *Agent) write(ctx context.Context, conn *websocket.Conn, id, typ string, payload any) error {
	b, err := node.Encode(id, typ, payload)
	if err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return conn.Write(wctx, websocket.MessageText, b)
}

// emit sends an event if connected; exit reports are queued otherwise.
func (a *Agent) emit(typ string, ev node.RunEvent, keep bool) {
	a.mu.Lock()
	conn, ctx := a.conn, a.connCtx
	if conn == nil {
		if keep {
			if b, err := node.Encode("", typ, ev); err == nil {
				a.outbox = append(a.outbox, b)
			}
		}
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	_ = a.write(ctx, conn, "", typ, ev)
}

func (a *Agent) reply(ctx context.Context, conn *websocket.Conn, id string, err error, data any) {
	res := node.Result{OK: err == nil}
	if err != nil {
		res.Error = err.Error()
	}
	if data != nil {
		res.Data, _ = json.Marshal(data)
	}
	_ = a.write(ctx, conn, id, node.TypeResult, res)
}

func (a *Agent) handle(ctx context.Context, conn *websocket.Conn, env node.Envelope) {
	switch env.Type {
	case node.TypeWelcome:
		var w node.Welcome
		if json.Unmarshal(env.Payload, &w) == nil {
			if p, err := security.NewPolicy(w.EgressAllow); err == nil {
				a.mu.Lock()
				old := a.proxy
				a.policy = p
				if proxy, err := security.StartEgressProxy(p, a.logger); err == nil {
					a.proxy = proxy
					if old != nil {
						go func() { time.Sleep(time.Minute); _ = old.Close(context.Background()) }()
					}
				}
				a.mu.Unlock()
			}
		}
	case node.TypeRunStart:
		var rs node.RunStart
		if err := json.Unmarshal(env.Payload, &rs); err != nil {
			a.reply(ctx, conn, env.ID, err, nil)
			return
		}
		id, err := a.start(ctx, rs)
		a.reply(ctx, conn, env.ID, err, node.RunStarted{RunID: rs.Spec.RunID, Identity: id})
	case node.TypeRunStop:
		var ref node.RunRef
		_ = json.Unmarshal(env.Payload, &ref)
		a.reply(ctx, conn, env.ID, a.engine.Stop(ref.RunID), nil)
	case node.TypeAgentUpdate:
		var up node.AgentUpdate
		_ = json.Unmarshal(env.Payload, &up)
		a.reply(ctx, conn, env.ID, a.update(ctx, up), nil)
	case node.TypeOverlayText:
		var ot node.OverlayText
		_ = json.Unmarshal(env.Payload, &ot)
		a.reply(ctx, conn, env.ID, a.setFile(ot.RunID, ot.Path, []byte(ot.Text)), nil)
	case node.TypeOverlayFile:
		var of node.OverlayFile
		_ = json.Unmarshal(env.Payload, &of)
		a.reply(ctx, conn, env.ID, a.setFile(of.RunID, of.Path, of.Data), nil)
	case node.TypePreview:
		var pf node.PreviewFile
		_ = json.Unmarshal(env.Payload, &pf)
		data, err := a.previewFile(pf)
		a.reply(ctx, conn, env.ID, err, data)
	}
}

func (a *Agent) start(ctx context.Context, rs node.RunStart) (process.Identity, error) {
	spec := rs.Spec
	runDir := filepath.Join(a.dataDir, "runs", filepath.Base(spec.RunID))
	if err := os.MkdirAll(runDir, 0o750); err != nil {
		return process.Identity{}, err
	}
	mapping := map[string]string{}
	var rewrite []string
	for _, f := range rs.Files {
		local, err := a.materialize(ctx, runDir, f)
		if err != nil {
			return process.Identity{}, fmt.Errorf("fetch %s: %w", filepath.Base(f.Path), err)
		}
		mapping[f.Path] = local
		if f.Rewrite {
			rewrite = append(rewrite, local)
		}
	}
	// Concat lists name other files: point them at the local copies.
	for _, p := range rewrite {
		b, err := os.ReadFile(p)
		if err != nil {
			return process.Identity{}, err
		}
		text := string(b)
		for from, to := range mapping {
			text = strings.ReplaceAll(text, "'"+from+"'", "'"+to+"'")
		}
		if err := os.WriteFile(p, []byte(text), 0o640); err != nil {
			return process.Identity{}, err
		}
	}
	for i := range spec.Groups {
		g := &spec.Groups[i]
		if to, ok := mapping[g.Pipeline.Input.URL]; ok {
			g.Pipeline.Input.URL = to
		}
		for j := range g.Pipeline.ExtraInputs {
			if to, ok := mapping[g.Pipeline.ExtraInputs[j].Path]; ok {
				g.Pipeline.ExtraInputs[j].Path = to
			}
		}
		for from, to := range mapping {
			g.Pipeline.FilterComplex = strings.ReplaceAll(g.Pipeline.FilterComplex, ffmpeg.FilterValue(from), ffmpeg.FilterValue(to))
		}
	}
	a.mu.Lock()
	env := a.proxy.Env(os.Environ())
	a.runs[spec.RunID] = mapping
	a.mu.Unlock()
	spec.Env = append(env, spec.Env...) // TZ and no_proxy (RTMP(S) endpoints) from the control plane
	return a.engine.Start(spec)
}

// materialize writes inline files into the run directory and downloads
// linked files into the shared cache (once per content key).
func (a *Agent) materialize(ctx context.Context, runDir string, f node.File) (string, error) {
	if f.Inline != nil {
		sum := sha256.Sum256([]byte(f.Path))
		p := filepath.Join(runDir, hex.EncodeToString(sum[:4])+"-"+filepath.Base(f.Path))
		return p, os.WriteFile(p, f.Inline, 0o640)
	}
	if f.URL == "" || f.Key == "" || strings.ContainsAny(f.Key, "/\\") {
		return "", errors.New("missing download link")
	}
	p := filepath.Join(a.dataDir, "cache", f.Key)
	if info, err := os.Stat(p); err == nil && info.Size() == f.Size {
		return p, nil
	}
	dctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(dctx, http.MethodGet, f.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp := p + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(resp.Body, f.Size+1))
	out.Close()
	if err != nil || n != f.Size {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("incomplete download (%d of %d bytes)", n, f.Size)
	}
	return p, os.Rename(tmp, p)
}

// setFile replaces an overlay text or image of a running run. The rename is
// atomic: FFmpeg, which re-reads the file, never sees half of it.
func (a *Agent) setFile(runID, path string, data []byte) error {
	a.mu.Lock()
	local, ok := a.runs[runID][path]
	a.mu.Unlock()
	if !ok {
		return errors.New("unknown overlay file")
	}
	tmp := local + ".tmp"
	if strings.HasSuffix(local, ".png") {
		tmp = strings.TrimSuffix(local, ".png") + ".tmp.png"
	}
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, local)
}

func (a *Agent) heartbeatLoop(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			a.mu.Lock()
			conn, cctx := a.conn, a.connCtx
			a.mu.Unlock()
			m := a.collector.Sample()
			if conn == nil {
				continue
			}
			var active []string
			for _, s := range a.engine.Active() {
				active = append(active, s.RunID)
			}
			_ = a.write(cctx, conn, "", node.TypeHeartbeat, node.Heartbeat{Metrics: m, ActiveRuns: active})
		case <-ctx.Done():
			return
		}
	}
}

// ---- engine hooks → control plane

func (a *Agent) RunLive(runID, broadcastID string) {
	a.emit(node.TypeRunLive, node.RunEvent{RunID: runID, BroadcastID: broadcastID}, true)
}

func (a *Agent) RunProgress(runID, broadcastID string, p ffmpeg.Progress) {
	a.emit(node.TypeProgress, node.RunEvent{RunID: runID, BroadcastID: broadcastID, Progress: &p}, false)
}

func (a *Agent) RunLogs(runID, broadcastID string, lines []ffmpeg.LogLine) {
	a.emit(node.TypeLogs, node.RunEvent{RunID: runID, BroadcastID: broadcastID, Lines: lines}, false)
}

func (a *Agent) RunOutput(runID, broadcastID string, u broadcast.OutputUpdate) {
	a.emit(node.TypeOutput, node.RunEvent{RunID: runID, BroadcastID: broadcastID, Output: &u}, true)
}

func (a *Agent) RunExited(r broadcast.ExitReport) {
	a.emit(node.TypeExited, node.RunEvent{RunID: r.RunID, BroadcastID: r.BroadcastID, Exit: &r}, true)
	a.mu.Lock()
	delete(a.runs, r.RunID)
	a.mu.Unlock()
	a.stopPreview(r.RunID)
	go func() {
		time.Sleep(time.Minute)
		_ = os.RemoveAll(filepath.Join(a.dataDir, "runs", filepath.Base(r.RunID)))
	}()
}
