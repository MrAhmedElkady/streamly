package services

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"streamly/internal/ffmpeg"
)

// RTMPS through FFmpeg's http_proxy stalls after a few frames, so every
// RTMP(S)/SRT endpoint of a run must be in no_proxy; HTTP(S) sources must not.
func TestNoProxyForRTMPEndpoints(t *testing.T) {
	got := noProxyFor([]string{
		"https://cdn.example.com/live.m3u8",        // HLS source: keeps the proxy
		"rtmps://dc4-1.rtmp.t.me/s/123:secret",     // Telegram
		"rtmp://a.rtmp.youtube.com/live2/key",      // YouTube
		"rtmps://DC4-1.RTMP.T.ME/s/other",          // same host, other case
		"srt://ingest.example.com:9000?streamid=x", // SRT
		"not a url",
	})
	assert.Equal(t, "dc4-1.rtmp.t.me,a.rtmp.youtube.com,ingest.example.com", got)
	assert.Empty(t, noProxyFor([]string{"https://cdn.example.com/a.m3u8"}))
}

func TestIsHLSInput(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://vpn.example.net:80/abc/def/1836254":  false,
		"http://x.com/live/u/p/1.ts":                 false,
		"https://cdn.example.com/playlist.m3u8":      true,
		"https://cdn.example.com/index.M3U8?token=1": true,
		"http://x.com/get.php?u=1&output=m3u8":       true,
	} {
		if got := isHLSInput(raw, nil); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
	if isHLSInput("https://cdn.example.com/playlist.m3u8", &ffmpeg.MediaInfo{FormatName: "mpegts"}) {
		t.Error("the probe wins over the extension")
	}
	if !isHLSInput("http://x.com/u/p/1", &ffmpeg.MediaInfo{FormatName: "hls"}) {
		t.Error("probe says hls")
	}
}
