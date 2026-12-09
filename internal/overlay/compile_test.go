package overlay

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"streamly/internal/ffmpeg"
)

const (
	latinFont  = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
	arabicFont = "/usr/share/fonts/truetype/noto/NotoSansArabic-Regular.ttf"
)

func props(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func style(font string, size int) TextStyle {
	return TextStyle{FontID: font, FontSize: size, Color: "#FFFFFF", Align: "left", VAlign: "middle"}
}

func fullScene(t *testing.T, logo string) *Scene {
	logoID := "asset-logo"
	title := style("latin", 44)
	sub := style("latin", 28)
	sub.Color = "#C9CED4"
	centered := style("latin", 40)
	centered.Align = "center"
	centered.Outline = &struct {
		Color string `json:"color"`
		Width int    `json:"width"`
	}{"#000000", 2}
	arabic := style("arabic", 46)
	arabic.Align = "right"
	return &Scene{Version: 1, Canvas: Canvas{Width: 1280, Height: 720}, Elements: []Element{
		{ID: "bg", Type: TypeBackground, Name: "Tint", X: 0, Y: 0, Width: 1280, Height: 720, Opacity: 1, Visible: true, Z: 0,
			Props: props(BackgroundProps{Color: "#000000", Opacity: 0.15})},
		{ID: "frame", Type: TypeFrame, Name: "Frame", X: 16, Y: 16, Width: 1248, Height: 688, Opacity: 1, Visible: true, Z: 1,
			Props: props(FrameProps{Color: "#7A9EF0", Width: 6, Radius: 18})},
		{ID: "logo", Type: TypeLogo, Name: "Logo", X: 1080, Y: 40, Width: 160, Height: 80, Opacity: 0.9, Visible: true, Z: 2,
			AssetID: &logoID, Props: props(ImageProps{Fit: "contain"})},
		{ID: "badge", Type: TypeShape, Name: "Live badge", X: 40, Y: 40, Width: 140, Height: 48, Opacity: 1, Visible: true, Z: 3, Rotation: -6,
			Props: props(ShapeProps{Shape: "rect", Fill: "#D46A6A", FillOpacity: 1, Radius: 8})},
		{ID: "badge-text", Type: TypeText, Name: "LIVE", X: 40, Y: 40, Width: 140, Height: 48, Opacity: 1, Visible: true, Z: 4,
			Props: props(TextProps{Text: "LIVE", TextStyle: centered})},
		{ID: "clock", Type: TypeClock, Name: "Clock", X: 200, Y: 40, Width: 220, Height: 48, Opacity: 1, Visible: true, Z: 5,
			Props: props(ClockProps{TextStyle: centered, Format: "HH:mm:ss", Timezone: "Africa/Cairo"})},
		{ID: "count", Type: TypeCountdown, Name: "Countdown", X: 440, Y: 40, Width: 220, Height: 48, Opacity: 1, Visible: true, Z: 6,
			Props: props(CountdownProps{TextStyle: centered, Target: time.Now().Add(90 * time.Minute).Format(time.RFC3339), Format: "hh:mm:ss", FinishedText: "Starting"})},
		{ID: "ar", Type: TypeText, Name: "Arabic", X: 640, Y: 140, Width: 600, Height: 70, Opacity: 1, Visible: true, Z: 7,
			Props: props(TextProps{Text: "مرحبا بكم في البث المباشر", TextStyle: arabic})},
		{ID: "lt", Type: TypeLowerThird, Name: "Lower third", X: 60, Y: 520, Width: 640, Height: 110, Opacity: 1, Visible: true, Z: 8,
			Timeline: &Timeline{InMs: 0, OutMs: 60000, FadeInMs: 500, FadeOutMs: 500},
			Props: props(LowerThirdProps{Title: "Guest name", Subtitle: "Guest title", TitleStyle: title, SubtitleStyle: sub,
				BarColor: "#17191C", BarOpacity: 0.85, AccentColor: "#7A9EF0", AccentWidth: 8, Padding: 24})},
		{ID: "ticker", Type: TypeTicker, Name: "Ticker", X: 0, Y: 660, Width: 1280, Height: 44, Opacity: 1, Visible: true, Z: 9,
			Props: props(TickerProps{TextStyle: style("latin", 26), Text: "Breaking: Streamly overlays render with FFmpeg   •   Arabic works too: أهلاً", Speed: 120, BandColor: "#0F1520", BandOpacity: 0.9})},
		{ID: "hidden", Type: TypeText, Name: "Hidden", X: 0, Y: 0, Width: 100, Height: 40, Opacity: 1, Visible: false, Z: 10,
			Props: props(TextProps{Text: "never drawn", TextStyle: centered})},
	}}
}

func fonts(id string) (string, bool) {
	switch id {
	case "latin":
		return latinFont, true
	case "arabic":
		return arabicFont, true
	}
	return "", false
}

func TestValidateRejectsBadScenes(t *testing.T) {
	ok := func(string) error { return nil }
	fontOK := fontInfo
	cases := map[string]func(s *Scene){
		"letter spacing": func(s *Scene) {
			setProps(s, "badge-text", `{"text":"x","font_id":"latin","font_size":20,"color":"#ffffff","letter_spacing":2}`)
		},
		"unknown font": func(s *Scene) {
			setProps(s, "badge-text", `{"text":"x","font_id":"../../etc/passwd","font_size":20,"color":"#ffffff"}`)
		},
		"bad color": func(s *Scene) { setProps(s, "badge", `{"shape":"rect","fill":"red;drawtext=","fill_opacity":1}`) },
		"two time zones": func(s *Scene) {
			s.Elements = append(s.Elements, Element{ID: "c2", Type: TypeClock, Width: 10, Height: 10, Opacity: 1, Props: props(ClockProps{TextStyle: style("latin", 20), Format: "HH:mm", Timezone: "UTC"})})
		},
		"fade on loop":  func(s *Scene) { s.Elements[0].Timeline = &Timeline{InMs: 0, OutMs: 1000, LoopMs: 5000, FadeInMs: 100} },
		"out before in": func(s *Scene) { s.Elements[0].Timeline = &Timeline{InMs: 5000, OutMs: 1000} },
		"duplicate id":  func(s *Scene) { s.Elements[1].ID = s.Elements[0].ID },
		"odd canvas":    func(s *Scene) { s.Canvas.Width = 1281 },
		"unknown type":  func(s *Scene) { s.Elements[0].Type = "html" },
		"missing asset": func(s *Scene) { s.Elements[2].AssetID = nil },
		"empty text": func(s *Scene) {
			setProps(s, "badge-text", `{"text":"  ","font_id":"latin","font_size":20,"color":"#ffffff"}`)
		},
		"huge element": func(s *Scene) { s.Elements[0].Width = 9000 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s := fullScene(t, "")
			mutate(s)
			assert.ErrorIs(t, Validate(s, ok, fontOK), ErrInvalidScene)
		})
	}
	assert.NoError(t, Validate(fullScene(t, ""), ok, fontOK))
	assert.Error(t, Validate(fullScene(t, ""), func(string) error { return errors.New("image not found") }, fontOK))
}

func fontInfo(id string) ([]string, bool) {
	switch id {
	case "latin": // DejaVu Sans covers Latin and Arabic
		return []string{"latin", "arabic"}, true
	case "arabic": // Noto Sans Arabic has no Latin letters
		return []string{"arabic"}, true
	}
	return nil, false
}

func setProps(s *Scene, id, raw string) {
	for i := range s.Elements {
		if s.Elements[i].ID == id {
			s.Elements[i].Props = json.RawMessage(raw)
		}
	}
}

func TestCompileGraphShape(t *testing.T) {
	dir := t.TempDir()
	s := &Scene{Version: 1, Canvas: Canvas{Width: 1280, Height: 720}, Elements: []Element{
		{ID: "s", Type: TypeShape, X: 10, Y: 20, Width: 100, Height: 50, Opacity: 0.5, Visible: true,
			Timeline: &Timeline{InMs: 2000, OutMs: 5000}, Props: props(ShapeProps{Shape: "rect", Fill: "#112233", FillOpacity: 1})},
	}}
	c, err := Compile(s, CompileOptions{Dir: dir, Font: fonts, Asset: func(string) (Asset, error) { return Asset{}, nil }, FPS: 25})
	require.NoError(t, err)
	assert.Equal(t,
		"[0:v]fps=25,scale=1280:720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[base];"+
			"[%EXTRA0%:v]scale=100:50,format=rgba[l1];[l1]colorchannelmixer=aa=0.5[l2];"+
			`[base][l2]overlay=x=10:y=20:format=auto:eof_action=repeat:enable=between(t\,2.000\,5.000)[l3];[l3]format=yuv420p[vout]`,
		c.Graph)
	require.Len(t, c.Inputs, 1)
	svg, _ := os.ReadFile(c.Inputs[0].Path)
	assert.Contains(t, string(svg), `fill="#112233"`)
}

// TestRenderEveryElementType renders a frame with all element types through
// real FFmpeg and writes it to $STREAMLY_RENDER_OUT for visual inspection.
func TestRenderEveryElementType(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	for _, f := range []string{latinFont, arabicFont} {
		if _, err := os.Stat(f); err != nil {
			t.Skip("fonts not installed")
		}
	}
	dir := t.TempDir()
	logo := filepath.Join(dir, "logo.png")
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
		"color=c=0xF0F0F0:s=320x160,format=rgba,drawbox=x=0:y=0:w=320:h=160:color=0x7a9ef0@0.9:t=fill", "-frames:v", "1", logo).CombinedOutput()
	require.NoError(t, err, string(out))

	s := fullScene(t, logo)
	require.NoError(t, Validate(s, func(string) error { return nil }, fontInfo))
	c, err := Compile(s, CompileOptions{Dir: dir, Font: fonts, FPS: 25, Start: time.Now(),
		Asset: func(string) (Asset, error) { return Asset{Path: logo}, nil }})
	require.NoError(t, err)
	assert.Equal(t, "Africa/Cairo", c.TZ)
	assert.Contains(t, c.LiveText, "lt:title")
	assert.Contains(t, c.LiveText, "ticker")
	assert.NotContains(t, c.Graph, "never drawn")

	graph := c.Graph
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=25"}
	for i, in := range c.Inputs {
		graph = strings.ReplaceAll(graph, ffmpeg.InputPlaceholder(i), strconv.Itoa(i+1))
		args = append(args, "-loop", "1", "-framerate", "25", "-i", in.Path)
	}
	png := os.Getenv("STREAMLY_RENDER_OUT")
	if png == "" {
		png = filepath.Join(dir, "frame.png")
	}
	args = append(args, "-filter_complex", graph, "-map", "[vout]", "-ss", "2", "-frames:v", "1", png)
	cmd := exec.Command("ffmpeg", args...)
	cmd.Env = append(os.Environ(), "TZ="+c.TZ)
	out, err = cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	info, err := os.Stat(png)
	require.NoError(t, err)
	assert.Greater(t, info.Size(), int64(10_000))
}

// Keep in sync with resources/frontend/src/features/studio/svg.test.ts.
func TestShapeSVGMatchesFrontend(t *testing.T) {
	assert.Equal(t,
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50" viewBox="0 0 100 50"><rect x="0" y="0" width="100" height="50" rx="0" fill="#112233" fill-opacity="1" stroke="none" stroke-width="0"/></svg>`,
		ShapeSVG(100, 50, ShapeProps{Shape: "rect", Fill: "#112233", FillOpacity: 1}))
}
