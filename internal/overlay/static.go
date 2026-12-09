package overlay

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"streamly/internal/ffmpeg"
)

// Fixed layers (images, shapes, frames, text, banners, lower thirds without
// timing) are rendered into canvas-sized PNGs, one per segment of fixed
// layers between live ones. The broadcast overlays those PNGs, which FFmpeg
// re-reads twice a second, so:
//
//   - any saved change to fixed layers (edits, moves, resizes, new or
//     deleted ones) goes on air by replacing the PNGs, with no restart, and
//   - FFmpeg blends one pre-rendered picture per frame instead of
//     generating, drawing and blending a full-rate layer for every element.
//
// Clocks, dates, countdowns, tickers and anything with a timeline stay live
// FFmpeg filters.

// Rect is an area of the canvas in pixels.
type Rect struct {
	X, Y, W, H int
}

// StaticLayer is one rendered PNG and how to render it again.
type StaticLayer struct {
	Path   string              `json:"path"` // the PNG the broadcast reads
	Rect   Rect                `json:"rect"`
	Graph  string              `json:"graph"` // writes [vout]; inputs as ffmpeg.InputPlaceholder
	Inputs []ffmpeg.ExtraInput `json:"inputs"`
	Texts  []string            `json:"texts"` // live text keys drawn into it
	// Segment: how many live elements are below it.
	Segment int `json:"segment"`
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
