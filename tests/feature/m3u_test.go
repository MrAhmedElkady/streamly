package feature

import (
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"streamly/app/facades"
	"streamly/tests"
)

// M3USuite covers reading IPTV playlists and importing channels as sources.
// Source URLs are resolved when saved (egress policy), so they use
// example.com, which resolves publicly.
type M3USuite struct {
	suite.Suite
	tests.TestCase
	q       *SQLiteQueriesSuite
	cookies []*nethttp.Cookie
	csrf    string
}

func TestM3USuite(t *testing.T) { suite.Run(t, new(M3USuite)) }

func (s *M3USuite) SetupTest() {
	s.q = &SQLiteQueriesSuite{TestCase: s.TestCase}
	s.q.SetT(s.T())
	s.cookies, s.csrf = s.q.login()
}

func (s *M3USuite) TearDownTest() {
	_, _ = facades.Orm().Query().Exec(`DELETE FROM sources WHERE name LIKE 'm3u-test %'`)
	_, _ = facades.Orm().Query().Exec(`DELETE FROM users WHERE email = ?`, s.q.email)
}

func (s *M3USuite) post(path string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	rec := &statusRecorder{}
	res, err := s.Http(rec).WithCookies(s.cookies).WithHeader("X-CSRF-TOKEN", s.csrf).
		WithHeader("Content-Type", "application/json").Post(path, strings.NewReader(string(b)))
	s.Require().NoError(err)
	content, _ := res.Content()
	var out map[string]any
	_ = json.Unmarshal([]byte(content), &out)
	return statusCode(res, rec), out
}

func (s *M3USuite) TestReadPastedPlaylist() {
	code, body := s.post("/api/v1/sources/m3u", map[string]any{"content": "#EXTM3U\n" +
		"#EXTINF:-1 group-title=\"News\" tvg-logo=\"https://l.example.com/a.png\",m3u-test News\n" +
		"#EXTVLCOPT:http-user-agent=VLC/3.0\n" +
		"https://cdn.example.com/news.m3u8\n" +
		"#EXTINF:-1,m3u-test Music\nrtmp://rtmp.example.com/live/music\n"})
	s.Require().Equal(200, code, body)
	channels := body["data"].(map[string]any)["channels"].([]any)
	s.Len(channels, 2)
	first := channels[0].(map[string]any)
	s.Equal("m3u-test News", first["name"])
	s.Equal("News", first["group"])
	s.Equal("VLC/3.0", first["user_agent"])
}

func (s *M3USuite) TestPlaylistURLOnPrivateNetworkIsRefused() {
	// The cloud metadata address: blocked whatever STREAMLY_EGRESS_ALLOW says
	// about loopback in a dev .env.
	code, body := s.post("/api/v1/sources/m3u", map[string]any{"url": "http://169.254.169.254/latest/list.m3u"})
	s.Equal(422, code, body)
	s.Contains(body["error"].(map[string]any)["fields"].(map[string]any)["url"].([]any)[0], "private or local network")
}

// A public-looking URL that redirects to a blocked address must be refused
// when the redirect is followed (the dial is checked, not only the first URL).
func (s *M3USuite) TestRedirectToBlockedAddressIsRefused() {
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		nethttp.Redirect(w, r, "http://169.254.169.254/list.m3u", nethttp.StatusFound)
	}))
	defer srv.Close()
	code, body := s.post("/api/v1/sources/m3u", map[string]any{"url": srv.URL + "/list.m3u"})
	s.Equal(422, code, body)
	if code == 422 && strings.Contains(srv.URL, "127.0.0.1") {
		msg := body["error"].(map[string]any)["fields"].(map[string]any)["url"].([]any)[0].(string)
		// Either loopback itself is blocked (CI) or, when a dev .env allows
		// it, the redirect target is.
		s.Contains(msg, "private or local network")
	}
}

func (s *M3USuite) TestSingleHLSStreamGetsAClearMessage() {
	code, body := s.post("/api/v1/sources/m3u", map[string]any{"content": "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nlow.m3u8\n"})
	s.Equal(422, code, body)
	s.Contains(body["error"].(map[string]any)["fields"].(map[string]any)["content"].([]any)[0], "single HLS stream")
}

func (s *M3USuite) TestImportCreatesSources() {
	code, body := s.post("/api/v1/sources/import", map[string]any{"channels": []map[string]string{
		{"name": "m3u-test HLS", "url": "https://example.com/a.m3u8", "user_agent": "VLC/3.0", "referer": "https://example.com/"},
		{"name": "m3u-test RTMP", "url": "rtmp://example.com/live/b"},
		{"name": "m3u-test Bad", "url": "ftp://files.example.com/c"},
	}})
	s.Require().Equal(201, code, body)
	results := body["data"].(map[string]any)["results"].([]any)
	s.Require().Len(results, 3)
	s.Require().Empty(results[0].(map[string]any)["error"], results)
	s.Require().Empty(results[1].(map[string]any)["error"], results)
	hls := results[0].(map[string]any)["source"].(map[string]any)
	s.Equal("hls", hls["type"])
	s.Equal("VLC/3.0", hls["options"].(map[string]any)["user_agent"])
	s.Equal("rtmp", results[1].(map[string]any)["source"].(map[string]any)["type"])
	s.NotEmpty(results[2].(map[string]any)["error"], "a bad URL fails alone, the others are created")

	var n int64
	s.Require().NoError(facades.Orm().Query().Raw(`SELECT count(*) FROM sources WHERE name LIKE 'm3u-test %'`).Scan(&n))
	s.EqualValues(2, n)
}

func (s *M3USuite) TestHeaderInjectionIsRejected() {
	code, body := s.post("/api/v1/sources", map[string]any{"name": "m3u-test Inject", "type": "hls",
		"url": "https://example.com/a.m3u8", "options": map[string]any{"user_agent": "VLC\r\nX-Evil: 1"}})
	s.Equal(422, code, body)
	s.Contains(body["error"].(map[string]any)["fields"], "options.user_agent", "rejected for the header, not the URL")
	code, _ = s.post("/api/v1/sources/import", map[string]any{"channels": []map[string]string{}})
	s.Equal(422, code)
}
