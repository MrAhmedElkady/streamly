package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if testing.Short() {
		t.Skip("skipping FFmpeg integration test in -short mode")
	}
}

func TestDetectAndProbeRealFFmpeg(t *testing.T) {
	requireFFmpeg(t)
	ctx := context.Background()

	caps, err := Detect(ctx, ExecRunner{}, "ffmpeg", "ffprobe")
	require.NoError(t, err)
	assert.NotEmpty(t, caps.Version)
	assert.True(t, caps.HasEncoder("libx264"))
	assert.True(t, caps.Muxers["flv"])
	assert.True(t, caps.Filters["drawtext"])

	dir := t.TempDir()
	file := filepath.Join(dir, "clip.mp4")
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "2", "-c:v", "libx264", "-preset", "ultrafast",
		"-c:a", "aac", "-shortest", file).CombinedOutput()
	require.NoError(t, err, string(out))

	info, err := Probe(ctx, ExecRunner{}, "ffprobe", file, ProbeOptions{ProtocolWhitelist: "file", Timeout: 10 * time.Second})
	require.NoError(t, err)
	assert.Equal(t, 640, info.Video.Width)
	assert.InDelta(t, 25, info.Video.FPS, 0.01)
	assert.Equal(t, "aac", info.Audio.Codec)
	assert.False(t, info.Live)

	_, err = Probe(ctx, ExecRunner{}, "ffprobe", filepath.Join(dir, "missing.mp4"), ProbeOptions{ProtocolWhitelist: "file"})
	var pe *ProbeError
	assert.ErrorAs(t, err, &pe)
	_ = os.Remove(file)
}
