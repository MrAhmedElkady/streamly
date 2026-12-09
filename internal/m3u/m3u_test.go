package m3u

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sample = "\ufeff#EXTM3U x-tvg-url=\"https://epg.example.com/guide.xml\"\n" +
	`#EXTINF:-1 tvg-id="news.eg" tvg-logo="https://logo.example.com/n.png" group-title="News, World",Cairo News HD
https://cdn.example.com/news/index.m3u8

#EXTINF:-1 tvg-name="Sports One" group-title="Sports",
#EXTVLCOPT:http-user-agent=VLC/3.0.20 LibVLC/3.0.20
#EXTVLCOPT:http-referrer=https://player.example.com/
http://iptv.example.com:8080/live/user/pass/1001.ts
#EXTINF:-1,Kodi style
https://kodi.example.com/live.m3u8|User-Agent=Mozilla%2F5.0&Referer=https://site.example.com/
#EXTINF:0,Relative
channels/relative.m3u8
#EXTGRP:Music
#EXTINF:-1 tvg-logo="javascript:alert(1)",Music Box
rtmp://rtmp.example.com/live/music
#EXTINF:-1,Bad scheme
file:///etc/passwd
#EXTINF:-1,قناة عربية
https://ar.example.com/live.m3u8
`

func TestParseIPTVPlaylist(t *testing.T) {
	base, _ := url.Parse("https://lists.example.com/iptv/all.m3u")
	ch, err := Parse(strings.NewReader(sample), base)
	require.NoError(t, err)
	require.Len(t, ch, 6, "file:// is skipped")

	assert.Equal(t, Channel{Name: "Cairo News HD", URL: "https://cdn.example.com/news/index.m3u8", Group: "News, World",
		Logo: "https://logo.example.com/n.png", TvgID: "news.eg"}, ch[0])

	assert.Equal(t, "Sports One", ch[1].Name, "tvg-name when the title is empty")
	assert.Equal(t, "Sports", ch[1].Group)
	assert.Equal(t, "VLC/3.0.20 LibVLC/3.0.20", ch[1].UserAgent)
	assert.Equal(t, "https://player.example.com/", ch[1].Referer)
	assert.Equal(t, "http://iptv.example.com:8080/live/user/pass/1001.ts", ch[1].URL)

	assert.Equal(t, "https://kodi.example.com/live.m3u8", ch[2].URL, "Kodi options are not part of the URL")
	assert.Equal(t, "Mozilla/5.0", ch[2].UserAgent)
	assert.Equal(t, "https://site.example.com/", ch[2].Referer)

	assert.Equal(t, "https://lists.example.com/iptv/channels/relative.m3u8", ch[3].URL)

	assert.Equal(t, "Music Box", ch[4].Name)
	assert.Equal(t, "Music", ch[4].Group, "#EXTGRP")
	assert.Empty(t, ch[4].Logo, "only http(s) logos")
	assert.Equal(t, "rtmp://rtmp.example.com/live/music", ch[4].URL)

	assert.Equal(t, "قناة عربية", ch[5].Name)
	assert.Empty(t, ch[0].UserAgent, "headers do not leak to the next entry")
	assert.Empty(t, ch[3].UserAgent)
}

func TestParsePlainURLList(t *testing.T) {
	ch, err := Parse(strings.NewReader("https://a.example.com/one.m3u8\r\nhttps://b.example.com/live/two\r\n"), nil)
	require.NoError(t, err)
	require.Len(t, ch, 2)
	assert.Equal(t, "a.example.com/one.m3u8", ch[0].Name)
	assert.Equal(t, "b.example.com/two", ch[1].Name)
}

func TestParseRejectsSingleHLSStream(t *testing.T) {
	_, err := Parse(strings.NewReader("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nlow.m3u8\n"), nil)
	assert.ErrorIs(t, err, ErrSingleStream)
	_, err = Parse(strings.NewReader("#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6.0,\nseg1.ts\n"), nil)
	assert.ErrorIs(t, err, ErrSingleStream)
}

func TestParseEmptyAndJunk(t *testing.T) {
	for _, in := range []string{"", "#EXTM3U\n", "<html>not a playlist</html>"} {
		_, err := Parse(strings.NewReader(in), nil)
		assert.ErrorIs(t, err, ErrEmpty, in)
	}
}

func TestParseCapsChannels(t *testing.T) {
	var b strings.Builder
	for i := 0; i <= MaxChannels; i++ {
		b.WriteString("https://x.example.com/c.m3u8\n")
	}
	_, err := Parse(strings.NewReader(b.String()), nil)
	assert.ErrorContains(t, err, "more than")
}

func TestParseCleansNames(t *testing.T) {
	ch, err := Parse(strings.NewReader("#EXTINF:-1,Bad\x07Name"+strings.Repeat("x", 200)+"\nhttps://x.example.com/a\n"), nil)
	require.NoError(t, err)
	assert.NotContains(t, ch[0].Name, "\x07")
	assert.Len(t, []rune(ch[0].Name), 120)
}

func FuzzParse(f *testing.F) {
	f.Add(sample)
	f.Add("#EXTINF:-1 a=\"unterminated,Name\nhttp://x/y\n")
	f.Fuzz(func(t *testing.T, s string) {
		ch, err := Parse(strings.NewReader(s), nil)
		if err == nil {
			for _, c := range ch {
				u, perr := url.Parse(c.URL)
				if perr != nil || u.Host == "" {
					t.Fatalf("bad URL %q", c.URL)
				}
			}
		}
	})
}

func TestScanSkipsLongLinesAndStreams(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXTINF:-1 group-title=\"A\",One\nhttp://example.com/1.m3u8\n")
	b.WriteString("#EXTINF:-1," + strings.Repeat("x", 200*1024) + "\nhttp://example.com/junk\n")
	b.WriteString("#EXTINF:-1 group-title=\"B\",Two\r\nhttp://example.com/2.ts")
	var got []Channel
	if err := Scan(strings.NewReader(b.String()), nil, func(c Channel) error { got = append(got, c); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Name != "One" || got[2].Name != "Two" || got[2].Group != "B" || got[2].URL != "http://example.com/2.ts" {
		t.Fatalf("got %+v", got)
	}
	// the over-long #EXTINF was dropped, so its URL gets a name from the URL
	if got[1].URL != "http://example.com/junk" || len(got[1].Name) > 120 {
		t.Fatalf("junk entry %+v", got[1])
	}
}
