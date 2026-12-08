package overlay

import (
	"fmt"
	"math"
	"strings"
)

// The SVGs below are generated only from validated numbers and #RRGGBB
// colors, rendered by FFmpeg's librsvg decoder and, identically, by the
// browser in the Studio.

func num(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

func svgDoc(w, h float64, body string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s">%s</svg>`,
		num(w), num(h), num(w), num(h), body)
}

func ShapeSVG(w, h float64, p ShapeProps) string {
	fill := "none"
	if p.Fill != "" {
		fill = p.Fill
	}
	stroke, sw := "none", p.StrokeWidth
	if p.Stroke != "" && sw > 0 {
		stroke = p.Stroke
	} else {
		sw = 0
	}
	inset := sw / 2
	attrs := fmt.Sprintf(`fill="%s" fill-opacity="%s" stroke="%s" stroke-width="%s"`, fill, num(p.FillOpacity), stroke, num(sw))
	switch p.Shape {
	case "ellipse":
		return svgDoc(w, h, fmt.Sprintf(`<ellipse cx="%s" cy="%s" rx="%s" ry="%s" %s/>`,
			num(w/2), num(h/2), num(math.Max(0, w/2-inset)), num(math.Max(0, h/2-inset)), attrs))
	case "line":
		lw := math.Max(1, sw)
		color := p.Stroke
		if color == "" {
			color = fill
		}
		return svgDoc(w, h, fmt.Sprintf(`<line x1="0" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="%s" stroke-opacity="%s"/>`,
			num(h/2), num(w), num(h/2), color, num(lw), num(math.Max(p.FillOpacity, 0.0001))))
	default:
		r := math.Min(p.Radius, math.Min(w, h)/2)
		return svgDoc(w, h, fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="%s" %s/>`,
			num(inset), num(inset), num(math.Max(0, w-sw)), num(math.Max(0, h-sw)), num(r), attrs))
	}
}

func FrameSVG(w, h float64, p FrameProps) string {
	return ShapeSVG(w, h, ShapeProps{Shape: "rect", Stroke: p.Color, StrokeWidth: p.Width, Radius: p.Radius, FillOpacity: 0})
}

func FillSVG(w, h float64, color string, opacity, radius float64) string {
	return ShapeSVG(w, h, ShapeProps{Shape: "rect", Fill: color, FillOpacity: opacity, Radius: radius})
}

// LowerThirdSVG draws the bar and an accent stripe on the leading edge.
func LowerThirdSVG(w, h float64, p LowerThirdProps) string {
	body := fmt.Sprintf(`<rect width="%s" height="%s" fill="%s" fill-opacity="%s"/>`, num(w), num(h), p.BarColor, num(p.BarOpacity))
	if p.AccentWidth > 0 {
		body += fmt.Sprintf(`<rect width="%s" height="%s" fill="%s"/>`, num(p.AccentWidth), num(h), p.AccentColor)
	}
	return svgDoc(w, h, body)
}
