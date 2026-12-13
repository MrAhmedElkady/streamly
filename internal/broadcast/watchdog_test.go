package broadcast

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"streamly/internal/ffmpeg"
)

// fakeFFmpeg stands in for FFmpeg. As an encoder it keeps reporting new
// frames on the progress pipe; its output time stays frozen when
// FAKE_FROZEN=1 (the source stopped sending audio, as seen in production:
// video frames kept coming for hours while out_time stood still). As a
// pusher (an flv output) it fails the way FFmpeg does when the stream it
// reads has no audio parameters.
func fakeFFmpeg(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ffmpeg")
	script := `#!/bin/sh
case " $* " in
*" flv "*)
  echo "[flv @ 0x5555] [error] sample rate not set" >&2
  echo "[error] Could not write header (incorrect codec parameters ?): Invalid argument" >&2
  exit 1
  ;;
esac
trap 'exit 255' INT TERM
i=0
while true; do
  i=$((i+1))
  out=$((i*100000))
  if [ "$FAKE_FROZEN" = "1" ] && [ $i -gt 3 ]; then out=300000; fi
  printf 'frame=%d\nout_time_us=%d\nprogress=continue\n' $i $out >&3
  sleep 0.1
done
`
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	return path
}

func fakeSpec(runID string, frozen bool) RunSpec {
	env := append(os.Environ(), "FAKE_FROZEN=0")
	if frozen {
		env = append(os.Environ(), "FAKE_FROZEN=1")
	}
	return RunSpec{
		RunID: runID, BroadcastID: "b-" + runID,
		Groups: []GroupSpec{{Key: "test", Pipeline: ffmpeg.PipelineSpec{
			Input:   ffmpeg.InputSpec{Type: ffmpeg.InputFile, URL: "/dev/null", HasAudio: true, HasVideo: true},
			Profile: testProfile(),
			Outputs: []ffmpeg.OutputSpec{{ID: "null", URL: "pipe:1", Format: ffmpeg.FormatMPEGTS}},
		}}},
		Env: env,
	}
}

func waitExit(t *testing.T, rec *recorder, within time.Duration) ExitReport {
	t.Helper()
	select {
	case rep := <-rec.exits:
		return rep
	case <-time.After(within):
		t.Fatal("the run did not end")
		return ExitReport{}
	}
}

// A run whose output time stops moving (frames still flowing) fails with a
// clear reason, so recovery restarts it instead of leaving it "live".
func TestWatchdogFailsARunWhoseOutputStalls(t *testing.T) {
	rec := newRecorder()
	e, err := NewEngine(Config{FFmpegPath: fakeFFmpeg(t), StallTimeout: time.Second, StopGrace: time.Second}, rec)
	require.NoError(t, err)

	_, err = e.Start(fakeSpec("run-stall", true))
	require.NoError(t, err)

	rep := waitExit(t, rec, 10*time.Second)
	assert.False(t, rep.Requested, "the watchdog's stop is a failure, so recovery restarts it")
	assert.True(t, rep.WentLive)
	assert.Contains(t, rep.LastError, "No new audio or video")
}

// A healthy run is left alone by the watchdog and still stops on request.
func TestWatchdogLeavesAHealthyRunAlone(t *testing.T) {
	rec := newRecorder()
	e, err := NewEngine(Config{FFmpegPath: fakeFFmpeg(t), StallTimeout: time.Second, StopGrace: time.Second}, rec)
	require.NoError(t, err)

	_, err = e.Start(fakeSpec("run-healthy", false))
	require.NoError(t, err)

	select {
	case rep := <-rec.exits:
		t.Fatalf("a healthy run ended: %+v", rep)
	case <-time.After(3 * time.Second):
	}
	require.NoError(t, e.Stop("run-healthy"))
	rep := waitExit(t, rec, 10*time.Second)
	assert.True(t, rep.Requested)
	assert.Empty(t, rep.LastError)
}

// A destination that keeps failing because the encoded stream has no audio
// parameters restarts the whole run instead of retrying forever.
func TestUnreadableStreamRestartsTheRunInsteadOfLoopingADestination(t *testing.T) {
	rec := newRecorder()
	e, err := NewEngine(Config{FFmpegPath: fakeFFmpeg(t), StallTimeout: time.Minute, StopGrace: time.Second,
		PusherBackoffMax: 50 * time.Millisecond, PusherInputFailures: 3}, rec)
	require.NoError(t, err)

	s := fakeSpec("run-unreadable", false)
	s.Groups[0].Pushers = []PusherSpec{{DestinationID: "tg", Label: "Telegram", URL: "rtmp://127.0.0.1:1/live/key", Format: ffmpeg.FormatFLV}}
	_, err = e.Start(s)
	require.NoError(t, err)

	rep := waitExit(t, rec, 15*time.Second)
	assert.False(t, rep.Requested)
	assert.Contains(t, rep.LastError, "Telegram couldn't reconnect 3 times")
	assert.Contains(t, rep.LastError, "Could not write header")
}

func TestUnreadableInputTellsStreamErrorsFromDestinationErrors(t *testing.T) {
	assert.True(t, unreadableInput("[flv] sample rate not set"))
	assert.True(t, unreadableInput("Could not write header (incorrect codec parameters ?): Invalid argument"))
	assert.True(t, unreadableInput("[flv] dimensions not set"))
	assert.False(t, unreadableInput("Connection refused"))
	assert.False(t, unreadableInput("[tls] IO error: Broken pipe"))
}
