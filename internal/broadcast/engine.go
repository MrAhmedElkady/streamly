package broadcast

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"streamly/internal/ffmpeg"
	"streamly/internal/process"
)

// RunSpec is everything the engine needs to run one broadcast attempt.
//
// A run has one or more encoder groups (one per distinct output profile).
// A group either writes its outputs directly (single/tee) or, when it has
// Pushers, writes MPEG-TS to a pipe that the engine fans out to one
// copy-only push process per destination ("fan-out"). Pushers reconnect on
// their own; a failing destination never stops the encoder or the others.
type RunSpec struct {
	RunID       string
	BroadcastID string
	Groups      []GroupSpec
	Env         []string // base environment (egress proxy already applied)
	Secrets     []string // redacted from every log line
	// Files are extra local files the pipelines reference (fonts, overlay
	// text and SVG files); remote nodes need copies.
	Files []string `json:"files,omitempty"`
	// ShareInput opens a network source once per node (a relay) and feeds
	// every encoder that uses it, across runs. See relay.go.
	ShareInput bool `json:"share_input,omitempty"`
}

type GroupSpec struct {
	Key      string // profile hash or name, used in logs
	Pipeline ffmpeg.PipelineSpec
	Pushers  []PusherSpec
}

type PusherSpec struct {
	DestinationID string
	Label         string // shown in log lines
	URL           string // full ingest URL including the key (secret)
	Format        ffmpeg.OutputFormat
}

// OutputStatus is the state of one destination within a run.
type OutputStatus string

const (
	OutputConnecting   OutputStatus = "connecting"
	OutputLive         OutputStatus = "live"
	OutputReconnecting OutputStatus = "reconnecting"
	OutputStopped      OutputStatus = "stopped"
)

// OutputUpdate reports a pusher's state. Sent on every state change and
// every OutputStatsInterval while live.
type OutputUpdate struct {
	DestinationID string       `json:"destination_id"`
	Status        OutputStatus `json:"status"`
	BytesSent     int64        `json:"bytes_sent"`
	Reconnects    int          `json:"reconnects"`
	Error         string       `json:"error,omitempty"`
	RetryIn       int          `json:"retry_in_seconds,omitempty"`
}

// ExitReport is delivered once per run when its encoders end.
type ExitReport struct {
	RunID       string
	BroadcastID string
	Requested   bool
	WentLive    bool
	Uptime      time.Duration
	ExitCode    int
	Signal      string
	LastError   string
	SourceEOF   bool
}

// Hooks receive engine events. Calls come from engine goroutines and must
// return quickly.
type Hooks interface {
	RunLive(runID, broadcastID string)
	RunProgress(runID, broadcastID string, p ffmpeg.Progress)
	RunLogs(runID, broadcastID string, lines []ffmpeg.LogLine)
	RunOutput(runID, broadcastID string, u OutputUpdate)
	RunExited(report ExitReport)
}

// Snapshot is the live view of one run.
type Snapshot struct {
	RunID       string                  `json:"run_id"`
	BroadcastID string                  `json:"broadcast_id"`
	PID         int                     `json:"pid"`
	StartedAt   time.Time               `json:"started_at"`
	LiveAt      *time.Time              `json:"live_at,omitempty"`
	Progress    ffmpeg.Progress         `json:"progress"`
	Outputs     map[string]OutputUpdate `json:"outputs,omitempty"`
	Stopping    bool                    `json:"stopping"`
	Exited      bool                    `json:"exited"`
}

type Config struct {
	NodeID              string // tags processes (STREAMLY_NODE)
	FFmpegPath          string
	LogDir              string
	StopGrace           time.Duration
	ProgressInterval    time.Duration
	LogBatchInterval    time.Duration
	LogBufferLines      int
	RetainExited        time.Duration
	OutputStatsInterval time.Duration
	PusherBackoffMax    time.Duration
	// PusherBufferChunks bounds each destination's queue (64 KiB chunks).
	// A destination that falls this far behind is restarted.
	PusherBufferChunks int
	// StallTimeout ends a live run whose output stops moving forward for
	// this long: the source stopped sending audio or video, froze, or its
	// timestamps jumped. FFmpeg keeps running in those cases and viewers see
	// a frozen or black picture, so the run fails and recovery restarts it
	// with a fresh source connection. A destination that stops accepting
	// video this long is reconnected. Zero means 30s; negative turns it off.
	StallTimeout time.Duration
	// PusherInputFailures restarts the whole run when a destination fails
	// this many times in a row because the encoded stream can't be read
	// (no audio or video parameters): reconnecting it alone can't help.
	// Zero means 3.
	PusherInputFailures int
}

var (
	ErrRunExists       = errors.New("a run with this id is already active")
	ErrBroadcastActive = errors.New("this broadcast already has an active run on this node")
	ErrRunNotFound     = errors.New("run not found on this node")
)

// Engine runs FFmpeg pipelines on the local machine.
type Engine struct {
	cfg   Config
	hooks Hooks

	mu     sync.Mutex
	runs   map[string]*run
	relays map[string]*relay // relayKey → open source
}

type run struct {
	e          *Engine
	spec       RunSpec
	classifier *ffmpeg.Classifier
	logFile    *os.File

	mu           sync.Mutex
	encoders     []*encoder
	pushers      map[string]*pusher
	startedAt    time.Time
	liveAt       *time.Time
	lastProgress time.Time
	lastError    string
	pending      []ffmpeg.LogLine
	buffer       []ffmpeg.LogLine
	sourceErr    string // why the shared source ended, if it did
	failReason   string // set when Streamly ends the run as a failure (watchdog)
	stopping     bool
	exited       bool
	done         chan struct{}
}

type encoder struct {
	group    GroupSpec
	handle   *process.Handle
	progress ffmpeg.Progress
	live     bool
	// The furthest output time seen and when it last moved forward. FFmpeg
	// reports the slowest stream, so a missing audio or video stream stops it.
	outTime    time.Duration
	advancedAt time.Time
}

func NewEngine(cfg Config, hooks Hooks) (*Engine, error) {
	if cfg.FFmpegPath == "" {
		cfg.FFmpegPath = "ffmpeg"
	}
	if cfg.StopGrace <= 0 {
		cfg.StopGrace = 10 * time.Second
	}
	if cfg.ProgressInterval <= 0 {
		cfg.ProgressInterval = time.Second
	}
	if cfg.LogBatchInterval <= 0 {
		cfg.LogBatchInterval = 250 * time.Millisecond
	}
	if cfg.LogBufferLines <= 0 {
		cfg.LogBufferLines = 5000
	}
	if cfg.RetainExited <= 0 {
		cfg.RetainExited = 10 * time.Minute
	}
	if cfg.OutputStatsInterval <= 0 {
		cfg.OutputStatsInterval = 5 * time.Second
	}
	if cfg.PusherBackoffMax <= 0 {
		cfg.PusherBackoffMax = 30 * time.Second
	}
	if cfg.PusherBufferChunks <= 0 {
		cfg.PusherBufferChunks = 128 // ~8 MiB
	}
	if cfg.StallTimeout == 0 {
		cfg.StallTimeout = 30 * time.Second
	}
	if cfg.PusherInputFailures <= 0 {
		cfg.PusherInputFailures = 3
	}
	if cfg.LogDir != "" {
		if err := os.MkdirAll(cfg.LogDir, 0o750); err != nil {
			return nil, err
		}
	}
	return &Engine{cfg: cfg, hooks: hooks, runs: map[string]*run{}, relays: map[string]*relay{}}, nil
}

// Start launches every encoder group (and pushers). It returns once the
// encoders have started; liveness, outputs and exit arrive through Hooks.
func (e *Engine) Start(spec RunSpec) (process.Identity, error) {
	if len(spec.Groups) == 0 {
		return process.Identity{}, fmt.Errorf("%w: a run needs at least one encoder group", ffmpeg.ErrInvalidSpec)
	}
	// A shared source: encoders read the relay on stdin instead of opening
	// the source themselves (the relay is started below, after validation).
	var shared *ffmpeg.InputSpec
	if spec.ShareInput && spec.Groups[0].Pipeline.Input.Type.Shareable() {
		in := spec.Groups[0].Pipeline.Input
		if _, err := ffmpeg.BuildRelayArgs(in); err != nil {
			return process.Identity{}, err
		}
		shared = &in
	}
	// Build every command first so an invalid spec starts nothing.
	args := make([][]string, len(spec.Groups))
	for i := range spec.Groups {
		g := &spec.Groups[i]
		if shared != nil && relayKey(g.Pipeline.Input) == relayKey(*shared) {
			g.Pipeline.Input = ffmpeg.InputSpec{Type: ffmpeg.InputRelay, HasAudio: shared.HasAudio, HasVideo: shared.HasVideo}
		}
		g.Pipeline.ProgressFD = 3
		if len(g.Pushers) > 0 {
			g.Pipeline.Outputs = []ffmpeg.OutputSpec{{ID: "fanout", URL: "pipe:1", Format: ffmpeg.FormatMPEGTS}}
			g.Pipeline.Strategy = ffmpeg.StrategySingle
			for _, p := range g.Pushers {
				if _, err := ffmpeg.BuildPushArgs(p.URL, p.Format, 3); err != nil {
					return process.Identity{}, err
				}
			}
		}
		a, err := ffmpeg.BuildArgs(g.Pipeline)
		if err != nil {
			return process.Identity{}, err
		}
		args[i] = a
	}

	e.mu.Lock()
	if r, ok := e.runs[spec.RunID]; ok && !r.isExited() {
		e.mu.Unlock()
		return process.Identity{}, ErrRunExists
	}
	for _, r := range e.runs {
		if r.spec.BroadcastID == spec.BroadcastID && !r.isExited() {
			e.mu.Unlock()
			return process.Identity{}, ErrBroadcastActive
		}
	}
	r := &run{e: e, spec: spec, classifier: ffmpeg.NewClassifier(spec.Secrets...), startedAt: time.Now().UTC(),
		pushers: map[string]*pusher{}, done: make(chan struct{})}
	e.runs[spec.RunID] = r
	e.mu.Unlock()

	if e.cfg.LogDir != "" {
		if f, err := os.OpenFile(e.LogPath(spec.RunID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640); err == nil {
			r.logFile = f
			fmt.Fprintf(f, "# run %s broadcast %s started %s\n", spec.RunID, spec.BroadcastID, r.startedAt.Format(time.RFC3339))
			for i, a := range args {
				fmt.Fprintf(f, "# encoder %d (%s): ffmpeg %s\n", i, spec.Groups[i].Key, r.classifier.Redact(strings.Join(a, " ")))
			}
		}
	}

	var first process.Identity
	for i := range spec.Groups {
		var stdin *os.File
		if spec.Groups[i].Pipeline.Input.Type == ffmpeg.InputRelay {
			var err error
			if stdin, err = e.subscribe(*shared, spec.Env, r, fmt.Sprintf("%s/%d", spec.RunID, i)); err != nil {
				r.abort()
				e.mu.Lock()
				delete(e.runs, spec.RunID)
				e.mu.Unlock()
				return process.Identity{}, err
			}
		}
		enc, err := r.startEncoder(spec.Groups[i], args[i], i, stdin)
		if err != nil {
			r.abort()
			e.mu.Lock()
			delete(e.runs, spec.RunID)
			e.mu.Unlock()
			return process.Identity{}, fmt.Errorf("start ffmpeg: %w", err)
		}
		if i == 0 {
			first = enc.handle.Identity
		}
	}
	go r.flushLoop()
	go r.waitExit()
	if e.cfg.StallTimeout > 0 {
		go r.watchdog()
	}
	return first, nil
}

func (r *run) startEncoder(g GroupSpec, args []string, index int, stdin *os.File) (*encoder, error) {
	enc := &encoder{group: g, advancedAt: time.Now()}
	tag := ""
	if len(r.spec.Groups) > 1 {
		tag = "[" + g.Key + "] "
	}
	var progressLines []string
	spec := process.Spec{RunID: r.spec.RunID, Node: r.e.cfg.NodeID, Path: r.e.cfg.FFmpegPath, Args: args, Env: r.spec.Env}
	if stdin != nil {
		spec.Stdin = stdin
		defer stdin.Close() // the child holds its own copy
	}

	var stdoutR, stdoutW *os.File
	if len(g.Pushers) > 0 {
		var err error
		if stdoutR, stdoutW, err = os.Pipe(); err != nil {
			return nil, err
		}
		spec.Stdout = stdoutW
	}
	h, err := process.Start(spec, process.Callbacks{
		OnStderrLine: func(line string) { r.onStderr(tag, line) },
		OnProgressLine: func(line string) {
			progressLines = append(progressLines, line)
			if strings.HasPrefix(line, "progress=") {
				block := strings.Join(progressLines, "\n")
				progressLines = progressLines[:0]
				_ = ffmpeg.ReadProgress(strings.NewReader(block), func(p ffmpeg.Progress) { r.onEncoderProgress(enc, p) })
			}
		},
	})
	if stdoutW != nil {
		stdoutW.Close() // the child holds its own copy
	}
	if err != nil {
		if stdoutR != nil {
			stdoutR.Close()
		}
		return nil, err
	}
	enc.handle = h

	r.mu.Lock()
	r.encoders = append(r.encoders, enc)
	var pushers []*pusher
	for _, ps := range g.Pushers {
		p := newPusher(r, ps)
		p.enc = enc
		r.pushers[ps.DestinationID] = p
		pushers = append(pushers, p)
	}
	r.mu.Unlock()

	if stdoutR != nil {
		for _, p := range pushers {
			go p.loop()
		}
		go fanout(stdoutR, pushers)
	}
	return enc, nil
}

// Stop asks a run to stop gracefully. RunExited fires when it is gone.
func (e *Engine) Stop(runID string) error {
	r := e.get(runID)
	if r == nil || r.isExited() {
		return ErrRunNotFound
	}
	r.mu.Lock()
	r.stopping = true
	encs := append([]*encoder(nil), r.encoders...)
	r.mu.Unlock()
	for _, enc := range encs {
		go func(h *process.Handle) { _ = h.Stop(context.Background(), e.cfg.StopGrace) }(enc.handle)
	}
	return nil
}

// StopAll stops every active run and waits for them (used on shutdown).
func (e *Engine) StopAll(ctx context.Context) {
	e.mu.Lock()
	var runs []*run
	for _, r := range e.runs {
		if !r.isExited() {
			runs = append(runs, r)
		}
	}
	e.mu.Unlock()
	for _, r := range runs {
		_ = e.Stop(r.spec.RunID)
	}
	for _, r := range runs {
		select {
		case <-r.done:
		case <-ctx.Done():
			r.abort()
		}
	}
	e.stopRelays()
}

func (e *Engine) Snapshot(runID string) (Snapshot, bool) {
	r := e.get(runID)
	if r == nil {
		return Snapshot{}, false
	}
	return r.snapshot(), true
}

func (e *Engine) Active() []Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Snapshot, 0, len(e.runs))
	for _, r := range e.runs {
		if !r.isExited() {
			out = append(out, r.snapshot())
		}
	}
	return out
}

func (e *Engine) IsTracked(runID string) bool {
	if strings.HasPrefix(runID, RelayIDPrefix) {
		e.mu.Lock()
		defer e.mu.Unlock()
		rl := e.relays[strings.TrimPrefix(runID, RelayIDPrefix)]
		return rl != nil
	}
	r := e.get(runID)
	return r != nil && !r.isExited()
}

func (e *Engine) Logs(runID string) []ffmpeg.LogLine {
	r := e.get(runID)
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ffmpeg.LogLine(nil), r.buffer...)
}

func (e *Engine) LogPath(runID string) string {
	return filepath.Join(e.cfg.LogDir, filepath.Base(runID)+".log")
}

func (e *Engine) get(runID string) *run {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runs[runID]
}

// ---------------------------------------------------------------- run internals

func (r *run) onStderr(tag, raw string) {
	if strings.TrimSpace(raw) == "" {
		return
	}
	line := r.classifier.Classify(raw)
	line.Message = tag + line.Message
	r.mu.Lock()
	// Pusher errors (tagged "[→ …]") describe one destination, not the run.
	if line.Level == ffmpeg.LevelError && !strings.HasPrefix(tag, "[→") {
		if r.lastError == "" || !genericError(line.Message) {
			r.lastError = line.Message
		}
	}
	if line.Level != ffmpeg.LevelDebug {
		r.pending = append(r.pending, line)
		r.buffer = append(r.buffer, line)
		if over := len(r.buffer) - r.e.cfg.LogBufferLines; over > 0 {
			r.buffer = append(r.buffer[:0:0], r.buffer[over:]...)
		}
	}
	f := r.logFile
	r.mu.Unlock()
	if f != nil {
		fmt.Fprintf(f, "%s [%s] %s\n", time.Now().UTC().Format("15:04:05.000"), line.Level, line.Message)
	}
}

func (r *run) onEncoderProgress(enc *encoder, p ffmpeg.Progress) {
	r.mu.Lock()
	enc.progress = p
	if p.OutTime > enc.outTime {
		enc.outTime = p.OutTime
		enc.advancedAt = time.Now()
	}
	encBecameLive := !enc.live && (p.Frame > 0 || p.OutTime > 0)
	if encBecameLive {
		enc.live = true
	}
	becameLive := r.liveAt == nil && enc.live
	if becameLive {
		now := time.Now().UTC()
		r.liveAt = &now
	}
	emit := time.Since(r.lastProgress) >= r.e.cfg.ProgressInterval
	var agg ffmpeg.Progress
	if emit {
		r.lastProgress = time.Now()
		agg = r.aggregateLocked()
	}
	// Groups without pushers write straight to their destinations: their
	// outputs are live when the encoder is.
	var direct []string
	if encBecameLive && len(enc.group.Pushers) == 0 {
		for _, o := range enc.group.Pipeline.Outputs {
			direct = append(direct, o.ID)
		}
	}
	r.mu.Unlock()

	if becameLive {
		r.e.hooks.RunLive(r.spec.RunID, r.spec.BroadcastID)
	}
	for _, id := range direct {
		r.e.hooks.RunOutput(r.spec.RunID, r.spec.BroadcastID, OutputUpdate{DestinationID: id, Status: OutputLive})
	}
	if emit {
		r.e.hooks.RunProgress(r.spec.RunID, r.spec.BroadcastID, agg)
	}
}

// aggregateLocked merges encoder progress: frame/fps/speed from the first
// group, bitrate and size summed over all groups.
func (r *run) aggregateLocked() ffmpeg.Progress {
	if len(r.encoders) == 0 {
		return ffmpeg.Progress{}
	}
	agg := r.encoders[0].progress
	for _, e := range r.encoders[1:] {
		agg.BitrateKbps += e.progress.BitrateKbps
		agg.TotalSize += e.progress.TotalSize
		agg.DropFrames += e.progress.DropFrames
	}
	if agg.At.IsZero() {
		agg.At = time.Now().UTC()
	}
	return agg
}

func (r *run) flushLoop() {
	t := time.NewTicker(r.e.cfg.LogBatchInterval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-r.done:
		}
		r.mu.Lock()
		batch := r.pending
		r.pending = nil
		exited := r.exited
		r.mu.Unlock()
		if len(batch) > 0 {
			r.e.hooks.RunLogs(r.spec.RunID, r.spec.BroadcastID, batch)
		}
		if exited {
			return
		}
	}
}

// waitExit ends the run when any encoder exits: the others and every pusher
// are stopped, then RunExited reports the first encoder's outcome.
func (r *run) waitExit() {
	r.mu.Lock()
	encs := append([]*encoder(nil), r.encoders...)
	r.mu.Unlock()

	cases := make(chan *encoder, len(encs))
	for _, enc := range encs {
		go func(enc *encoder) { <-enc.handle.Done(); cases <- enc }(enc)
	}
	first := <-cases
	exit := first.handle.Exit()

	r.mu.Lock()
	stopping := r.stopping
	r.stopping = true
	pushers := make([]*pusher, 0, len(r.pushers))
	for _, p := range r.pushers {
		pushers = append(pushers, p)
	}
	r.mu.Unlock()

	for _, enc := range encs {
		if enc != first {
			_ = enc.handle.Stop(context.Background(), r.e.cfg.StopGrace)
		}
	}
	for _, p := range pushers {
		p.stop(r.e.cfg.StopGrace)
	}
	r.e.releaseRun(r.spec.RunID)

	r.mu.Lock()
	r.exited = true
	report := ExitReport{
		RunID: r.spec.RunID, BroadcastID: r.spec.BroadcastID,
		// A run Streamly ended itself (watchdog) is a failure, so recovery
		// restarts it, even though its encoders were asked to stop.
		Requested: (stopping || exit.Requested) && r.failReason == "", WentLive: r.liveAt != nil,
		ExitCode: exit.Code, Signal: exit.Signal, LastError: r.lastError,
	}
	if r.sourceErr != "" && !report.Requested {
		report.LastError = r.sourceErr // the encoder only saw its input end
	}
	if r.failReason != "" {
		report.LastError = r.failReason
	}
	if r.liveAt != nil {
		report.Uptime = time.Since(*r.liveAt)
	}
	in := r.spec.Groups[0].Pipeline.Input
	report.SourceEOF = !report.Requested && exit.Code == 0 && in.Type == ffmpeg.InputFile && !in.Loop
	f := r.logFile
	r.logFile = nil
	r.mu.Unlock()
	close(r.done)

	time.Sleep(r.e.cfg.LogBatchInterval)
	if f != nil {
		fmt.Fprintf(f, "# exited code=%d signal=%s requested=%v\n", exit.Code, exit.Signal, report.Requested)
		f.Close()
	}
	r.e.hooks.RunExited(report)

	time.AfterFunc(r.e.cfg.RetainExited, func() {
		r.e.mu.Lock()
		if cur, ok := r.e.runs[r.spec.RunID]; ok && cur == r {
			delete(r.e.runs, r.spec.RunID)
		}
		r.e.mu.Unlock()
	})
}

// watchdog fails a live run whose output stopped moving forward (see
// Config.StallTimeout).
func (r *run) watchdog() {
	limit := r.e.cfg.StallTimeout
	tick := limit / 6
	if tick < 200*time.Millisecond {
		tick = 200 * time.Millisecond
	} else if tick > 5*time.Second {
		tick = 5 * time.Second
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
		}
		r.mu.Lock()
		var stalled time.Duration
		if !r.stopping && !r.exited && r.liveAt != nil {
			for _, enc := range r.encoders {
				if idle := time.Since(enc.advancedAt); idle > limit {
					stalled = idle
					break
				}
			}
		}
		r.mu.Unlock()
		if stalled > 0 {
			r.fail(fmt.Sprintf("No new audio or video for %s: the source stopped sending, froze, or its timestamps jumped. "+
				"Restarting with a fresh source connection.", stalled.Round(time.Second)))
			return
		}
	}
}

// fail ends the run as a failure with the given reason: recovery then
// starts it again. The shared source connection is dropped too, so the
// next attempt opens a fresh one instead of reusing a broken stream.
func (r *run) fail(reason string) {
	r.mu.Lock()
	if r.stopping || r.exited || r.failReason != "" {
		r.mu.Unlock()
		return
	}
	r.failReason = reason
	r.stopping = true
	encs := append([]*encoder(nil), r.encoders...)
	r.mu.Unlock()

	r.onStderr("[watchdog] ", "[error] "+reason)
	r.e.dropRelaysOf(r.spec.RunID)
	for _, enc := range encs {
		go func(h *process.Handle) { _ = h.Stop(context.Background(), r.e.cfg.StopGrace) }(enc.handle)
	}
}

// abort kills everything immediately (start failure or shutdown timeout).
func (r *run) abort() {
	r.mu.Lock()
	r.stopping = true
	encs := append([]*encoder(nil), r.encoders...)
	pushers := make([]*pusher, 0, len(r.pushers))
	for _, p := range r.pushers {
		pushers = append(pushers, p)
	}
	f := r.logFile
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, enc := range encs {
		_ = enc.handle.Stop(ctx, 0)
	}
	for _, p := range pushers {
		p.stop(0)
	}
	r.e.releaseRun(r.spec.RunID)
	if f != nil && len(encs) == 0 {
		f.Close()
	}
}

func (r *run) setSourceError(msg string) {
	r.mu.Lock()
	r.sourceErr = msg
	r.mu.Unlock()
}

func (r *run) isExited() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exited
}

func (r *run) snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := Snapshot{RunID: r.spec.RunID, BroadcastID: r.spec.BroadcastID, StartedAt: r.startedAt,
		Progress: r.aggregateLocked(), Stopping: r.stopping, Exited: r.exited}
	if r.liveAt != nil {
		t := *r.liveAt
		s.LiveAt = &t
	}
	if len(r.encoders) > 0 {
		s.PID = r.encoders[0].handle.Identity.PID
	}
	if len(r.pushers) > 0 {
		s.Outputs = map[string]OutputUpdate{}
		for id, p := range r.pushers {
			s.Outputs[id] = p.state()
		}
	}
	return s
}

// genericError matches FFmpeg's closing summaries, which never explain the
// cause; the specific error logged before them is more useful.
func genericError(msg string) bool {
	m := strings.ToLower(msg)
	for _, g := range []string{"conversion failed", "error closing file", "error writing trailer", "exiting normally",
		"terminating thread", "error while filtering", "nothing was written into output file"} {
		if strings.Contains(m, g) {
			return true
		}
	}
	return false
}
