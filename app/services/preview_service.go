package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/goravel/framework/support/path"

	"streamly/app/platform"
	"streamly/internal/ffmpeg"
)

// Live source previews for the Studio: one small FFmpeg process per watched
// source turns it into 360p HLS under storage/previews/<source id>/, which
// the browser plays with hls.js. A preview stops when nobody has asked for it
// for previewIdle, and at most maxPreviews run at once.
const (
	maxPreviews  = 3
	previewIdle  = 25 * time.Second
	previewReady = 25 * time.Second
	// A running preview whose playlist has not changed for this long means
	// the source stopped sending video (a frozen IPTV channel, for example).
	previewStall = 20 * time.Second
)

// ErrPreviewFile is a request for a file the preview never writes.
var ErrPreviewFile = errors.New("not a preview file")

var previewFileRe = regexp.MustCompile(`^(index\.m3u8|seg\d{5}\.ts)$`)

type previewProc struct {
	cmd     *exec.Cmd
	started time.Time
	dir     string
	done    chan struct{}
	stderr  *tailBuffer
	mu      sync.Mutex
	last    time.Time
}

func (p *previewProc) touch() { p.mu.Lock(); p.last = time.Now(); p.mu.Unlock() }
func (p *previewProc) idle() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Since(p.last)
}

type PreviewService struct {
	p    *platform.Platform
	root string
	mu   sync.Mutex
	live map[string]*previewProc
	// sourceID → the agent run whose preview is shown (served by the agent)
	remote map[string]remotePreview
}

type remotePreview struct {
	node  *RemoteNode
	runID string
}

var (
	previewOnce sync.Once
	previewSvc  *PreviewService
)

func Previews() *PreviewService {
	previewOnce.Do(func() {
		previewSvc = &PreviewService{p: platform.Get(), root: path.Storage("previews"), live: map[string]*previewProc{}, remote: map[string]remotePreview{}}
		_ = os.RemoveAll(previewSvc.root) // leftovers from a previous run
		go previewSvc.reap()
	})
	return previewSvc
}

// PreviewInput resolves what a preview plays, and its name for messages.
type PreviewInput func(ctx context.Context) (ffmpeg.InputSpec, string, error)

// SourcePreviewInput previews a saved source.
func SourcePreviewInput(sourceID string) PreviewInput {
	return func(ctx context.Context) (ffmpeg.InputSpec, string, error) {
		src, err := Sources().Find(sourceID)
		if err != nil {
			return ffmpeg.InputSpec{}, "", err
		}
		in, err := Sources().Input(src)
		return in, src.Name, err
	}
}

// Playlist makes sure the preview of a source runs and returns its live
// playlist once the first segments exist.
func (s *PreviewService) Playlist(ctx context.Context, sourceID string) ([]byte, error) {
	return s.PlaylistFor(ctx, sourceID, SourcePreviewInput(sourceID))
}

// PlaylistFor is Playlist for any input; key names the preview (its
// segments are served under it).
func (s *PreviewService) PlaylistFor(ctx context.Context, sourceID string, resolve PreviewInput) ([]byte, error) {
	// A broadcast on an agent holds the source's connection: show the
	// source as that agent receives it instead of opening a second one.
	if n, runID, ok := Broadcasts().RemoteSourceRun(sourceID); ok {
		return s.remotePlaylist(ctx, sourceID, n, runID)
	}
	s.mu.Lock()
	delete(s.remote, sourceID)
	s.mu.Unlock()
	proc, err := s.ensure(ctx, sourceID, resolve)
	if err != nil {
		return nil, err
	}
	index := filepath.Join(proc.dir, "index.m3u8")
	deadline := time.Now().Add(previewReady)
	for {
		if b, err := os.ReadFile(index); err == nil && bytes.Contains(b, []byte(".ts")) {
			if st, err := os.Stat(index); err == nil && time.Since(st.ModTime()) > previewStall {
				s.Stop(sourceID)
				return nil, &ConflictError{Message: "The source stopped sending video. It may be offline or frozen; check it in Sources."}
			}
			proc.touch()
			return b, nil
		}
		select {
		case <-proc.done:
			return nil, &ConflictError{Message: "The preview stopped: " + cleanFFmpegError(proc.stderr.String())}
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return nil, &ConflictError{Message: "The source did not send any video in time. Check that it is live."}
		}
	}
}

func (s *PreviewService) remotePlaylist(ctx context.Context, sourceID string, n *RemoteNode, runID string) ([]byte, error) {
	s.Stop(sourceID) // a local preview of it would hold a second connection
	s.mu.Lock()
	s.remote[sourceID] = remotePreview{node: n, runID: runID}
	s.mu.Unlock()
	deadline := time.Now().Add(previewReady)
	for {
		d, err := n.PreviewFile(runID, "index.m3u8")
		if err != nil {
			return nil, &ConflictError{Message: "The preview from " + n.name + " failed: " + err.Error()}
		}
		if !d.Pending {
			return d.Data, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return nil, &ConflictError{Message: "The source did not send any video in time on " + n.name + "."}
		}
	}
}

// Segment returns one segment of a running preview.
func (s *PreviewService) Segment(sourceID, name string) ([]byte, error) {
	if !previewFileRe.MatchString(name) || strings.HasSuffix(name, ".m3u8") {
		return nil, ErrPreviewFile
	}
	s.mu.Lock()
	rp, remote := s.remote[sourceID]
	s.mu.Unlock()
	if remote {
		d, err := rp.node.PreviewFile(rp.runID, name)
		if err != nil || len(d.Data) == 0 {
			return nil, ErrNotFound
		}
		return d.Data, nil
	}
	s.mu.Lock()
	proc := s.live[sourceID]
	s.mu.Unlock()
	if proc == nil {
		return nil, ErrNotFound
	}
	proc.touch()
	b, err := os.ReadFile(filepath.Join(proc.dir, name))
	if err != nil {
		return nil, ErrNotFound // already rotated out
	}
	return b, nil
}

func (s *PreviewService) ensure(ctx context.Context, sourceID string, resolve PreviewInput) (*previewProc, error) {
	s.mu.Lock()
	if proc := s.live[sourceID]; proc != nil {
		s.mu.Unlock()
		proc.touch()
		return proc, nil
	}
	s.mu.Unlock()

	in, name, err := resolve(ctx)
	if err != nil {
		return nil, err
	}
	// IPTV accounts allow few connections; a running broadcast has priority.
	release, err := IPTVGuard().Acquire(in.URL, ConnPreview, "preview:"+sourceID, name, func() { s.StopAndWait(sourceID) })
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()
	Sources().PinHLSVariant(ctx, &in, 360)
	env, err := s.p.FFmpegEnv()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(s.root, sourceID)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	caps := s.p.Capabilities()
	args, err := ffmpeg.BuildPreviewArgs(in, dir, caps == nil || caps.AtLeast(7))
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if proc := s.live[sourceID]; proc != nil { // started meanwhile
		return proc, nil
	}
	for len(s.live) >= maxPreviews {
		s.stopLocked(s.oldestLocked())
	}
	cmd := exec.Command(s.p.FFmpegPath, args...)
	cmd.Env = env
	stderr := &tailBuffer{max: 4096}
	cmd.Stderr = stderr
	// The preview must not outlive Streamly.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start preview: %w", err)
	}
	proc := &previewProc{cmd: cmd, started: time.Now(), dir: dir, done: make(chan struct{}), stderr: stderr, last: time.Now()}
	s.live[sourceID] = proc
	started = true
	go func() {
		_ = cmd.Wait()
		release()
		close(proc.done)
		s.mu.Lock()
		if s.live[sourceID] == proc {
			delete(s.live, sourceID)
		}
		s.mu.Unlock()
		// Keep the files a moment so a failed start can still be reported.
		time.AfterFunc(5*time.Second, func() { _ = os.RemoveAll(dir) })
	}()
	s.p.Logger.Info("preview started", "source_id", sourceID)
	return proc, nil
}

func (s *PreviewService) oldestLocked() string {
	var id string
	var idle time.Duration = -1
	for k, p := range s.live {
		if d := p.idle(); d > idle {
			id, idle = k, d
		}
	}
	return id
}

func (s *PreviewService) stopLocked(id string) {
	proc := s.live[id]
	if proc == nil {
		return
	}
	delete(s.live, id)
	_ = proc.cmd.Process.Signal(syscall.SIGTERM)
	go func() {
		select {
		case <-proc.done:
		case <-time.After(3 * time.Second):
			_ = proc.cmd.Process.Kill()
		}
	}()
}

// StopPreview ends the preview of a source, if one runs (the source changed
// or was deleted). It does not start the preview service.
func StopPreview(sourceID string) {
	if previewSvc != nil {
		previewSvc.Stop(sourceID)
	}
}

// Stop ends the preview of a source, if any.
func (s *PreviewService) Stop(sourceID string) {
	s.mu.Lock()
	s.stopLocked(sourceID)
	s.mu.Unlock()
}

// StopAndWait stops a preview and waits (up to 5 s) until its connection is
// closed, so whoever takes over the IPTV account isn't refused.
func (s *PreviewService) StopAndWait(sourceID string) {
	s.mu.Lock()
	proc := s.live[sourceID]
	s.stopLocked(sourceID)
	s.mu.Unlock()
	if proc != nil {
		select {
		case <-proc.done:
		case <-time.After(5 * time.Second):
		}
	}
}

func (s *PreviewService) reap() {
	for range time.Tick(5 * time.Second) {
		s.mu.Lock()
		for id, p := range s.live {
			if p.idle() > previewIdle {
				s.p.Logger.Info("preview stopped (idle)", "source_id", id)
				s.stopLocked(id)
			}
		}
		s.mu.Unlock()
	}
}

func cleanFFmpegError(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for _, l := range lines {
		if hint := ffmpeg.HTTPHint(l); hint != "" {
			return capitalize(hint) + "."
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			if len(l) > 200 {
				l = l[:200]
			}
			return l
		}
	}
	return "FFmpeg exited without an error message."
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
