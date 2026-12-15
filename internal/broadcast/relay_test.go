package broadcast

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"streamly/internal/ffmpeg"
)

// liveSource serves an endless real-time MPEG-TS stream over HTTP, like an
// IPTV channel, and counts how many connections it was opened with.
func liveSource(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	var total, open atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		total.Add(1)
		open.Add(1)
		defer open.Add(-1)
		cmd := exec.CommandContext(r.Context(), "ffmpeg", "-hide_banner", "-loglevel", "error", "-re",
			"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440",
			"-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-c:a", "aac", "-f", "mpegts", "pipe:1")
		out, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = io.Copy(flushWriter{w}, out)
		_ = cmd.Wait()
	}))
	t.Cleanup(srv.Close)
	return srv, &total, &open
}

type flushWriter struct{ w http.ResponseWriter }

func (f flushWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	f.w.(http.Flusher).Flush()
	return n, err
}

func liveSpec(runID, url string) RunSpec {
	return RunSpec{
		RunID: runID, BroadcastID: "b-" + runID, ShareInput: true,
		Groups: []GroupSpec{{Key: "test", Pipeline: ffmpeg.PipelineSpec{
			Input:   ffmpeg.InputSpec{Type: ffmpeg.InputHLS, URL: url, HasAudio: true, HasVideo: true},
			Profile: testProfile(),
			Outputs: []ffmpeg.OutputSpec{{ID: "null", URL: "pipe:1", Format: ffmpeg.FormatMPEGTS}},
		}}},
		Env: os.Environ(),
	}
}

func (r *recorder) isLive(runID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.live, runID)
}

// TestRelaySharesOneSourceConnection: two broadcasts of the same source on
// one server open it once; stopping one leaves the other on air; the relay
// closes after the last one leaves.
func TestRelaySharesOneSourceConnection(t *testing.T) {
	src, total, open := liveSource(t)
	old := RelayLinger
	RelayLinger = 500 * time.Millisecond
	t.Cleanup(func() { RelayLinger = old })

	rec := newRecorder()
	e, err := NewEngine(Config{StopGrace: 3 * time.Second}, rec)
	require.NoError(t, err)

	_, err = e.Start(liveSpec("run-a", src.URL+"/live/user/pass/1.ts"))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return rec.isLive("run-a") }, 20*time.Second, 100*time.Millisecond, "A goes live")

	_, err = e.Start(liveSpec("run-b", src.URL+"/live/user/pass/1.ts"))
	require.NoError(t, err)
	if !assert.Eventually(t, func() bool { return rec.isLive("run-b") }, 20*time.Second, 100*time.Millisecond, "B goes live") {
		rec.mu.Lock()
		for _, l := range rec.logs {
			t.Log(l.Level, l.Message)
		}
		rec.mu.Unlock()
		t.FailNow()
	}
	assert.EqualValues(t, 1, total.Load(), "one connection to the source for both runs")
	assert.Equal(t, 1, e.RelayCount())
	assert.True(t, e.IsTracked(RelayIDPrefix+relayKey(liveSpec("x", src.URL+"/live/user/pass/1.ts").Groups[0].Pipeline.Input)),
		"the relay process is not an orphan")

	require.NoError(t, e.Stop("run-a"))
	rep := <-rec.exits
	assert.Equal(t, "run-a", rep.RunID)
	time.Sleep(2 * time.Second)
	assert.True(t, e.IsTracked("run-b"), "B keeps going after A stops")
	assert.EqualValues(t, 1, open.Load(), "the connection stays open for B")

	require.NoError(t, e.Stop("run-b"))
	<-rec.exits
	require.Eventually(t, func() bool { return e.RelayCount() == 0 && open.Load() == 0 }, 10*time.Second, 100*time.Millisecond,
		"the relay closes after the last run")
	assert.EqualValues(t, 1, total.Load())
}

// TestRelaySourceFailureEndsRuns: when the source drops, every run on it
// exits (and recovers on its own) with the source's error, not "end of input".
func TestRelaySourceFailureEndsRuns(t *testing.T) {
	src, _, _ := liveSource(t)
	rec := newRecorder()
	e, err := NewEngine(Config{StopGrace: 3 * time.Second}, rec)
	require.NoError(t, err)

	_, err = e.Start(liveSpec("run-a", src.URL+"/s.ts"))
	require.NoError(t, err)
	_, err = e.Start(liveSpec("run-b", src.URL+"/s.ts"))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return rec.isLive("run-a") && rec.isLive("run-b") }, 20*time.Second, 100*time.Millisecond)

	src.CloseClientConnections()
	src.Close()
	for range 2 {
		select {
		case rep := <-rec.exits:
			assert.False(t, rep.Requested)
			assert.NotEmpty(t, rep.LastError)
		case <-time.After(40 * time.Second):
			t.Fatal("runs did not end when the source dropped")
		}
	}
	require.Eventually(t, func() bool { return e.RelayCount() == 0 }, 5*time.Second, 100*time.Millisecond)
}

// burstSource behaves like an IPTV server: on connect it sends a burst of
// buffered video at once (here a pre-recorded clip), then the live stream.
func burstSource(t *testing.T) *httptest.Server {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	burst := filepath.Join(t.TempDir(), "burst.ts")
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=50",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", "12", "-c:v", "libx264", "-preset", "ultrafast", "-b:v", "4M", "-g", "50",
		"-c:a", "aac", "-f", "mpegts", burst).CombinedOutput()
	require.NoError(t, err, string(out))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		f, err := os.Open(burst)
		if err != nil {
			return
		}
		_, _ = io.Copy(flushWriter{w}, f) // seconds of video in one go
		f.Close()
		cmd := exec.CommandContext(r.Context(), "ffmpeg", "-hide_banner", "-loglevel", "error", "-re",
			"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=50", "-f", "lavfi", "-i", "sine=frequency=440",
			"-c:v", "libx264", "-preset", "ultrafast", "-g", "50", "-c:a", "aac", "-f", "mpegts", "pipe:1")
		pipe, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return
		}
		_, _ = io.Copy(flushWriter{w}, pipe)
		_ = cmd.Wait()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestRelaySurvivesABurstAtStart: an encoder that can't keep up with the
// opening burst is never cut off; it skips ahead and stays on air.
func TestRelaySurvivesABurstAtStart(t *testing.T) {
	src := burstSource(t)
	old := RelayBufferBytes
	RelayBufferBytes = 1 << 20 // far less than the burst
	t.Cleanup(func() { RelayBufferBytes = old })

	rec := newRecorder()
	e, err := NewEngine(Config{StopGrace: 3 * time.Second}, rec)
	require.NoError(t, err)
	_, err = e.Start(liveSpec("run-burst", src.URL+"/live/u/p/1.ts"))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return rec.isLive("run-burst") }, 30*time.Second, 100*time.Millisecond, "goes live")

	time.Sleep(8 * time.Second)
	select {
	case rep := <-rec.exits:
		rec.mu.Lock()
		for _, l := range rec.logs {
			t.Log(l.Level, l.Message)
		}
		rec.mu.Unlock()
		t.Fatalf("the run ended: %+v", rep)
	default:
	}
	assert.True(t, e.IsTracked("run-burst"), "still on air")
	rec.mu.Lock()
	skipped := false
	for _, l := range rec.logs {
		if strings.Contains(l.Message, "skipped") {
			skipped = true
		}
	}
	rec.mu.Unlock()
	assert.True(t, skipped, "it skipped ahead (and said so) instead of stopping")

	require.NoError(t, e.Stop("run-burst"))
	<-rec.exits
	// The relay reads RelayBufferBytes until it closes: restore it after.
	require.Eventually(t, func() bool { return e.RelayCount() == 0 }, 15*time.Second, 100*time.Millisecond)
}

// TestPreviewTapsTheRunsSourceConnection: a Studio preview of a running
// broadcast reads the relay the run already uses (no second connection to
// the source), writes HLS, and is let go when the run stops, so the
// connection closes with the run.
func TestPreviewTapsTheRunsSourceConnection(t *testing.T) {
	src, total, open := liveSource(t)
	old := RelayLinger
	RelayLinger = 500 * time.Millisecond
	t.Cleanup(func() { RelayLinger = old })

	rec := newRecorder()
	e, err := NewEngine(Config{StopGrace: 3 * time.Second}, rec)
	require.NoError(t, err)
	_, err = e.Start(liveSpec("run-a", src.URL+"/live/user/pass/1.ts"))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return rec.isLive("run-a") }, 20*time.Second, 100*time.Millisecond)

	_, _, err = e.PreviewInput("no-such-run")
	assert.ErrorIs(t, err, ErrNoRelay)

	in, detach, err := e.PreviewInput("run-a")
	require.NoError(t, err)
	_, _, err = e.PreviewInput("run-a")
	assert.Error(t, err, "one preview per run")

	dir := t.TempDir()
	args, err := ffmpeg.BuildTapPreviewArgs(dir)
	require.NoError(t, err)
	cmd := exec.Command("ffmpeg", args...)
	cmd.Stdin = in
	require.NoError(t, cmd.Start())
	in.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	require.Eventually(t, func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "index.m3u8"))
		return err == nil && strings.Contains(string(b), ".ts")
	}, 20*time.Second, 200*time.Millisecond, "the preview writes HLS")
	assert.EqualValues(t, 1, total.Load(), "the preview opened no connection of its own")

	require.NoError(t, e.Stop("run-a"))
	<-rec.exits
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the preview keeps running after the run stopped")
	}
	detach() // harmless after the run let it go
	require.Eventually(t, func() bool { return e.RelayCount() == 0 && open.Load() == 0 }, 10*time.Second, 100*time.Millisecond,
		"the source connection closes with the run, preview or not")
}
