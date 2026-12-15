package agent

import (
	"bytes"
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

	"streamly/internal/ffmpeg"
	"streamly/internal/node"
)

// Studio previews of broadcasts running here. The panel can't open the
// source itself (an IPTV account allows one connection, and this server
// holds it), so it asks for the preview here: a small FFmpeg reads the
// source relay the broadcast already uses and writes HLS, which the panel
// fetches file by file over the agent connection.

const (
	previewIdle = 25 * time.Second
	// A preview whose playlist stopped changing for this long is restarted
	// on the next request (the relay ended under it, for example).
	previewStall = 20 * time.Second
)

var previewName = regexp.MustCompile(`^(index\.m3u8|seg\d{5}\.ts)$`)

type tapPreview struct {
	dir    string
	cmd    *exec.Cmd
	detach func()
	done   chan struct{}
	stderr *capped

	mu   sync.Mutex
	last time.Time
}

func (p *tapPreview) touch() { p.mu.Lock(); p.last = time.Now(); p.mu.Unlock() }
func (p *tapPreview) idle() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Since(p.last)
}

func (p *tapPreview) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *tapPreview) stop() {
	p.detach() // EOF on FFmpeg's stdin: it finishes and exits
	go func() {
		select {
		case <-p.done:
		case <-time.After(3 * time.Second):
			_ = p.cmd.Process.Kill()
		}
		_ = os.RemoveAll(p.dir)
	}()
}

type previews struct {
	mu   sync.Mutex
	live map[string]*tapPreview // run id →
}

// previewFile returns a file of the preview of runID, starting it on the
// playlist request when it isn't running.
func (a *Agent) previewFile(req node.PreviewFile) (node.PreviewData, error) {
	if !previewName.MatchString(req.Name) {
		return node.PreviewData{}, errors.New("not a preview file")
	}
	a.prev.mu.Lock()
	p := a.prev.live[req.RunID]
	if p != nil && p.exited() {
		delete(a.prev.live, req.RunID)
		p = nil
	}
	a.prev.mu.Unlock()

	playlist := req.Name == "index.m3u8"
	if p == nil {
		if !playlist {
			return node.PreviewData{}, errors.New("the preview isn't running")
		}
		var err error
		if p, err = a.startPreview(req.RunID); err != nil {
			return node.PreviewData{}, err
		}
	}
	p.touch()
	b, err := os.ReadFile(filepath.Join(p.dir, req.Name))
	if playlist {
		if err != nil || !bytes.Contains(b, []byte(".ts")) {
			if p.exited() {
				return node.PreviewData{}, fmt.Errorf("the preview stopped: %s", lastLine(p.stderr.String()))
			}
			return node.PreviewData{Pending: true}, nil
		}
		if st, err := os.Stat(filepath.Join(p.dir, req.Name)); err == nil && time.Since(st.ModTime()) > previewStall {
			a.stopPreview(req.RunID)
			return node.PreviewData{}, errors.New("the source stopped sending video")
		}
	} else if err != nil {
		return node.PreviewData{}, errors.New("segment gone") // rotated out
	}
	return node.PreviewData{Data: b}, nil
}

func (a *Agent) startPreview(runID string) (*tapPreview, error) {
	a.prev.mu.Lock()
	defer a.prev.mu.Unlock()
	if p := a.prev.live[runID]; p != nil && !p.exited() {
		return p, nil
	}
	in, detach, err := a.engine.PreviewInput(runID)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(a.dataDir, "previews", filepath.Base(runID))
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		in.Close()
		detach()
		return nil, err
	}
	args, err := ffmpeg.BuildTapPreviewArgs(dir)
	if err != nil {
		in.Close()
		detach()
		return nil, err
	}
	cmd := exec.Command(a.ffmpegPath, args...)
	cmd.Stdin = in
	stderr := &capped{b: &bytes.Buffer{}, max: 4096}
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		in.Close()
		detach()
		return nil, fmt.Errorf("start preview: %w", err)
	}
	in.Close() // FFmpeg has its own copy
	p := &tapPreview{dir: dir, cmd: cmd, detach: detach, done: make(chan struct{}), stderr: stderr, last: time.Now()}
	go func() {
		_ = cmd.Wait()
		close(p.done)
		detach()
	}()
	a.prev.live[runID] = p
	a.logger.Info("studio preview started", "run_id", runID)
	return p, nil
}

func (a *Agent) stopPreview(runID string) {
	a.prev.mu.Lock()
	p := a.prev.live[runID]
	delete(a.prev.live, runID)
	a.prev.mu.Unlock()
	if p != nil {
		p.stop()
	}
}

// reapPreviews stops previews nobody watches any more.
func (a *Agent) reapPreviews() {
	for range time.Tick(5 * time.Second) {
		var idle []string
		a.prev.mu.Lock()
		for id, p := range a.prev.live {
			if p.idle() > previewIdle || p.exited() {
				idle = append(idle, id)
			}
		}
		a.prev.mu.Unlock()
		for _, id := range idle {
			a.stopPreview(id)
		}
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return l
	}
	return "FFmpeg exited without an error message"
}

// capped keeps the last max bytes written.
type capped struct {
	mu  sync.Mutex
	b   *bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.b.Write(p)
	if over := c.b.Len() - c.max; over > 0 {
		c.b.Next(over)
	}
	return len(p), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.b.String()
}
