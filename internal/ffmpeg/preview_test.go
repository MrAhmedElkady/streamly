package ffmpeg

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildPreviewArgs(t *testing.T) {
	args, err := BuildPreviewArgs(InputSpec{Type: InputHLS, URL: "https://cdn.example.com/live.m3u8", UserAgent: "VLC/3.0", Reconnect: true}, "/var/lib/streamly/storage/previews/abc", true)
	require.NoError(t, err)
	joined := strings.Join(args, " ")
	assert.Contains(t, joined, "-user_agent VLC/3.0")
	assert.Contains(t, joined, "-f hls -hls_time 1")
	assert.Equal(t, "/var/lib/streamly/storage/previews/abc/index.m3u8", args[len(args)-1])
	assert.Less(t, indexOf(args, "-user_agent"), indexOf(args, "-i"))
	assert.Equal(t, "1", args[indexOf(args, "-readrate")+1], "live input is read at real-time speed")
	assert.Less(t, indexOf(args, "-readrate"), indexOf(args, "-i"))

	file, err := BuildPreviewArgs(InputSpec{Type: InputFile, URL: "/media/a.mp4"}, "/tmp/p", true)
	require.NoError(t, err)
	assert.Contains(t, strings.Join(file, " "), "-stream_loop -1", "files loop in the preview")
	assert.Equal(t, -1, indexOf(file, "-readrate"), "files are already paced with -re")

	_, err = BuildPreviewArgs(InputSpec{Type: InputHLS, URL: "https://x/y.m3u8"}, "relative/dir", true)
	assert.ErrorIs(t, err, ErrInvalidSpec)
	_, err = BuildPreviewArgs(InputSpec{Type: InputFile, URL: "concat:/etc/passwd"}, "/tmp/p", true)
	assert.ErrorIs(t, err, ErrInvalidSpec)
}

func TestAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"6.1.5-0deepin12": false, "7.1.1-1+b1": true, "n7.0": true, "N-113000-gabc": true, "": true, "8.0": true} {
		if got := (&Capabilities{Version: v}).AtLeast(7); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}
