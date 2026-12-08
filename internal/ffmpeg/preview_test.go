package ffmpeg

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildPreviewArgs(t *testing.T) {
	args, err := BuildPreviewArgs(InputSpec{Type: InputHLS, URL: "https://cdn.example.com/live.m3u8", UserAgent: "VLC/3.0", Reconnect: true}, "/var/lib/streamly/storage/previews/abc")
	require.NoError(t, err)
	joined := strings.Join(args, " ")
	assert.Contains(t, joined, "-user_agent VLC/3.0")
	assert.Contains(t, joined, "-f hls -hls_time 1")
	assert.Equal(t, "/var/lib/streamly/storage/previews/abc/index.m3u8", args[len(args)-1])
	assert.Less(t, indexOf(args, "-user_agent"), indexOf(args, "-i"))
	assert.Equal(t, "1", args[indexOf(args, "-readrate")+1], "live input is read at real-time speed")
	assert.Less(t, indexOf(args, "-readrate"), indexOf(args, "-i"))

	file, err := BuildPreviewArgs(InputSpec{Type: InputFile, URL: "/media/a.mp4"}, "/tmp/p")
	require.NoError(t, err)
	assert.Contains(t, strings.Join(file, " "), "-stream_loop -1", "files loop in the preview")
	assert.Equal(t, -1, indexOf(file, "-readrate"), "files are already paced with -re")

	_, err = BuildPreviewArgs(InputSpec{Type: InputHLS, URL: "https://x/y.m3u8"}, "relative/dir")
	assert.ErrorIs(t, err, ErrInvalidSpec)
	_, err = BuildPreviewArgs(InputSpec{Type: InputFile, URL: "concat:/etc/passwd"}, "/tmp/p")
	assert.ErrorIs(t, err, ErrInvalidSpec)
}
