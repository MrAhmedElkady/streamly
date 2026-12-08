package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
