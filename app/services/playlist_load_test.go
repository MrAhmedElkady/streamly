package services

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"testing"
	"time"
)

// genPlaylist writes n channels spread over groups, Xtream style.
func genPlaylist(n int) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		w := pw
		fmt.Fprintln(w, "#EXTM3U")
		for i := 1; i <= n; i++ {
			kind, grp := "live", fmt.Sprintf("Live %d", i%50)
			if i%3 == 0 {
				kind, grp = "movie", fmt.Sprintf("Films %d", i%400)
			} else if i%3 == 1 && i > n/2 {
				kind, grp = "series", fmt.Sprintf("Series %d", i%700)
			}
			fmt.Fprintf(w, "#EXTINF:-1 tvg-id=\"c%d\" tvg-logo=\"http://img.example.com/%d.png\" group-title=\"%s\",Channel %d HD\n", i, i, grp, i)
			fmt.Fprintf(w, "http://iptv.example.com:8080/%s/user/pass/%d.ts\n", map[string]string{"live": "live", "movie": "movie", "series": "series"}[kind], i)
		}
		pw.Close()
	}()
	return pr
}

func TestPlaylistLoad(t *testing.T) {
	n := 60000
	s := &PlaylistService{}
	file := filepath.Join(t.TempDir(), "p.db")
	start := time.Now()
	calls := 0
	got, groups, err := s.load(context.Background(), file, genPlaylist(n), nil, func(int64) { calls++ })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d channels, %d groups in %s", got, groups, time.Since(start))
	if got != int64(n) || groups != 50+400+700 {
		t.Fatalf("got %d channels %d groups", got, groups)
	}
	db, err := s.open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var movies, inGroup int64
	if err := db.QueryRow(`SELECT SUM(count) FROM groups WHERE kind = 'movie'`).Scan(&movies); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM channels WHERE grp = 'Films 3'`).Scan(&inGroup); err != nil {
		t.Fatal(err)
	}
	if movies != int64(n/3) || inGroup == 0 {
		t.Fatalf("movies %d (want %d), Films 3 has %d", movies, n/3, inGroup)
	}
}

func TestChannelKind(t *testing.T) {
	for raw, want := range map[string]string{
		"http://x.com:8080/movie/u/p/1.mkv": "movie",
		"http://x.com/series/u/p/2.mp4":     "series",
		"http://x.com/live/u/p/3.ts":        "live",
		"http://x.com/u/p/4":                "live",
		"https://cdn.example.com/a.m3u8":    "live",
		"rtmp://x.com/movie/stream":         "movie",
	} {
		if got := channelKind(raw); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}

func TestMaskXtreamPath(t *testing.T) {
	for raw, want := range map[string]string{
		"http://x.com:8080/live/bob/secret/123.ts":    "http://x.com:8080/live/****/****/123.ts",
		"http://x.com/movie/bob/secret/9.mkv":         "http://x.com/movie/****/****/9.mkv",
		"http://x.com/bob/secret/123":                 "http://x.com/****/****/123",
		"https://cdn.example.com/hls/news/index.m3u8": "https://cdn.example.com/hls/news/index.m3u8",
		"https://cdn.example.com/a.m3u8":              "https://cdn.example.com/a.m3u8",
	} {
		u, _ := url.Parse(raw)
		if got := DisplayURL(maskXtreamPath(u)); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}
