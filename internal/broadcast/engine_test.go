package broadcast

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"streamly/internal/ffmpeg"
)

type recorder struct {
	mu       sync.Mutex
	live     []string
	progress []ffmpeg.Progress
	logs     []ffmpeg.LogLine
	outputs  []OutputUpdate
	exits    chan ExitReport
}

func newRecorder() *recorder { return &recorder{exits: make(chan ExitReport, 4)} }

func (r *recorder) RunLive(runID, _ string) {
	r.mu.Lock()
	r.live = append(r.live, runID)
	r.mu.Unlock()
}
func (r *recorder) RunProgress(_, _ string, p ffmpeg.Progress) {
	r.mu.Lock()
	r.progress = append(r.progress, p)
	r.mu.Unlock()
}
func (r *recorder) RunLogs(_, _ string, l []ffmpeg.LogLine) {
	r.mu.Lock()
	r.logs = append(r.logs, l...)
	r.mu.Unlock()
}
func (r *recorder) RunExited(rep ExitReport) { r.exits <- rep }

func makeClip(t *testing.T, seconds string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", seconds, "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac",
		"-shortest", path).CombinedOutput()
	require.NoError(t, err, string(out))
	return path
}

func testProfile() ffmpeg.EncodingProfile {
	p := ffmpeg.DefaultProfile()
	p.Video.Preset, p.Video.Width, p.Video.Height, p.Video.BitrateKbps = "ultrafast", 320, 180, 500
	p.Video.MaxrateKbps, p.Video.BufsizeKbps = 500, 1000
	return p
}

func spec(runID, file string, loop bool) RunSpec {
	return RunSpec{
		RunID: runID, BroadcastID: "b-" + runID,
		Groups: []GroupSpec{{Key: "test", Pipeline: ffmpeg.PipelineSpec{
			Input:   ffmpeg.InputSpec{Type: ffmpeg.InputFile, URL: file, Loop: loop, HasAudio: true, HasVideo: true},
			Profile: testProfile(),
			Outputs: []ffmpeg.OutputSpec{{ID: "null", URL: "pipe:1", Format: ffmpeg.FormatMPEGTS}},
		}}},
		Env:     os.Environ(),
		Secrets: []string{"super-secret-key"},
	}
}

func TestEngineRunGoesLiveAndStopsOnRequest(t *testing.T) {
	clip := makeClip(t, "2")
	rec := newRecorder()
	e, err := NewEngine(Config{LogDir: t.TempDir(), StopGrace: 5 * time.Second}, rec)
	require.NoError(t, err)

	id, err := e.Start(spec("run-a", clip, true))
	require.NoError(t, err)
	assert.Positive(t, id.PID)

	_, err = e.Start(spec("run-b", clip, true))
	assert.NoError(t, err, "a different broadcast may run concurrently")
	dup := spec("run-c", clip, true)
	dup.BroadcastID = "b-run-a"
	_, err = e.Start(dup)
	assert.ErrorIs(t, err, ErrBroadcastActive)

	require.Eventually(t, func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return len(rec.live) == 2
	}, 15*time.Second, 100*time.Millisecond)
	require.Eventually(t, func() bool {
		snap, ok := e.Snapshot("run-a")
		return ok && snap.Progress.Frame > 25 && snap.LiveAt != nil
	}, 15*time.Second, 200*time.Millisecond, "frames must keep flowing")
	snap, _ := e.Snapshot("run-a")
	assert.InDelta(t, 1.0, snap.Progress.Speed, 0.5, "file inputs are read in real time (-re)")

	require.NoError(t, e.Stop("run-a"))
	require.NoError(t, e.Stop("run-b"))
	for range 2 {
		select {
		case rep := <-rec.exits:
			assert.True(t, rep.Requested)
			assert.True(t, rep.WentLive)
			assert.False(t, rep.SourceEOF)
		case <-time.After(15 * time.Second):
			t.Fatal("run did not exit after stop")
		}
	}
	assert.Empty(t, e.Active())

	log, err := os.ReadFile(e.LogPath("run-a"))
	require.NoError(t, err)
	assert.Contains(t, string(log), "# exited")
}

func TestEngineReportsSourceEOF(t *testing.T) {
	clip := makeClip(t, "1")
	rec := newRecorder()
	e, err := NewEngine(Config{}, rec)
	require.NoError(t, err)
	_, err = e.Start(spec("run-eof", clip, false))
	require.NoError(t, err)
	select {
	case rep := <-rec.exits:
		assert.True(t, rep.SourceEOF)
		assert.False(t, rep.Requested)
		assert.Equal(t, 0, rep.ExitCode)
	case <-time.After(20 * time.Second):
		t.Fatal("finite file did not end")
	}
}

func TestEngineReportsFailureWithRedactedError(t *testing.T) {
	makeClip(t, "1")
	rec := newRecorder()
	e, err := NewEngine(Config{}, rec)
	require.NoError(t, err)
	s := spec("run-fail", "/nonexistent/super-secret-key.mp4", false)
	s.Groups[0].Pipeline.Input.URL = "/nonexistent/super-secret-key.mp4"
	_, err = e.Start(s)
	require.NoError(t, err)
	select {
	case rep := <-rec.exits:
		assert.False(t, rep.Requested)
		assert.False(t, rep.WentLive)
		assert.NotEqual(t, 0, rep.ExitCode)
		assert.NotEmpty(t, rep.LastError)
		assert.NotContains(t, rep.LastError, "super-secret-key")
	case <-time.After(10 * time.Second):
		t.Fatal("failing run did not exit")
	}
}

func TestStateMachine(t *testing.T) {
	assert.True(t, CanTransition(Draft, Starting))
	assert.True(t, CanTransition(Live, Reconnecting))
	assert.True(t, CanTransition(Failed, Starting))
	assert.False(t, CanTransition(Draft, Live))
	assert.False(t, CanTransition(Stopping, Live))
	assert.False(t, Live.CanStart())
	assert.True(t, Stopped.CanStart())
	assert.True(t, Starting.IsActive())
	assert.False(t, Failed.IsActive())
}

func TestBackoff(t *testing.T) {
	for attempt, want := range map[int]time.Duration{1: 2 * time.Second, 2: 4 * time.Second, 3: 8 * time.Second, 10: 60 * time.Second} {
		got := Backoff(attempt, 2*time.Second, 60*time.Second)
		assert.InDelta(t, float64(want), float64(got), float64(want)*0.2+1, "attempt %d", attempt)
	}
}

func (r *recorder) RunOutput(_, _ string, u OutputUpdate) {
	r.mu.Lock()
	r.outputs = append(r.outputs, u)
	r.mu.Unlock()
}

func (r *recorder) lastOutput(dest string) (OutputUpdate, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.outputs) - 1; i >= 0; i-- {
		if r.outputs[i].DestinationID == dest {
			return r.outputs[i], true
		}
	}
	return OutputUpdate{}, false
}
