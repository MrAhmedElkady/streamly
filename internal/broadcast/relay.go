package broadcast

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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

// RelayBufferBytes bounds what is queued for one encoder. IPTV servers send
// several seconds at once when a connection opens, while the encoder is
// still starting, so this is generous (minutes at broadcast bitrates). An
// encoder further behind never gets cut off: the oldest data is dropped and
// it skips ahead to near live (the MPEG-TS demuxer resyncs on the next
// packet; the picture recovers at the next keyframe).
var RelayBufferBytes int64 = 64 << 20

// tsPacket is the MPEG-TS packet size: chunks always hold whole packets.
const tsPacket = 188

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
	pumped  bool // data has flowed: a new encoder joins mid-stream
}

type relaySub struct {
	id  string // runID/group index
	run *run
	w   *os.File

	mu       sync.Mutex
	cond     *sync.Cond
	queue    [][]byte
	queued   int64
	closed   bool
	dropped  int64     // bytes skipped since the last warning
	warnedAt time.Time // last "behind" warning
	done     chan struct{}
	// waitKey: joined a relay mid-stream, so start at the program tables
	// and the next video keyframe (else the decoder logs "non-existing
	// PPS" / "no frame!" until one comes, and may give up on audio).
	waitKey   bool
	waitSince time.Time
}

func newRelaySub(id string, r *run, w *os.File) *relaySub {
	s := &relaySub{id: id, run: r, w: w, done: make(chan struct{})}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// offer queues a chunk without ever blocking the source. Past the budget
// the oldest chunks go (the encoder skips ahead); it reports whether a
// warning about that is due.
func (s *relaySub) offer(chunk []byte, key int, header []byte, hasVideo bool) (warn bool, skipped int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false, 0
	}
	if s.waitKey {
		switch {
		case key >= 0 && header != nil:
			chunk = append(append(make([]byte, 0, len(header)+len(chunk)-key), header...), chunk[key:]...)
			s.waitKey = false
		case header != nil && !hasVideo, time.Since(s.waitSince) > keyWait:
			s.waitKey = false
		default:
			return false, 0 // still waiting for a keyframe
		}
	}
	s.queue = append(s.queue, chunk)
	s.queued += int64(len(chunk))
	for s.queued > RelayBufferBytes && len(s.queue) > 1 {
		s.queued -= int64(len(s.queue[0]))
		s.dropped += int64(len(s.queue[0]))
		s.queue[0] = nil
		s.queue = s.queue[1:]
	}
	s.cond.Signal()
	if s.dropped > 0 && time.Since(s.warnedAt) > 30*time.Second {
		skipped, s.dropped, s.warnedAt = s.dropped, 0, time.Now()
		return true, skipped
	}
	return false, 0
}

// next waits for the next chunk; ok is false once closed and drained.
func (s *relaySub) next() ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.queue) == 0 && !s.closed {
		s.cond.Wait()
	}
	if len(s.queue) == 0 {
		return nil, false
	}
	c := s.queue[0]
	s.queue[0] = nil
	s.queue = s.queue[1:]
	s.queued -= int64(len(c))
	return c, true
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
	sub := newRelaySub(subID, r, pw)
	rl.mu.Lock()
	sub.waitKey, sub.waitSince = rl.pumped, time.Now()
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

// pump reads the relay's MPEG-TS and queues it for every encoder, in chunks
// of whole TS packets (so dropping old chunks never splits a packet).
func (rl *relay) pump(src *os.File) {
	defer src.Close()
	var carry []byte
	ts := newTSTracker()
	for {
		buf := make([]byte, tsChunk)
		n := copy(buf, carry)
		m, err := io.ReadAtLeast(src, buf[n:], tsPacket)
		n += m
		whole := n - n%tsPacket
		carry = append(carry[:0], buf[whole:n]...)
		if whole > 0 {
			chunk := buf[:whole]
			key := ts.scan(chunk)
			header, hasVideo := ts.header(), ts.hasVideo()
			rl.mu.Lock()
			rl.pumped = true
			subs := make([]*relaySub, 0, len(rl.subs))
			for _, s := range rl.subs {
				subs = append(subs, s)
			}
			rl.mu.Unlock()
			for _, s := range subs {
				if warn, skipped := s.offer(chunk, key, header, hasVideo); warn && s.run != nil {
					s.run.onStderr("[source] ", fmt.Sprintf("[warning] the encoder is behind the source (is the server overloaded?); skipped %.1f MB to stay live", float64(skipped)/(1<<20)))
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *relaySub) write(rl *relay) {
	defer close(s.done)
	for {
		chunk, ok := s.next()
		if !ok {
			break
		}
		if _, err := s.w.Write(chunk); err != nil {
			break // encoder gone
		}
	}
	s.w.Close()
	rl.remove(s.id)
}

func (s *relaySub) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cond.Broadcast()
}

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
		if s.run != nil {
			s.run.setSourceError(msg)
		}
		s.close()
	}
}

// dropRelaysOf stops the source connections a run reads, at once (no
// linger): the run failed because of its source, so the next attempt must
// open a fresh connection. Other runs on the same source end with it and
// recover too.
func (e *Engine) dropRelaysOf(runID string) {
	prefix := runID + "/"
	var drop []*relay
	e.mu.Lock()
	for _, rl := range e.relays {
		rl.mu.Lock()
		for id := range rl.subs {
			if strings.HasPrefix(id, prefix) {
				drop = append(drop, rl)
				break
			}
		}
		rl.mu.Unlock()
	}
	e.mu.Unlock()
	for _, rl := range drop {
		rl.mu.Lock()
		rl.closed = true
		if rl.linger != nil {
			rl.linger.Stop()
			rl.linger = nil
		}
		rl.mu.Unlock()
		rl.forget()
		go func(h *process.Handle) { _ = h.Stop(context.Background(), 2*time.Second) }(rl.handle)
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
		if s.run != nil {
			runs[s.run] = true
		}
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

// ErrNoRelay: the run doesn't read its source through a relay (a file, or
// sharing is off), so there is no connection to preview from.
var ErrNoRelay = errors.New("this broadcast doesn't share its source connection")

// PreviewInput taps the source connection a running run already holds: it
// returns the read end of a pipe carrying the relay's MPEG-TS (as the
// encoders get it) and a function that detaches it. Nothing new connects
// to the source. The tap belongs to the run (id runID/preview), so it is
// detached with the run's encoders.
func (e *Engine) PreviewInput(runID string) (*os.File, func(), error) {
	prefix := runID + "/"
	var rl *relay
	e.mu.Lock()
	for _, r := range e.relays {
		r.mu.Lock()
		for id := range r.subs {
			if strings.HasPrefix(id, prefix) {
				rl = r
				break
			}
		}
		r.mu.Unlock()
		if rl != nil {
			break
		}
	}
	e.mu.Unlock()
	if rl == nil {
		return nil, nil, ErrNoRelay
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	id := prefix + "preview"
	sub := newRelaySub(id, nil, pw)
	rl.mu.Lock()
	sub.waitKey, sub.waitSince = rl.pumped, time.Now()
	if rl.closed || rl.subs[id] != nil {
		rl.mu.Unlock()
		pr.Close()
		pw.Close()
		return nil, nil, errors.New("the source connection is closing or already previewed")
	}
	rl.subs[id] = sub
	rl.mu.Unlock()
	go sub.write(rl)
	return pr, func() { rl.remove(id) }, nil
}
