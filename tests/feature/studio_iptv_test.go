package feature

import (
	"encoding/json"
	nethttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"streamly/app/facades"
)

// StudioIPTVSuite covers saving overlays with layers (their JSON props must
// read back from SQLite) and saved IPTV playlists.
type StudioIPTVSuite struct{ M3USuite }

func TestStudioIPTVSuite(t *testing.T) { suite.Run(t, new(StudioIPTVSuite)) }

func (s *StudioIPTVSuite) TearDownTest() {
	_, _ = facades.Orm().Query().Exec(`DELETE FROM overlay_elements WHERE template_id IN (SELECT id FROM overlay_templates WHERE name LIKE 'studio-test%')`)
	_, _ = facades.Orm().Query().Exec(`DELETE FROM overlay_templates WHERE name LIKE 'studio-test%'`)
	_, _ = facades.Orm().Query().Exec(`DELETE FROM iptv_playlists WHERE name LIKE 'iptv-test%'`)
	s.M3USuite.TearDownTest()
}

func (s *StudioIPTVSuite) get(path string) (int, map[string]any) {
	rec := &statusRecorder{}
	res, err := s.Http(rec).WithCookies(s.cookies).Get(path)
	s.Require().NoError(err)
	content, _ := res.Content()
	var out map[string]any
	_ = json.Unmarshal([]byte(content), &out)
	return statusCode(res, rec), out
}

func (s *StudioIPTVSuite) put(path string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	rec := &statusRecorder{}
	res, err := s.Http(rec).WithCookies(s.cookies).WithHeader("X-CSRF-TOKEN", s.csrf).
		WithHeader("Content-Type", "application/json").Put(path, strings.NewReader(string(b)))
	s.Require().NoError(err)
	content, _ := res.Content()
	var out map[string]any
	_ = json.Unmarshal([]byte(content), &out)
	return statusCode(res, rec), out
}

func (s *StudioIPTVSuite) TestOverlayWithLayersSavesAndReloads() {
	code, body := s.post("/api/v1/overlay-templates", map[string]any{"name": "studio-test overlay"})
	s.Require().Equal(201, code, body)
	id := body["data"].(map[string]any)["id"].(string)

	shape := map[string]any{"id": "0193a6a0-0000-7000-8000-000000000001", "type": "shape", "name": "Box", "x": 10, "y": 10, "width": 200, "height": 100,
		"rotation": 0, "opacity": 1, "visible": true, "locked": false, "z": 0, "asset_id": nil, "timeline": nil,
		"props": map[string]any{"shape": "rect", "fill": "#7A9EF0", "fill_opacity": 1, "stroke": "", "stroke_width": 0, "radius": 8}}
	scene := map[string]any{"version": 1, "canvas": map[string]any{"width": 1920, "height": 1080}, "elements": []any{shape}}
	code, body = s.put("/api/v1/overlay-templates/"+id, map[string]any{"name": "studio-test overlay", "description": "", "scene": scene})
	s.Require().Equal(200, code, body)

	code, body = s.get("/api/v1/overlay-templates/" + id)
	s.Require().Equal(200, code, body)
	els := body["data"].(map[string]any)["scene"].(map[string]any)["elements"].([]any)
	s.Require().Len(els, 1)
	s.Equal("#7A9EF0", els[0].(map[string]any)["props"].(map[string]any)["fill"])
}

func (s *StudioIPTVSuite) TestPastedPlaylistIsSavedAndBrowsable() {
	code, body := s.post("/api/v1/iptv-playlists", map[string]any{"name": "iptv-test list", "content": "#EXTM3U\n" +
		"#EXTINF:-1 group-title=\"News\",m3u-test News 1\nhttps://cdn.example.com/live/u/p/1.m3u8\n" +
		"#EXTINF:-1 group-title=\"News\",m3u-test News 2\nhttps://cdn.example.com/live/u/p/2.m3u8\n" +
		"#EXTINF:-1 group-title=\"Films\",m3u-test Film\nhttps://cdn.example.com/movie/u/p/3.mkv\n"})
	s.Require().Equal(202, code, body)
	id := body["data"].(map[string]any)["id"].(string)

	var pl map[string]any
	for range 50 {
		_, body = s.get("/api/v1/iptv-playlists/" + id)
		pl = body["data"].(map[string]any)
		if pl["status"] == "ready" || pl["status"] == "failed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.Require().Equal("ready", pl["status"], pl)
	s.EqualValues(3, pl["channel_count"])
	s.Len(pl["groups"], 2)
	s.EqualValues(1, pl["kinds"].(map[string]any)["movie"])

	code, body = s.get("/api/v1/iptv-playlists/" + id + "/channels?group=News&per_page=1&page=2")
	s.Require().Equal(nethttp.StatusOK, code, body)
	s.EqualValues(2, body["meta"].(map[string]any)["total"])
	row := body["data"].([]any)[0].(map[string]any)
	s.Equal("m3u-test News 2", row["name"])
	s.Equal("https://cdn.example.com/live/****/****/2.m3u8", row["display_url"], "the account in the path is hidden")

	code, body = s.post("/api/v1/iptv-playlists/"+id+"/import", map[string]any{"group": "News"})
	s.Require().Equal(201, code, body)
	s.Len(body["data"].(map[string]any)["results"], 2)

	code, _ = s.post("/api/v1/iptv-playlists/"+id+"/refresh", map[string]any{})
	s.Equal(409, code, "pasted playlists cannot be refreshed")
}
