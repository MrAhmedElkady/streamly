package overlay

import (
	"encoding/json"
	"image"
	"image/png"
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

// renderFrame renders one frame of a compiled scene over a fixed test image.
func renderFrame(t *testing.T, c *Compiled, dir, name string) image.Image {
	t.Helper()
	for i, sl := range c.Static {
		out, err := exec.Command("ffmpeg", RenderArgs(sl, sl.Path)...).CombinedOutput()
		require.NoError(t, err, "static %d: %s", i, out)
	}
	graph := c.Graph
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "color=c=0x336699:s=1920x1080:r=25"}
	for i, in := range c.Inputs {
		graph = strings.ReplaceAll(graph, ffmpeg.InputPlaceholder(i), strconv.Itoa(i+1))
		args = append(args, "-loop", "1", "-framerate", "25", "-i", in.Path)
	}
	p := filepath.Join(dir, name)
	args = append(args, "-filter_complex", graph, "-map", "[vout]", "-frames:v", "1", p)
	cmd := exec.Command("ffmpeg", args...)
	cmd.Env = append(os.Environ(), "TZ=UTC")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	f, err := os.Open(p)
	require.NoError(t, err)
	defer f.Close()
	img, err := png.Decode(f)
	require.NoError(t, err)
	return img
}

func meanDiff(a, b image.Image) float64 {
	var sum, n float64
	r := a.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			r1, g1, b1, _ := a.At(x, y).RGBA()
			r2, g2, b2, _ := b.At(x, y).RGBA()
			d := func(p, q uint32) float64 {
				if p > q {
					return float64(p-q) / 257
				}
				return float64(q-p) / 257
			}
			sum += d(r1, r2) + d(g1, g2) + d(b1, b2)
			n += 3
		}
	}
	return sum / n
}

func TestStaticLayersLookTheSame(t *testing.T) {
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
	opts := func(d string, static bool) CompileOptions {
		require.NoError(t, os.MkdirAll(d, 0o750))
		return CompileOptions{Dir: d, Font: fonts, FPS: 25, Start: time.Unix(0, 0), Static: static,
			Asset: func(string) (Asset, error) { return Asset{Path: logo}, nil }}
	}
	plain, err := Compile(s, opts(filepath.Join(dir, "plain"), false))
	require.NoError(t, err)
	static, err := Compile(s, opts(filepath.Join(dir, "static"), true))
	require.NoError(t, err)
	require.NotEmpty(t, static.Static)
	assert.Less(t, strings.Count(static.Graph, "overlay="), strings.Count(plain.Graph, "overlay="), "fixed layers are merged")

	a := renderFrame(t, plain, dir, "plain.png")
	b := renderFrame(t, static, dir, "static.png")
	d := meanDiff(a, b)
	t.Logf("mean difference %.2f / 255", d)
	assert.Less(t, d, 2.0)

	// A text change keeps the signature (it is applied by re-rendering);
	// moving a clock does not.
	cp := *s
	cp.Elements = append([]Element(nil), s.Elements...)
	s2 := &cp
	for i := range s2.Elements {
		if s2.Elements[i].Type == TypeText {
			setProps(s2, s2.Elements[i].ID, `{"text":"Changed","font_id":"latin","font_size":40,"color":"#FFFFFF","align":"left","valign":"middle","line_height":1.2}`)
		}
	}
	again, err := Compile(s2, opts(filepath.Join(dir, "again"), true))
	require.NoError(t, err)
	assert.Equal(t, static.Signature, again.Signature)

	// Moving, resizing and adding fixed layers keep it too.
	for i := range s2.Elements {
		if s2.Elements[i].Type == TypeText {
			s2.Elements[i].X += 700
			s2.Elements[i].Width += 200
		}
	}
	// The Studio puts a new element on top of everything, clocks included.
	s2.Elements = append(s2.Elements, Element{ID: "new-box", Type: TypeShape, X: 1500, Y: 900, Width: 200, Height: 100, Opacity: 1, Visible: true, Z: 100,
		Props: props(ShapeProps{Shape: "rect", Fill: "#FF0000", FillOpacity: 1})})
	movedFixed, err := Compile(s2, opts(filepath.Join(dir, "moved-fixed"), true))
	require.NoError(t, err)
	assert.Equal(t, static.Signature, movedFixed.Signature, "fixed layers can move and be added live")
	for i := range s2.Elements {
		if s2.Elements[i].Type == TypeClock {
			s2.Elements[i].X += 10
		}
	}
	moved, err := Compile(s2, opts(filepath.Join(dir, "moved"), true))
	require.NoError(t, err)
	assert.NotEqual(t, static.Signature, moved.Signature)
}

func TestScaleScene(t *testing.T) {
	s := &Scene{Canvas: Canvas{Width: 1920, Height: 1080}, Elements: []Element{{ID: "a", Type: TypeText, X: 120, Y: 60, Width: 700, Height: 90,
		Props: props(map[string]any{"text": "x", "font_size": 56, "outline": map[string]any{"width": 3, "color": "#000"}, "shadow": map[string]any{"x": 2, "y": 3}})}}}
	k := ScaleScene(s, 720.0/1080)
	assert.Equal(t, 1280, k.Canvas.Width)
	assert.Equal(t, 720, k.Canvas.Height)
	e := k.Elements[0]
	assert.Equal(t, 80.0, e.X)
	assert.Equal(t, 467.0, e.Width)
	var p TextProps
	require.NoError(t, json.Unmarshal(e.Props, &p))
	assert.Equal(t, 37, p.FontSize)
	assert.Equal(t, 2, p.Outline.Width)
	assert.Equal(t, 2, p.Shadow.Y)
	assert.Equal(t, 1920, s.Canvas.Width, "the original is untouched")
}

func TestFixedLayerOverlappingAClockStaysAboveIt(t *testing.T) {
	dir := t.TempDir()
	clock := Element{ID: "clock", Type: TypeClock, X: 100, Y: 100, Width: 300, Height: 80, Opacity: 1, Visible: true, Z: 1,
		Props: props(ClockProps{TextStyle: style("latin", 40), Format: "HH:mm", Timezone: "UTC"})}
	box := func(id string, x float64, z int) Element {
		return Element{ID: id, Type: TypeShape, X: x, Y: 100, Width: 100, Height: 80, Opacity: 1, Visible: true, Z: z,
			Props: props(ShapeProps{Shape: "rect", Fill: "#FF0000", FillOpacity: 1})}
	}
	compile := func(els ...Element) *Compiled {
		d, err := os.MkdirTemp(dir, "c")
		require.NoError(t, err)
		c, err := Compile(&Scene{Canvas: Canvas{Width: 1920, Height: 1080}, Elements: els}, CompileOptions{Dir: d, Font: fonts, FPS: 25, Start: time.Unix(0, 0), Static: true,
			Asset: func(string) (Asset, error) { return Asset{}, nil }})
		require.NoError(t, err)
		return c
	}
	apart := compile(clock, box("b", 1000, 2))
	require.Len(t, apart.Static, 1)
	assert.Equal(t, 0, apart.Static[0].Segment, "not overlapping: drawn under the clock's segment")
	over := compile(clock, box("b", 150, 2))
	require.Len(t, over.Static, 1)
	assert.Equal(t, 1, over.Static[0].Segment, "overlapping: stays above the clock")
}
