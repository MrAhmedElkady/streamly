package hls

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The shape of the beIN XTRA (Amagi) master playlist that starved a 720p
// broadcast: several variants, audio muxed into each.
const master = `#EXTM3U
#EXT-X-VERSION:3
#EXT-X-STREAM-INF:BANDWIDTH=6000000,RESOLUTION=1920x1080,CODECS="avc1.640028,mp4a.40.2"
playlistR1080p.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=3500000,RESOLUTION=1280x720,CODECS="avc1.64001f,mp4a.40.2"
playlistR720p.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=1800000,RESOLUTION=1024x576,CODECS="avc1.64001f,mp4a.40.2"
playlistR576p.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=900000,RESOLUTION=640x360
https://other.example.com/360p.m3u8?token=abc
`

func TestPickVariantMatchesOutput(t *testing.T) {
	base, _ := url.Parse("https://bein-xtra-bein.amagi.tv/playlist.m3u8")
	cases := map[int]string{
		720:  "https://bein-xtra-bein.amagi.tv/playlistR720p.m3u8",
		1080: "https://bein-xtra-bein.amagi.tv/playlistR1080p.m3u8",
		600:  "https://bein-xtra-bein.amagi.tv/playlistR576p.m3u8",
		360:  "https://other.example.com/360p.m3u8?token=abc",
		240:  "https://other.example.com/360p.m3u8?token=abc", // none fit: the shortest
		0:    "https://bein-xtra-bein.amagi.tv/playlistR1080p.m3u8",
	}
	for h, want := range cases {
		got, ok := PickVariant(master, base, h)
		assert.True(t, ok, h)
		assert.Equal(t, want, got, "max height %d", h)
	}
}

func TestPickVariantKeepsMasterWithSeparateAudio(t *testing.T) {
	_, ok := PickVariant(`#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="English",URI="audio/en.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=3000000,RESOLUTION=1280x720,AUDIO="aud"
video/720.m3u8
`, nil, 720)
	assert.False(t, ok, "a video-only variant would drop the audio")
}

func TestPickVariantIgnoresMediaPlaylists(t *testing.T) {
	_, ok := PickVariant("#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6.0,\nseg1.ts\n", nil, 720)
	assert.False(t, ok)
}

func TestPickVariantWithoutResolutionTakesHighestBandwidth(t *testing.T) {
	got, ok := PickVariant("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=500000\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=2500000\nhigh.m3u8\n",
		&url.URL{Scheme: "https", Host: "x.example.com", Path: "/live/master.m3u8"}, 720)
	assert.True(t, ok)
	assert.Equal(t, "https://x.example.com/live/high.m3u8", got)
}

func TestPickVariantRejectsNonHTTP(t *testing.T) {
	_, ok := PickVariant("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=640x360\nfile:///etc/passwd\n", nil, 720)
	assert.False(t, ok)
}

func TestAttributesQuotedCommas(t *testing.T) {
	a := attributes(`BANDWIDTH=1,CODECS="avc1.64001f,mp4a.40.2",RESOLUTION=1280x720`)
	assert.Equal(t, "avc1.64001f,mp4a.40.2", a["CODECS"])
	assert.Equal(t, "1280x720", a["RESOLUTION"])
}
