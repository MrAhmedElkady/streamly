package broadcast

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"streamly/internal/ffmpeg"
	"streamly/internal/process"
)

// tsChunk is a multiple of the 188-byte MPEG-TS packet so every chunk a
// pusher receives starts on a packet boundary.
const tsChunk = 188 * 348 // 65,424 bytes

// keyWait is how long a new connection waits for a video keyframe before
// it takes the stream as it is (a source with very long GOPs).
const keyWait = 10 * time.Second

// encoderIdle is how long the encoder may produce nothing before a quiet
// destination is blamed on it instead of on the destination.
const encoderIdle = 3 * time.Second

// pusher keeps one destination connected: it runs a copy-only FFmpeg fed
// from the encoder's MPEG-TS, and restarts it with backoff when it fails.
type pusher struct {
	r    *run
	enc  *encoder // the encoder this destination copies
	spec PusherSpec
	ch   chan []byte

	mu         sync.Mutex
	status     OutputStatus
	bytes      int64
	reconnects int
	lastErr    string
	retryIn    int
	handle     *process.Handle
	stdin      *os.File
	stopped    bool
	stopCh     chan struct{}
	overflow   bool
	waitKey    bool      // a new connection: start at the next keyframe
	waitSince  time.Time // when waitKey was set
}

func newPusher(r *run, spec PusherSpec) *pusher {
	return &pusher{r: r, spec: spec, ch: make(chan []byte, r.e.cfg.PusherBufferChunks), status: OutputConnecting,
		stopCh: make(chan struct{})}
}

// offer queues a chunk without ever blocking the encoder. If the queue is
// full the destination is too slow: drop it and restart it. A connection
// that just started gets the program tables, then the stream from the next
// video keyframe (key is its offset in chunk, or -1).
func (p *pusher) offer(chunk []byte, key int, header []byte, hasVideo bool) {
	p.mu.Lock()
	running := p.handle != nil && !p.stopped
	if running && p.waitKey {
		switch {
		case key >= 0 && header != nil:
			chunk = append(append(make([]byte, 0, len(header)+len(chunk)-key), header...), chunk[key:]...)
			p.waitKey = false
		case header != nil && !hasVideo, time.Since(p.waitSince) > keyWait:
			p.waitKey = false
		default:
			running = false // still waiting for a keyframe
		}
	}
	p.mu.Unlock()
	if !running {
		return
	}
	select {
	case p.ch <- chunk:
	default:
		p.mu.Lock()
		first := !p.overflow
		p.overflow = true
		h := p.handle
		p.mu.Unlock()
		if first && h != nil {
			p.r.onStderr("[→ "+p.spec.Label+"] ", "[warning] destination fell too far behind; reconnecting")
			_ = process.KillGroup(h.Identity.PID, syscall.SIGKILL)
		}
	}
}

func (p *pusher) loop() {
	tag := "[→ " + p.spec.Label + "] "
	attempt, inputFailures := 0, 0
	for {
		if p.isStopped() {
			return
		}
		p.drain()
		live, err := p.runOnce(tag)
		if p.isStopped() {
			p.setState(OutputStopped, "", 0)
			return
		}
		if live {
			attempt = 0 // it worked for a while: start the backoff over
			inputFailures = 0
		}
		attempt++
		delay := Backoff(attempt, 2*time.Second, p.r.e.cfg.PusherBackoffMax)
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		p.mu.Lock()
		if p.lastErr != "" {
			msg = p.lastErr
		}
		p.reconnects++
		p.mu.Unlock()
		// The encoded stream itself is unreadable (no audio or video
		// parameters): reconnecting this destination can't fix that, only a
		// fresh start of the whole run can.
		if !live && unreadableInput(msg) {
			inputFailures++
			if inputFailures >= p.r.e.cfg.PusherInputFailures {
				p.r.fail(fmt.Sprintf("%s couldn't reconnect %d times: the encoded stream is missing audio or video (%s). "+
					"Restarting the broadcast with a fresh source connection.", p.spec.Label, inputFailures, msg))
			}
		} else {
			inputFailures = 0
		}
		p.setState(OutputReconnecting, msg, int(delay.Seconds()+0.5))
		select {
		case <-time.After(delay):
		case <-p.stopCh:
			p.setState(OutputStopped, "", 0)
			return
		}
	}
}

// runOnce runs one push process until it exits. It reports whether the
// destination was live at some point.
func (p *pusher) runOnce(tag string) (bool, error) {
	args, err := ffmpeg.BuildPushArgs(p.spec.URL, p.spec.Format, 3)
	if err != nil {
		return false, err
	}
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return false, err
	}
	var progressLines []string
	wentLive := false
	lastStats := time.Time{}
	var advMu sync.Mutex
	lastFrame, advancedAt := int64(-1), time.Now()
	h, err := process.Start(process.Spec{RunID: p.r.spec.RunID, Node: p.r.e.cfg.NodeID, Path: p.r.e.cfg.FFmpegPath, Args: args, Env: p.r.spec.Env, Stdin: stdinR},
		process.Callbacks{
			OnStderrLine: func(line string) {
				l := p.r.classifier.Classify(line)
				if l.Level == ffmpeg.LevelError && !genericError(l.Message) {
					p.mu.Lock()
					p.lastErr = l.Message
					p.mu.Unlock()
				}
				p.r.onStderr(tag, line)
			},
			OnProgressLine: func(line string) {
				progressLines = append(progressLines, line)
				if !strings.HasPrefix(line, "progress=") {
					return
				}
				block := strings.Join(progressLines, "\n")
				progressLines = progressLines[:0]
				_ = ffmpeg.ReadProgress(strings.NewReader(block), func(pr ffmpeg.Progress) {
					p.mu.Lock()
					if pr.TotalSize > 0 {
						p.bytes = pr.TotalSize
					}
					p.mu.Unlock()
					advMu.Lock()
					if pr.Frame > lastFrame {
						lastFrame, advancedAt = pr.Frame, time.Now()
					}
					advMu.Unlock()
					if !wentLive && (pr.TotalSize > 0 || pr.Frame > 0) {
						wentLive = true
						p.mu.Lock()
						p.lastErr = ""
						p.mu.Unlock()
						p.setState(OutputLive, "", 0)
						lastStats = time.Now()
					} else if wentLive && time.Since(lastStats) >= p.r.e.cfg.OutputStatsInterval {
						lastStats = time.Now()
						p.emit()
					}
				})
			},
		})
	stdinR.Close()
	if err != nil {
		stdinW.Close()
		return false, err
	}
	p.mu.Lock()
	p.handle, p.stdin, p.overflow = h, stdinW, false
	p.waitKey, p.waitSince = true, time.Now()
	if p.stopped {
		p.mu.Unlock()
		stdinW.Close()
		_ = h.Stop(context.Background(), time.Second)
		return false, nil
	}
	p.mu.Unlock()
	p.setState(OutputConnecting, "", 0)

	// A destination that stays connected but stops taking video (seen with
	// Telegram: 0.1 fps for hours) is reconnected.
	if limit := p.r.e.cfg.StallTimeout; limit > 0 {
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-h.Done():
					return
				case <-t.C:
				}
				// The encoder itself is producing nothing (its source
				// dropped): no destination can take video, and reconnecting
				// them won't help. Their clock starts again with the encoder.
				if p.enc != nil {
					p.r.mu.Lock()
					encQuiet := time.Since(p.enc.advancedAt) > encoderIdle
					p.r.mu.Unlock()
					if encQuiet {
						advMu.Lock()
						advancedAt = time.Now()
						advMu.Unlock()
						continue
					}
				}
				advMu.Lock()
				idle, hasVideo := time.Since(advancedAt), lastFrame > 0
				advMu.Unlock()
				// Audio-only streams have no frames to watch.
				if hasVideo && wentLiveNow(p) && idle > limit {
					p.r.onStderr(tag, fmt.Sprintf("[warning] the destination took no video for %s; reconnecting", idle.Round(time.Second)))
					_ = process.KillGroup(h.Identity.PID, syscall.SIGKILL)
					return
				}
			}
		}()
	}

	// Copy queued chunks into the process until it exits or the queue closes.
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case chunk := <-p.ch:
				if _, err := stdinW.Write(chunk); err != nil {
					return // process gone (EPIPE)
				}
			case <-h.Done():
				return
			}
		}
	}()
	<-h.Done()
	stdinW.Close()
	<-writerDone
	p.mu.Lock()
	p.handle, p.stdin = nil, nil
	p.mu.Unlock()
	exit := h.Exit()
	if exit.Code != 0 && !exit.Requested {
		return wentLive, errors.New("destination disconnected")
	}
	return wentLive, nil
}

// wentLiveNow reports whether this destination is currently live.
func wentLiveNow(p *pusher) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status == OutputLive
}

// unreadableInput tells FFmpeg errors about the encoded stream (missing
// audio or video parameters) from errors about the destination.
func unreadableInput(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{"could not write header", "sample rate not set", "dimensions not set",
		"could not find codec parameters", "non-existing pps", "no frame!"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// drain discards chunks queued while the destination was down, so a new
// connection starts close to live instead of replaying stale video.
func (p *pusher) drain() {
	for {
		select {
		case <-p.ch:
		default:
			return
		}
	}
}

func (p *pusher) stop(grace time.Duration) {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	close(p.stopCh)
	h, w := p.handle, p.stdin
	p.mu.Unlock()
	if w != nil {
		w.Close() // EOF lets FFmpeg finish the FLV cleanly
	}
	if h != nil {
		select {
		case <-h.Done():
		case <-time.After(grace + time.Second):
			_ = h.Stop(context.Background(), time.Second)
		}
	}
}

func (p *pusher) isStopped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopped
}

func (p *pusher) setState(s OutputStatus, errMsg string, retryIn int) {
	p.mu.Lock()
	p.status, p.retryIn = s, retryIn
	if errMsg != "" {
		p.lastErr = errMsg
	}
	p.mu.Unlock()
	p.emit()
}

func (p *pusher) state() OutputUpdate {
	p.mu.Lock()
	defer p.mu.Unlock()
	u := OutputUpdate{DestinationID: p.spec.DestinationID, Status: p.status, BytesSent: p.bytes, Reconnects: p.reconnects, RetryIn: p.retryIn}
	if p.status != OutputLive {
		u.Error = p.lastErr
	}
	return u
}

func (p *pusher) emit() {
	p.r.e.hooks.RunOutput(p.r.spec.RunID, p.r.spec.BroadcastID, p.state())
}

// fanout reads the encoder's MPEG-TS and offers each chunk to every pusher.
// It never blocks on a pusher; when the encoder exits it closes the queues.
func fanout(src *os.File, pushers []*pusher) {
	defer src.Close()
	ts := newTSTracker()
	for {
		buf := make([]byte, tsChunk)
		n, err := io.ReadFull(src, buf)
		if n > 0 {
			chunk := buf[:n]
			key := ts.scan(chunk)
			header, hasVideo := ts.header(), ts.hasVideo()
			for _, p := range pushers {
				p.offer(chunk, key, header, hasVideo)
			}
		}
		if err != nil {
			// Encoder gone: waitExit stops the pushers, which closes their stdin.
			return
		}
	}
}
