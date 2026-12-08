package overlay

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"streamly/internal/ffmpeg"
)

// Asset is what the compiler needs to know about an image asset.
type Asset struct {
	Path string
}

type CompileOptions struct {
	// Dir receives generated files (SVGs, text files). One per run.
	Dir string
	// Asset resolves an asset id to a local file.
	Asset func(id string) (Asset, error)
	// Font resolves a font id to a font file.
	Font func(id string) (string, bool)
	// Start is the wall-clock time the stream starts (countdowns).
	Start time.Time
	FPS   int
}

// Compiled is the FFmpeg side of a scene.
type Compiled struct {
	// Graph reads [0:v] and writes [vout]. Extra input labels are written as
	// ffmpeg.InputPlaceholder(i) and resolved by ffmpeg.BuildArgs.
	Graph  string
	Inputs []ffmpeg.ExtraInput
	// TZ is the time zone for clocks and dates ("" = server default).
	TZ string
	// LiveText maps "elementID" or "elementID:title|subtitle" to the text
	// file FFmpeg re-reads every frame, for live edits while on air.
	LiveText map[string]string
	// Files lists every local file the graph references (generated files,
	// fonts, images), for copying to remote nodes.
	Files []string
}

// Compile turns a validated scene into a filter graph.
func Compile(s *Scene, opt CompileOptions) (*Compiled, error) {
	if opt.FPS <= 0 {
		opt.FPS = 30
	}
	if err := os.MkdirAll(opt.Dir, 0o750); err != nil {
		return nil, err
	}
	c := &compiler{opt: opt, out: &Compiled{LiveText: map[string]string{}}, scene: s}
	return c.run()
}

type compiler struct {
	opt   CompileOptions
	scene *Scene
	out   *Compiled
	parts []string
	n     int
}

func (c *compiler) label() string {
	c.n++
	return "l" + strconv.Itoa(c.n)
}

func (c *compiler) addFile(p string) {
	for _, f := range c.out.Files {
		if f == p {
			return
		}
	}
	c.out.Files = append(c.out.Files, p)
}

func (c *compiler) input(path string, framerate int, loop bool) string {
	c.addFile(path)
	c.out.Inputs = append(c.out.Inputs, ffmpeg.ExtraInput{Path: path, Loop: loop, Framerate: framerate})
	return ffmpeg.InputPlaceholder(len(c.out.Inputs)-1) + ":v"
}

func (c *compiler) writeFile(name, content string) (string, error) {
	p := filepath.Join(c.opt.Dir, name)
	if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
		return "", err
	}
	c.addFile(p)
	return p, nil
}

func (c *compiler) run() (*Compiled, error) {
	cw, ch := c.scene.Canvas.Width, c.scene.Canvas.Height
	// Fit the source into the canvas; overlays are composited at canvas size
	// and the output profile scales the result afterwards.
	c.parts = append(c.parts, fmt.Sprintf("[0:v]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[base]", cw, ch, cw, ch))
	prev := "base"

	els := make([]Element, 0, len(c.scene.Elements))
	for _, e := range c.scene.Elements {
		if e.Visible {
			els = append(els, e)
		}
	}
	sort.SliceStable(els, func(i, j int) bool { return els[i].Z < els[j].Z })

	for i := range els {
		el := &els[i]
		layer, err := c.layer(el)
		if err != nil {
			return nil, err
		}
		if layer == "" {
			continue
		}
		x, y, layer := c.transform(el, layer)
		next := c.label()
		ov := fmt.Sprintf("[%s][%s]overlay=x=%d:y=%d:format=auto:eof_action=repeat", prev, layer, x, y)
		if en := enableExpr(el.Timeline); en != "" {
			ov += ":enable=" + ffmpeg.FilterValue(en)
		}
		c.parts = append(c.parts, ov+"["+next+"]")
		prev = next
	}
	c.parts = append(c.parts, fmt.Sprintf("[%s]format=yuv420p[vout]", prev))
	c.out.Graph = strings.Join(c.parts, ";")
	return c.out, nil
}

// transform applies opacity, fades and rotation to a layer and returns the
// overlay position (rotation grows the layer; the center stays put).
func (c *compiler) transform(el *Element, layer string) (int, int, string) {
	var f []string
	if el.Opacity < 1 {
		f = append(f, "colorchannelmixer=aa="+num(el.Opacity))
	}
	if t := el.Timeline; t != nil {
		if t.FadeInMs > 0 {
			f = append(f, fmt.Sprintf("fade=t=in:st=%s:d=%s:alpha=1", secs(t.InMs), secs(t.FadeInMs)))
		}
		if t.FadeOutMs > 0 && t.OutMs > 0 {
			f = append(f, fmt.Sprintf("fade=t=out:st=%s:d=%s:alpha=1", secs(t.OutMs-t.FadeOutMs), secs(t.FadeOutMs)))
		}
	}
	x, y := el.X, el.Y
	if r := math.Mod(el.Rotation, 360); r != 0 {
		rad := r * math.Pi / 180
		w, h := math.Round(el.Width), math.Round(el.Height)
		rw := math.Ceil(math.Abs(w*math.Cos(rad)) + math.Abs(h*math.Sin(rad)))
		rh := math.Ceil(math.Abs(w*math.Sin(rad)) + math.Abs(h*math.Cos(rad)))
		rw, rh = rw+math.Mod(rw, 2), rh+math.Mod(rh, 2)
		f = append(f, fmt.Sprintf("rotate=a=%s:c=none:ow=%d:oh=%d", strconv.FormatFloat(rad, 'f', 6, 64), int(rw), int(rh)))
		x -= (rw - w) / 2
		y -= (rh - h) / 2
	}
	if len(f) == 0 {
		return int(math.Round(x)), int(math.Round(y)), layer
	}
	out := c.label()
	c.parts = append(c.parts, fmt.Sprintf("[%s]%s[%s]", layer, strings.Join(f, ","), out))
	return int(math.Round(x)), int(math.Round(y)), out
}

func enableExpr(t *Timeline) string {
	if t == nil || (t.InMs == 0 && t.OutMs == 0) {
		return ""
	}
	in := secs(t.InMs)
	if t.LoopMs > 0 {
		return fmt.Sprintf("gte(t,%s)*lt(mod(t-%s,%s),%s)", in, in, secs(t.LoopMs), secs(t.OutMs-t.InMs))
	}
	if t.OutMs == 0 {
		return fmt.Sprintf("gte(t,%s)", in)
	}
	return fmt.Sprintf("between(t,%s,%s)", in, secs(t.OutMs))
}

func secs(ms int64) string { return strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64) }

// layer builds an RGBA stream of exactly the element's size and returns its label.
func (c *compiler) layer(el *Element) (string, error) {
	w, h := int(math.Round(el.Width)), int(math.Round(el.Height))
	fw, fh := float64(w), float64(h)
	out := c.label()

	svgLayer := func(svg string) (string, error) {
		p, err := c.writeFile(el.ID+".svg", svg)
		if err != nil {
			return "", err
		}
		in := c.input(p, 2, true)
		return fmt.Sprintf("[%s]scale=%d:%d,format=rgba", in, w, h), nil
	}
	blank := fmt.Sprintf("color=c=black@0.0:s=%dx%d:r=%d,format=rgba", w, h, c.opt.FPS)

	var chain string
	switch el.Type {
	case TypeImage, TypeLogo, TypeWatermark:
		var p ImageProps
		_ = json.Unmarshal(el.Props, &p)
		a, err := c.opt.Asset(*el.AssetID)
		if err != nil {
			return "", err
		}
		in := c.input(a.Path, 2, true)
		chain = fmt.Sprintf("[%s]%s", in, fitFilter(p.Fit, w, h))
	case TypeBackground:
		if el.AssetID != nil && *el.AssetID != "" {
			a, err := c.opt.Asset(*el.AssetID)
			if err != nil {
				return "", err
			}
			chain = fmt.Sprintf("[%s]%s", c.input(a.Path, 2, true), fitFilter("cover", w, h))
			break
		}
		var p BackgroundProps
		_ = json.Unmarshal(el.Props, &p)
		var err error
		if chain, err = svgLayer(FillSVG(fw, fh, p.Color, p.Opacity, 0)); err != nil {
			return "", err
		}
	case TypeShape:
		var p ShapeProps
		_ = json.Unmarshal(el.Props, &p)
		var err error
		if chain, err = svgLayer(ShapeSVG(fw, fh, p)); err != nil {
			return "", err
		}
	case TypeFrame:
		var p FrameProps
		_ = json.Unmarshal(el.Props, &p)
		var err error
		if chain, err = svgLayer(FrameSVG(fw, fh, p)); err != nil {
			return "", err
		}
	case TypeText:
		var p TextProps
		_ = json.Unmarshal(el.Props, &p)
		dt, err := c.textDraw(el.ID, p.Text, &p.TextStyle, w, h, "", true)
		if err != nil {
			return "", err
		}
		chain = blank + "," + dt
	case TypeClock, TypeDate:
		var p ClockProps
		_ = json.Unmarshal(el.Props, &p)
		if p.Timezone == "" {
			p.Timezone = "UTC"
		}
		c.out.TZ = p.Timezone
		format := clockFormats[p.Format]
		if el.Type == TypeDate {
			format = dateFormats[p.Format]
		}
		dt, err := c.expandDraw(el.ID, "%{localtime:"+format+"}", &p.TextStyle, w, h, "")
		if err != nil {
			return "", err
		}
		chain = blank + "," + dt
	case TypeCountdown:
		var p CountdownProps
		_ = json.Unmarshal(el.Props, &p)
		target, _ := time.Parse(time.RFC3339, p.Target)
		remain := target.Sub(c.opt.Start).Seconds()
		if remain < 0 {
			remain = 0
		}
		r := fmt.Sprintf("(%s-t)", strconv.FormatFloat(remain, 'f', 3, 64))
		var text string
		if p.Format == "hh:mm:ss" {
			text = fmt.Sprintf("%%{eif:max(0,trunc(%s/3600)):d:2}:%%{eif:max(0,mod(trunc(%s/60),60)):d:2}:%%{eif:max(0,mod(trunc(%s),60)):d:2}", r, r, r)
		} else {
			text = fmt.Sprintf("%%{eif:max(0,trunc(%s/60)):d:2}:%%{eif:max(0,mod(trunc(%s),60)):d:2}", r, r)
		}
		end := strconv.FormatFloat(remain, 'f', 3, 64)
		dt, err := c.expandDraw(el.ID, text, &p.TextStyle, w, h, "lt(t,"+end+")")
		if err != nil {
			return "", err
		}
		chain = blank + "," + dt
		if p.FinishedText != "" {
			done, err := c.textDraw(el.ID+"-done", p.FinishedText, &p.TextStyle, w, h, "gte(t,"+end+")", false)
			if err != nil {
				return "", err
			}
			chain += "," + done
		}
	case TypeTicker, TypeScrollingText:
		var p TickerProps
		_ = json.Unmarshal(el.Props, &p)
		base := blank
		if el.Type == TypeTicker {
			var err error
			if base, err = svgLayer(FillSVG(fw, fh, p.BandColor, p.BandOpacity, 0)); err != nil {
				return "", err
			}
		}
		dt, err := c.scrollDraw(el.ID, p.Text, &p.TextStyle, p.Speed)
		if err != nil {
			return "", err
		}
		chain = base + "," + dt
	case TypeBanner:
		var p BannerProps
		_ = json.Unmarshal(el.Props, &p)
		base, err := svgLayer(FillSVG(fw, fh, p.BgColor, p.BgOpacity, p.Radius))
		if err != nil {
			return "", err
		}
		dt, err := c.textDraw(el.ID, p.Text, &p.TextStyle, w, h, "", true)
		if err != nil {
			return "", err
		}
		chain = base + "," + dt
	case TypeLowerThird:
		var p LowerThirdProps
		_ = json.Unmarshal(el.Props, &p)
		base, err := svgLayer(LowerThirdSVG(fw, fh, p))
		if err != nil {
			return "", err
		}
		pad := p.Padding + int(p.AccentWidth)
		innerW := w - pad - p.Padding
		titleH, subH := h, 0
		if p.Subtitle != "" {
			titleH = h * 58 / 100
			subH = h - titleH
		}
		title, err := c.boxDraw(el.ID+":title", p.Title, &p.TitleStyle, pad, 0, innerW, titleH, true)
		if err != nil {
			return "", err
		}
		chain = base + "," + title
		if p.Subtitle != "" {
			sub, err := c.boxDraw(el.ID+":subtitle", p.Subtitle, &p.SubtitleStyle, pad, titleH, innerW, subH, true)
			if err != nil {
				return "", err
			}
			chain += "," + sub
		}
	default:
		return "", fmt.Errorf("%w: unsupported element type %q", ErrInvalidScene, el.Type)
	}
	c.parts = append(c.parts, chain+"["+out+"]")
	return out, nil
}

func fitFilter(fit string, w, h int) string {
	switch fit {
	case "stretch":
		return fmt.Sprintf("scale=%d:%d,format=rgba", w, h)
	case "cover":
		return fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,format=rgba", w, h, w, h)
	default: // contain: keep aspect, transparent padding
		return fmt.Sprintf("format=rgba,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black@0", w, h, w, h)
	}
}

func color(c string, alpha float64) string {
	return "0x" + strings.TrimPrefix(c, "#") + "@" + num(alpha)
}

// styleOpts are the drawtext options shared by every text element.
func (c *compiler) styleOpts(st *TextStyle) ([]string, error) {
	font, ok := c.opt.Font(st.FontID)
	if !ok {
		return nil, fmt.Errorf("%w: font %s is no longer available", ErrInvalidScene, st.FontID)
	}
	c.addFile(font)
	o := []string{
		"fontfile=" + ffmpeg.FilterValue(font),
		"fontsize=" + strconv.Itoa(st.FontSize),
		"fontcolor=" + color(st.Color, 1),
	}
	if st.LineHeight > 0 {
		o = append(o, "line_spacing="+strconv.Itoa(int(math.Round(float64(st.FontSize)*(st.LineHeight-1)))))
	}
	if ol := st.Outline; ol != nil && ol.Width > 0 {
		o = append(o, "borderw="+strconv.Itoa(ol.Width), "bordercolor="+color(ol.Color, 1))
	}
	if sh := st.Shadow; sh != nil && (sh.X != 0 || sh.Y != 0) {
		o = append(o, "shadowx="+strconv.Itoa(sh.X), "shadowy="+strconv.Itoa(sh.Y), "shadowcolor="+color(sh.Color, 1))
	}
	return o, nil
}

func alignFlags(st *TextStyle) string {
	h := map[string]string{"": "C", "center": "C", "left": "L", "right": "R"}[st.Align]
	v := map[string]string{"": "M", "middle": "M", "top": "T", "bottom": "B"}[st.VAlign]
	return h + "+" + v
}

// textDraw draws literal text (no % expansion) aligned inside the whole layer.
func (c *compiler) textDraw(key, text string, st *TextStyle, w, h int, enable string, live bool) (string, error) {
	return c.boxDrawEnable(key, text, st, 0, 0, w, h, enable, live)
}

func (c *compiler) boxDraw(key, text string, st *TextStyle, x, y, w, h int, live bool) (string, error) {
	return c.boxDrawEnable(key, text, st, x, y, w, h, "", live)
}

func (c *compiler) boxDrawEnable(key, text string, st *TextStyle, x, y, w, h int, enable string, live bool) (string, error) {
	path, err := c.writeFile(safeName(key)+".txt", text)
	if err != nil {
		return "", err
	}
	if live {
		c.out.LiveText[key] = path
	}
	o, err := c.styleOpts(st)
	if err != nil {
		return "", err
	}
	o = append(o, "textfile="+ffmpeg.FilterValue(path), "expansion=none", "text_shaping=1",
		fmt.Sprintf("x=%d", x), fmt.Sprintf("y=%d", y), fmt.Sprintf("boxw=%d", max(w, 1)), fmt.Sprintf("boxh=%d", max(h, 1)),
		"text_align="+alignFlags(st))
	if live {
		o = append(o, "reload=1")
	}
	if b := st.Background; b != nil && b.Opacity > 0 {
		o = append(o, "box=1", "boxcolor="+color(b.Color, b.Opacity), "boxborderw="+strconv.Itoa(b.Padding))
	}
	if enable != "" {
		o = append(o, "enable="+ffmpeg.FilterValue(enable))
	}
	return "drawtext=" + strings.Join(o, ":"), nil
}

// expandDraw draws text with %{...} expansion (clocks, dates, countdowns).
// The expansion text is generated by the compiler, never by users.
func (c *compiler) expandDraw(key, text string, st *TextStyle, w, h int, enable string) (string, error) {
	path, err := c.writeFile(safeName(key)+".txt", text)
	if err != nil {
		return "", err
	}
	o, err := c.styleOpts(st)
	if err != nil {
		return "", err
	}
	o = append(o, "textfile="+ffmpeg.FilterValue(path), "expansion=normal",
		"x=0", "y=0", fmt.Sprintf("boxw=%d", w), fmt.Sprintf("boxh=%d", h), "text_align="+alignFlags(st))
	if b := st.Background; b != nil && b.Opacity > 0 {
		o = append(o, "box=1", "boxcolor="+color(b.Color, b.Opacity), "boxborderw="+strconv.Itoa(b.Padding))
	}
	if enable != "" {
		o = append(o, "enable="+ffmpeg.FilterValue(enable))
	}
	return "drawtext=" + strings.Join(o, ":"), nil
}

// scrollDraw moves text from the right edge to the left, looping.
func (c *compiler) scrollDraw(key, text string, st *TextStyle, speed int) (string, error) {
	path, err := c.writeFile(safeName(key)+".txt", strings.ReplaceAll(text, "\n", " "))
	if err != nil {
		return "", err
	}
	c.out.LiveText[key] = path
	o, err := c.styleOpts(st)
	if err != nil {
		return "", err
	}
	o = append(o, "textfile="+ffmpeg.FilterValue(path), "reload=1", "expansion=none", "text_shaping=1",
		"x="+ffmpeg.FilterValue(fmt.Sprintf("w-mod(t*%d,w+tw)", speed)), "y="+ffmpeg.FilterValue("(h-th)/2"))
	return "drawtext=" + strings.Join(o, ":"), nil
}

func safeName(key string) string {
	return strings.NewReplacer(":", "-", "/", "-", "\\", "-", "..", "-").Replace(key)
}
