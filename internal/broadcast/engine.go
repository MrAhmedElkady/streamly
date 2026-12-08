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
type RunSpec struct {
	RunID       string
	BroadcastID string
	Pipeline    ffmpeg.PipelineSpec
	Env         []string // base environment (egress proxy already applied)
	Secrets     []string // redacted from every log line
}

// ExitReport is delivered once per run when its process ends.
type ExitReport struct {
	RunID       string
	BroadcastID string
	Requested   bool          // ended because Stop was called
	WentLive    bool          // produced output at some point
	Uptime      time.Duration // time since it went live (0 if never)
	ExitCode    int
	Signal      string
	LastError   string // last error-level log line, redacted
	SourceEOF   bool   // clean exit while reading a finite source
}

// Hooks receive engine events. Calls come from engine goroutines and must
// return quickly (persist asynchronously if needed).
type Hooks interface {
	RunLive(runID, broadcastID string)
	RunProgress(runID, broadcastID string, p ffmpeg.Progress)  // at most once per ProgressInterval
	RunLogs(runID, broadcastID string, lines []ffmpeg.LogLine) // batched every LogBatchInterval
	RunExited(report ExitReport)
}

// Snapshot is the live view of one run.
type Snapshot struct {
	RunID       string          `json:"run_id"`
	BroadcastID string          `json:"broadcast_id"`
	PID         int             `json:"pid"`
	StartedAt   time.Time       `json:"started_at"`
	LiveAt      *time.Time      `json:"live_at,omitempty"`
	Progress    ffmpeg.Progress `json:"progress"`
	Stopping    bool            `json:"stopping"`
	Exited      bool            `json:"exited"`
}

type Config struct {
	FFmpegPath       string
	LogDir           string // per-run log files; created if missing
	StopGrace        time.Duration
	ProgressInterval time.Duration
	LogBatchInterval time.Duration
	LogBufferLines   int
	RetainExited     time.Duration // keep snapshots/logs of finished runs this long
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

	mu   sync.Mutex
	runs map[string]*run
}

type run struct {
	spec       RunSpec
	handle     *process.Handle
	classifier *ffmpeg.Classifier
	logFile    *os.File

	mu           sync.Mutex
	startedAt    time.Time
	liveAt       *time.Time
	progress     ffmpeg.Progress
	lastProgress time.Time
	lastError    string
	pending      []ffmpeg.LogLine
	buffer       []ffmpeg.LogLine // ring buffer for the live log view
	stopping     bool
	exited       bool
	exitedAt     time.Time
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
	if cfg.LogDir != "" {
		if err := os.MkdirAll(cfg.LogDir, 0o750); err != nil {
			return nil, err
		}
	}
	return &Engine{cfg: cfg, hooks: hooks, runs: map[string]*run{}}, nil
}

// Start builds the FFmpeg arguments and launches the process. It returns once
// the process has started; liveness and exit arrive through Hooks.
func (e *Engine) Start(spec RunSpec) (process.Identity, error) {
	spec.Pipeline.ProgressFD = 3
	args, err := ffmpeg.BuildArgs(spec.Pipeline)
	if err != nil {
		return process.Identity{}, err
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
	r := &run{spec: spec, classifier: ffmpeg.NewClassifier(spec.Secrets...), startedAt: time.Now().UTC()}
	e.runs[spec.RunID] = r
	e.mu.Unlock()

	if e.cfg.LogDir != "" {
		if f, err := os.OpenFile(e.LogPath(spec.RunID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640); err == nil {
			r.logFile = f
			fmt.Fprintf(f, "# run %s broadcast %s started %s\n# ffmpeg %s\n", spec.RunID, spec.BroadcastID,
				r.startedAt.Format(time.RFC3339), r.classifier.Redact(strings.Join(args, " ")))
		}
	}

	var progressLines []string
	handle, err := process.Start(process.Spec{
		RunID: spec.RunID,
		Path:  e.cfg.FFmpegPath,
		Args:  args,
		Env:   spec.Env,
	}, process.Callbacks{
		OnStderrLine: func(line string) { e.onStderr(r, line) },
		OnProgressLine: func(line string) {
			// Collect one -progress block, parse it when it ends.
			progressLines = append(progressLines, line)
			if strings.HasPrefix(line, "progress=") {
				block := strings.Join(progressLines, "\n")
				progressLines = progressLines[:0]
				_ = ffmpeg.ReadProgress(strings.NewReader(block), func(p ffmpeg.Progress) { e.onProgress(r, p) })
			}
		},
	})
	if err != nil {
		e.mu.Lock()
		delete(e.runs, spec.RunID)
		e.mu.Unlock()
		if r.logFile != nil {
			r.logFile.Close()
		}
		return process.Identity{}, fmt.Errorf("start ffmpeg: %w", err)
	}
	r.mu.Lock()
	r.handle = handle
	r.mu.Unlock()

	go e.flushLoop(r)
	go e.waitExit(r)
	return handle.Identity, nil
}

// Stop asks a run to stop gracefully. It returns immediately; RunExited fires
// when the process is gone.
func (e *Engine) Stop(runID string) error {
	r := e.get(runID)
	if r == nil || r.isExited() {
		return ErrRunNotFound
	}
	r.mu.Lock()
	r.stopping = true
	h := r.handle
	r.mu.Unlock()
	go func() { _ = h.Stop(context.Background(), e.cfg.StopGrace) }()
	return nil
}

// StopAll stops every active run and waits for them (used on shutdown).
func (e *Engine) StopAll(ctx context.Context) {
	e.mu.Lock()
	var handles []*process.Handle
	for _, r := range e.runs {
		if !r.isExited() {
			r.mu.Lock()
			r.stopping = true
			handles = append(handles, r.handle)
			r.mu.Unlock()
		}
	}
	e.mu.Unlock()
	var wg sync.WaitGroup
	for _, h := range handles {
		wg.Add(1)
		go func(h *process.Handle) { defer wg.Done(); _ = h.Stop(ctx, e.cfg.StopGrace) }(h)
	}
	wg.Wait()
}

func (e *Engine) Snapshot(runID string) (Snapshot, bool) {
	r := e.get(runID)
	if r == nil {
		return Snapshot{}, false
	}
	return r.snapshot(), true
}

// Active lists runs whose process is still running.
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

// IsTracked reports whether the engine owns a live process for runID.
func (e *Engine) IsTracked(runID string) bool {
	r := e.get(runID)
	return r != nil && !r.isExited()
}

// Logs returns the buffered log lines of a run (newest last).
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

func (e *Engine) onStderr(r *run, raw string) {
	if strings.TrimSpace(raw) == "" {
		return
	}
	line := r.classifier.Classify(raw)
	r.mu.Lock()
	if line.Level == ffmpeg.LevelError && (r.lastError == "" || !genericError(line.Message)) {
		r.lastError = line.Message
	}
	if line.Level != ffmpeg.LevelDebug {
		r.pending = append(r.pending, line)
		r.buffer = append(r.buffer, line)
		if over := len(r.buffer) - e.cfg.LogBufferLines; over > 0 {
			r.buffer = append(r.buffer[:0:0], r.buffer[over:]...)
		}
	}
	f := r.logFile
	r.mu.Unlock()
	if f != nil {
		fmt.Fprintf(f, "%s [%s] %s\n", time.Now().UTC().Format("15:04:05.000"), line.Level, line.Message)
	}
}

func (e *Engine) onProgress(r *run, p ffmpeg.Progress) {
	r.mu.Lock()
	r.progress = p
	becameLive := r.liveAt == nil && (p.Frame > 0 || p.OutTime > 0)
	if becameLive {
		now := time.Now().UTC()
		r.liveAt = &now
	}
	emit := time.Since(r.lastProgress) >= e.cfg.ProgressInterval
	if emit {
		r.lastProgress = time.Now()
	}
	r.mu.Unlock()

	if becameLive {
		e.hooks.RunLive(r.spec.RunID, r.spec.BroadcastID)
	}
	if emit {
		e.hooks.RunProgress(r.spec.RunID, r.spec.BroadcastID, p)
	}
}

func (e *Engine) flushLoop(r *run) {
	t := time.NewTicker(e.cfg.LogBatchInterval)
	defer t.Stop()
	for {
		<-t.C
		r.mu.Lock()
		batch := r.pending
		r.pending = nil
		exited := r.exited
		r.mu.Unlock()
		if len(batch) > 0 {
			e.hooks.RunLogs(r.spec.RunID, r.spec.BroadcastID, batch)
		}
		if exited {
			return
		}
	}
}

func (e *Engine) waitExit(r *run) {
	<-r.handle.Done()
	exit := r.handle.Exit()

	r.mu.Lock()
	r.exited = true
	r.exitedAt = time.Now()
	report := ExitReport{
		RunID: r.spec.RunID, BroadcastID: r.spec.BroadcastID,
		Requested: r.stopping || exit.Requested, WentLive: r.liveAt != nil,
		ExitCode: exit.Code, Signal: exit.Signal, LastError: r.lastError,
	}
	if r.liveAt != nil {
		report.Uptime = time.Since(*r.liveAt)
	}
	finite := r.spec.Pipeline.Input.Type == ffmpeg.InputFile && !r.spec.Pipeline.Input.Loop
	report.SourceEOF = !report.Requested && exit.Code == 0 && finite
	f := r.logFile
	r.logFile = nil
	r.mu.Unlock()

	time.Sleep(e.cfg.LogBatchInterval) // let the flush loop deliver the last lines
	if f != nil {
		fmt.Fprintf(f, "# exited code=%d signal=%s requested=%v\n", exit.Code, exit.Signal, report.Requested)
		f.Close()
	}
	e.hooks.RunExited(report)

	time.AfterFunc(e.cfg.RetainExited, func() {
		e.mu.Lock()
		if cur, ok := e.runs[r.spec.RunID]; ok && cur == r {
			delete(e.runs, r.spec.RunID)
		}
		e.mu.Unlock()
	})
}

func (r *run) isExited() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exited
}

func (r *run) snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := Snapshot{RunID: r.spec.RunID, BroadcastID: r.spec.BroadcastID, StartedAt: r.startedAt, Progress: r.progress,
		Stopping: r.stopping, Exited: r.exited}
	if r.liveAt != nil {
		t := *r.liveAt
		s.LiveAt = &t
	}
	if r.handle != nil {
		s.PID = r.handle.Identity.PID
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
