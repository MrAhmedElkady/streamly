package overlay

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"

	"streamly/internal/ffmpeg"
)

// Fixed layers (images, shapes, frames, text, banners, lower thirds without
// timing) are rendered once into PNGs, one per run of consecutive fixed
// layers, cropped to the area they cover. The broadcast overlays those PNGs,
// which FFmpeg re-reads twice a second, so:
//
//   - a saved change to fixed layers goes on air by replacing the PNGs, with
//     no restart (when the layer structure is unchanged), and
//   - FFmpeg blends a few small pictures per frame instead of generating,
//     drawing and blending a full-rate layer for every element.
//
// Clocks, dates, countdowns, tickers and anything with a timeline stay live
// FFmpeg filters.

// Rect is an area of the canvas in pixels.
type Rect struct {
	X, Y, W, H int
}

// staticMargin is the room around a fixed layer's PNG (5% of the height).
func staticMargin(canvasH int) int { return max(8, canvasH/20) &^ 1 }

// grow adds m on every side, within the canvas.
func (r Rect) grow(m, cw, ch int) Rect {
	x0, y0 := max(0, r.X-m), max(0, r.Y-m)
	x1, y1 := min(cw, r.X+r.W+m), min(ch, r.Y+r.H+m)
	return Rect{X: x0 &^ 1, Y: y0 &^ 1, W: (x1 - x0&^1) &^ 1, H: (y1 - y0&^1) &^ 1}
}

func (r Rect) contains(o Rect) bool {
	return o.X >= r.X && o.Y >= r.Y && o.X+o.W <= r.X+r.W && o.Y+o.H <= r.Y+r.H
}

// StaticLayer is one rendered PNG and how to render it again.
type StaticLayer struct {
	Path   string              `json:"path"` // the PNG the broadcast reads
	Rect   Rect                `json:"rect"`
	Graph  string              `json:"graph"` // writes [vout]; inputs as ffmpeg.InputPlaceholder
	Inputs []ffmpeg.ExtraInput `json:"inputs"`
	Texts  []string            `json:"texts"` // live text keys drawn into it
}

// isStatic reports whether an element looks the same on every frame.
func isStatic(el *Element) bool {
	switch el.Type {
	case TypeImage, TypeLogo, TypeWatermark, TypeBackground, TypeShape, TypeFrame, TypeText, TypeBanner, TypeLowerThird:
	default:
		return false
	}
	t := el.Timeline
	return t == nil || (t.InMs == 0 && t.OutMs == 0 && t.FadeInMs == 0 && t.FadeOutMs == 0 && t.LoopMs == 0)
}

// rectOf is the canvas area an element covers, rotation included.
func rectOf(el *Element) (x0, y0, x1, y1 float64) {
	w, h := math.Round(el.Width), math.Round(el.Height)
	x0, y0 = el.X, el.Y
	if r := math.Mod(el.Rotation, 360); r != 0 {
		rad := r * math.Pi / 180
		rw := math.Ceil(math.Abs(w*math.Cos(rad)) + math.Abs(h*math.Sin(rad)))
		rh := math.Ceil(math.Abs(w*math.Sin(rad)) + math.Abs(h*math.Cos(rad)))
		rw, rh = rw+math.Mod(rw, 2), rh+math.Mod(rh, 2)
		x0 -= (rw - w) / 2
		y0 -= (rh - h) / 2
		w, h = rw, rh
	}
	return x0, y0, x0 + w, y0 + h
}

// boundsOf is the even-aligned area covering els, clipped to the canvas.
func boundsOf(els []*Element, cw, ch int) (Rect, bool) {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, el := range els {
		x0, y0, x1, y1 := rectOf(el)
		minX, minY, maxX, maxY = math.Min(minX, x0), math.Min(minY, y0), math.Max(maxX, x1), math.Max(maxY, y1)
	}
	x0 := max(0, int(math.Floor(minX)))
	y0 := max(0, int(math.Floor(minY)))
	x1 := min(cw, int(math.Ceil(maxX)))
	y1 := min(ch, int(math.Ceil(maxY)))
	x0, y0 = x0&^1, y0&^1
	if x1%2 == 1 && x1 < cw {
		x1++
	}
	if y1%2 == 1 && y1 < ch {
		y1++
	}
	if x1-x0 < 2 || y1-y0 < 2 {
		return Rect{}, false
	}
	return Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
}

// RenderArgs are the FFmpeg arguments that render a static layer to out
// (a PNG with transparency).
func RenderArgs(sl StaticLayer, out string) []string {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-y"}
	graph := sl.Graph
	for i, in := range sl.Inputs {
		args = append(args, "-protocol_whitelist", "file")
		if in.Loop {
			args = append(args, "-loop", "1")
		}
		args = append(args, "-i", in.Path)
		graph = strings.ReplaceAll(graph, ffmpeg.InputPlaceholder(i), strconv.Itoa(i))
	}
	return append(args, "-filter_complex", graph, "-map", "[vout]", "-frames:v", "1", "-c:v", "png", "-f", "image2", "-update", "1", out)
}

// scaledKeys are prop fields measured in pixels; intKeys of them are ints.
var (
	scaledKeys = map[string]bool{"font_size": true, "padding": true, "width": true, "x": true, "y": true, "speed": true,
		"letter_spacing": true, "stroke_width": true, "radius": true, "accent_width": true}
	intKeys = map[string]bool{"font_size": true, "padding": true, "x": true, "y": true, "speed": true}
)

// ScaleScene returns a copy of s drawn at k times its size (k < 1 composites
// a 1080p design straight at 720p instead of scaling the video up and down).
func ScaleScene(s *Scene, k float64) *Scene {
	out := *s
	out.Canvas.Width = even(float64(s.Canvas.Width) * k)
	out.Canvas.Height = even(float64(s.Canvas.Height) * k)
	out.Elements = make([]Element, len(s.Elements))
	for i, e := range s.Elements {
		e.X, e.Y = math.Round(e.X*k), math.Round(e.Y*k)
		e.Width, e.Height = math.Max(1, math.Round(e.Width*k)), math.Max(1, math.Round(e.Height*k))
		var props map[string]any
		if json.Unmarshal(e.Props, &props) == nil {
			scaleProps(props, k)
			e.Props, _ = json.Marshal(props)
		}
		out.Elements[i] = e
	}
	return &out
}

func scaleProps(m map[string]any, k float64) {
	for key, v := range m {
		switch t := v.(type) {
		case map[string]any:
			scaleProps(t, k)
		case float64:
			if !scaledKeys[key] {
				continue
			}
			if intKeys[key] {
				n := math.Round(t * k)
				if key == "font_size" {
					n = math.Max(1, n)
				}
				m[key] = n
			} else {
				m[key] = t * k
			}
		}
	}
}

func even(v float64) int {
	n := int(math.Round(v))
	return max(2, n+n%2)
}

// clusterGap: elements closer than this share a PNG.
const clusterGap = 24

// clusters splits a run of fixed elements into groups that do not overlap
// (with a small gap), keeping paint order inside each group. Groups that
// don't overlap can be drawn in any order.
func clusters(run []*Element) [][]*Element {
	type group struct {
		els            []*Element
		x0, y0, x1, y1 float64
	}
	var groups []*group
	for _, el := range run {
		x0, y0, x1, y1 := rectOf(el)
		g := &group{els: []*Element{el}, x0: x0, y0: y0, x1: x1, y1: y1}
		// Merge every group this element touches, until none is left.
		for merged := true; merged; {
			merged = false
			for i, o := range groups {
				if g.x0 <= o.x1+clusterGap && o.x0 <= g.x1+clusterGap && g.y0 <= o.y1+clusterGap && o.y0 <= g.y1+clusterGap {
					g.els = append(o.els, g.els...)
					g.x0, g.y0, g.x1, g.y1 = math.Min(g.x0, o.x0), math.Min(g.y0, o.y0), math.Max(g.x1, o.x1), math.Max(g.y1, o.y1)
					groups = append(groups[:i], groups[i+1:]...)
					merged = true
					break
				}
			}
		}
		groups = append(groups, g)
	}
	// Paint order inside a group: the run's order (z).
	pos := map[*Element]int{}
	for i, el := range run {
		pos[el] = i
	}
	out := make([][]*Element, len(groups))
	for i, g := range groups {
		sort.SliceStable(g.els, func(a, b int) bool { return pos[g.els[a]] < pos[g.els[b]] })
		out[i] = g.els
	}
	sort.SliceStable(out, func(a, b int) bool { return pos[out[a][0]] < pos[out[b][0]] })
	return out
}
