package broadcast

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"streamly/internal/ffmpeg"
	"streamly/internal/process"
)

// A relay opens a network source once and feeds its packets, remuxed to
// MPEG-TS without re-encoding, to every encoder on this node that uses the
// same source: two broadcasts of one IPTV channel (each with its own Studio
// overlay or profile) then hold one connection to the provider, not two.
//
// Encoders read the relay on stdin (ffmpeg.InputRelay). When the source
// fails, the relay ends and every encoder sees end of input, so each run
// exits and recovers as it would have with its own connection. The relay
// stops RelayLinger after its last encoder leaves, so a restart reuses it.

// RelayLinger is how long an unused relay stays open (restarts reuse it).
var RelayLinger = 5 * time.Second

// relayQueueChunks bounds each encoder's queue (64 KiB chunks). An encoder
// this far behind is cut off; its run exits and restarts.
const relayQueueChunks = 128

// RelayIDPrefix marks relay processes (their STREAMLY_RUN_ID).
const RelayIDPrefix = "relay-"

type relay struct {
	e      *Engine
	key    string
	id     string
	handle *process.Handle

	mu      sync.Mutex
	subs    map[string]*relaySub
	lastErr string
	linger  *time.Timer
	closed  bool
}

type relaySub struct {
	id   string // runID/group index
	run  *run
	w    *os.File
	ch   chan []byte
	once sync.Once
	done chan struct{}
}

// relayKey identifies a source: two inputs with the same key are the same
// stream and can share one connection.
func relayKey(in ffmpeg.InputSpec) string {
	h := sha256.Sum256([]byte(strings.Join([]string{string(in.Type), in.URL, in.UserAgent, in.Referer,
		fmt.Sprint(in.Playlist, in.Reconnect, in.Timeout)}, "\x00")))
	return hex.EncodeToString(h[:12])
}

// subscribe attaches one encoder of r to the relay for in, starting the
// relay if none is running. It returns the read end of the encoder's stdin.
func (e *Engine) subscribe(in ffmpeg.InputSpec, env []string, r *run, subID string) (*os.File, error) {
	key := relayKey(in)
	e.mu.Lock()
	rl := e.relays[key]
	if rl != nil {
		rl.mu.Lock()
		if rl.closed {
			rl.mu.Unlock()
			rl = nil
		} else {
			rl.mu.Unlock()
		}
	}
	if rl == nil {
		var err error
		if rl, err = e.startRelay(key, in, env); err != nil {
			e.mu.Unlock()
			return nil, err
		}
		e.relays[key] = rl
	}
	e.mu.Unlock()

	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	sub := &relaySub{id: subID, run: r, w: pw, ch: make(chan []byte, relayQueueChunks), done: make(chan struct{})}
	rl.mu.Lock()
	if rl.closed { // ended between the lookup and now
		rl.mu.Unlock()
		pr.Close()
		pw.Close()
		return nil, fmt.Errorf("the source relay ended while starting: %s", rl.lastErrOr("source closed"))
	}
	if rl.linger != nil {
		rl.linger.Stop()
		rl.linger = nil
	}
	rl.subs[subID] = sub
	n := len(rl.subs)
	rl.mu.Unlock()
	go sub.write(rl)
	if n > 1 {
		r.onStderr("[source] ", fmt.Sprintf("[info] sharing the source connection with %d other encoder(s) on this server", n-1))
	}
	return pr, nil
}

func (e *Engine) startRelay(key string, in ffmpeg.InputSpec, env []string) (*relay, error) {
	args, err := ffmpeg.BuildRelayArgs(in)
	if err != nil {
		return nil, err
	}
	rl := &relay{e: e, key: key, id: RelayIDPrefix + key, subs: map[string]*relaySub{}}
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	h, err := process.Start(process.Spec{RunID: rl.id, Node: e.cfg.NodeID, Path: e.cfg.FFmpegPath, Args: args, Env: env, Stdout: outW},
		process.Callbacks{OnStderrLine: rl.onStderr})
	outW.Close()
	if err != nil {
		outR.Close()
		return nil, fmt.Errorf("start source relay: %w", err)
	}
	rl.handle = h
	go rl.pump(outR)
	go rl.wait()
	return rl, nil
}

// pump reads the relay's MPEG-TS and queues each chunk for every encoder.
func (rl *relay) pump(src *os.File) {
	defer src.Close()
	for {
		buf := make([]byte, tsChunk)
		n, err := io.ReadAtLeast(src, buf, 188)
		if n > 0 {
			chunk := buf[:n]
			rl.mu.Lock()
			var slow []*relaySub
			for _, s := range rl.subs {
				select {
				case s.ch <- chunk:
				default:
					slow = append(slow, s)
				}
			}
			rl.mu.Unlock()
			for _, s := range slow {
				s.run.onStderr("[source] ", "[error] the encoder fell too far behind the shared source; restarting it")
				rl.remove(s.id)
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *relaySub) write(rl *relay) {
	defer close(s.done)
	for chunk := range s.ch {
		if _, err := s.w.Write(chunk); err != nil {
			break // encoder gone
		}
	}
	s.w.Close()
	rl.remove(s.id)
}

func (s *relaySub) close() { s.once.Do(func() { close(s.ch) }) }

// remove detaches one encoder; the last one out starts the linger timer.
func (rl *relay) remove(subID string) {
	rl.mu.Lock()
	s, ok := rl.subs[subID]
	if ok {
		delete(rl.subs, subID)
	}
	if ok && len(rl.subs) == 0 && !rl.closed && rl.linger == nil {
		rl.linger = time.AfterFunc(RelayLinger, rl.stopIfIdle)
	}
	rl.mu.Unlock()
	if ok {
		s.close()
	}
}

func (rl *relay) stopIfIdle() {
	rl.mu.Lock()
	idle := len(rl.subs) == 0 && !rl.closed
	if idle {
		rl.closed = true // no new encoders from here on
	}
	rl.mu.Unlock()
	if idle {
		rl.forget()
		_ = rl.handle.Stop(context.Background(), 2*time.Second)
	}
}

// wait ends every encoder's input when the source ends.
func (rl *relay) wait() {
	<-rl.handle.Done()
	exit := rl.handle.Exit()
	rl.mu.Lock()
	rl.closed = true
	if rl.linger != nil {
		rl.linger.Stop()
		rl.linger = nil
	}
	subs := make([]*relaySub, 0, len(rl.subs))
	for _, s := range rl.subs {
		subs = append(subs, s)
	}
	rl.subs = map[string]*relaySub{}
	msg := rl.lastErrOr(fmt.Sprintf("the source ended (ffmpeg exit code %d)", exit.Code))
	rl.mu.Unlock()
	rl.forget()
	for _, s := range subs {
		s.run.setSourceError(msg)
		s.close()
	}
}

func (rl *relay) forget() {
	rl.e.mu.Lock()
	if rl.e.relays[rl.key] == rl {
		delete(rl.e.relays, rl.key)
	}
	rl.e.mu.Unlock()
}

func (rl *relay) onStderr(raw string) {
	if strings.TrimSpace(raw) == "" {
		return
	}
	rl.mu.Lock()
	for _, lvl := range []string{"[fatal] ", "[error] "} {
		if i := strings.Index(raw, lvl); i >= 0 {
			rl.lastErr = strings.TrimSpace(raw[i+len(lvl):])
		}
	}
	runs := map[*run]bool{}
	for _, s := range rl.subs {
		runs[s.run] = true
	}
	rl.mu.Unlock()
	for r := range runs {
		r.onStderr("[source] ", raw)
	}
}

func (rl *relay) lastErrOr(def string) string {
	if rl.lastErr != "" {
		return rl.lastErr
	}
	return def
}

// releaseRun detaches every encoder of runID from its relay.
func (e *Engine) releaseRun(runID string) {
	e.mu.Lock()
	relays := make([]*relay, 0, len(e.relays))
	for _, rl := range e.relays {
		relays = append(relays, rl)
	}
	e.mu.Unlock()
	for _, rl := range relays {
		rl.mu.Lock()
		var ids []string
		for id := range rl.subs {
			if strings.HasPrefix(id, runID+"/") {
				ids = append(ids, id)
			}
		}
		rl.mu.Unlock()
		for _, id := range ids {
			rl.remove(id)
		}
	}
}

// RelayCount is the number of open source connections held by relays.
func (e *Engine) RelayCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.relays)
}

func (e *Engine) stopRelays() {
	e.mu.Lock()
	relays := make([]*relay, 0, len(e.relays))
	for _, rl := range e.relays {
		relays = append(relays, rl)
	}
	e.mu.Unlock()
	for _, rl := range relays {
		rl.mu.Lock()
		rl.closed = true
		rl.mu.Unlock()
		_ = rl.handle.Stop(context.Background(), time.Second)
	}
}
