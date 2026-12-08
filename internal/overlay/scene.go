// Package overlay defines Streamly's overlay scene format (what the Studio
// edits), validates it, and compiles it into an FFmpeg filter graph.
//
// The scene is the contract between the browser and FFmpeg. Everything in it
// is checked here before any of it reaches a filter graph; element types or
// options FFmpeg cannot reproduce are rejected, not silently dropped.
package overlay

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const SchemaVersion = 1

type ElementType string

const (
	TypeImage         ElementType = "image"
	TypeLogo          ElementType = "logo"
	TypeWatermark     ElementType = "watermark"
	TypeText          ElementType = "text"
	TypeBackground    ElementType = "background"
	TypeLowerThird    ElementType = "lower_third"
	TypeTicker        ElementType = "ticker"
	TypeScrollingText ElementType = "scrolling_text"
	TypeClock         ElementType = "clock"
	TypeDate          ElementType = "date"
	TypeCountdown     ElementType = "countdown"
	TypeShape         ElementType = "shape"
	TypeFrame         ElementType = "frame"
	TypeBanner        ElementType = "banner"
)

var AllTypes = []ElementType{TypeImage, TypeLogo, TypeWatermark, TypeText, TypeBackground, TypeLowerThird, TypeTicker,
	TypeScrollingText, TypeClock, TypeDate, TypeCountdown, TypeShape, TypeFrame, TypeBanner}

type Canvas struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Timeline struct {
	InMs      int64 `json:"in_ms"`
	OutMs     int64 `json:"out_ms"`  // 0 = until the end
	LoopMs    int64 `json:"loop_ms"` // 0 = no loop; otherwise repeat every LoopMs
	FadeInMs  int64 `json:"fade_in_ms"`
	FadeOutMs int64 `json:"fade_out_ms"`
}

type Element struct {
	ID       string          `json:"id"`
	Type     ElementType     `json:"type"`
	Name     string          `json:"name"`
	X        float64         `json:"x"`
	Y        float64         `json:"y"`
	Width    float64         `json:"width"`
	Height   float64         `json:"height"`
	Rotation float64         `json:"rotation"`
	Opacity  float64         `json:"opacity"`
	Visible  bool            `json:"visible"`
	Locked   bool            `json:"locked"`
	Z        int             `json:"z"`
	AssetID  *string         `json:"asset_id,omitempty"`
	Props    json.RawMessage `json:"props"`
	Timeline *Timeline       `json:"timeline,omitempty"`
}

type Scene struct {
	Version  int       `json:"version"`
	Canvas   Canvas    `json:"canvas"`
	Elements []Element `json:"elements"`
}

// ---- typed props

type TextStyle struct {
	FontID     string  `json:"font_id"`
	FontSize   int     `json:"font_size"`
	Color      string  `json:"color"`
	Align      string  `json:"align"`  // left | center | right
	VAlign     string  `json:"valign"` // top | middle | bottom
	LineHeight float64 `json:"line_height"`
	Background *struct {
		Color   string  `json:"color"`
		Opacity float64 `json:"opacity"`
		Padding int     `json:"padding"`
	} `json:"background,omitempty"`
	Outline *struct {
		Color string `json:"color"`
		Width int    `json:"width"`
	} `json:"outline,omitempty"`
	Shadow *struct {
		Color string `json:"color"`
		X     int    `json:"x"`
		Y     int    `json:"y"`
	} `json:"shadow,omitempty"`
	LetterSpacing float64 `json:"letter_spacing"`
}

type ImageProps struct {
	Fit string `json:"fit"` // contain | cover | stretch
}

type TextProps struct {
	TextStyle
	Text string `json:"text"`
}

type ClockProps struct {
	TextStyle
	Format   string `json:"format"`
	Timezone string `json:"timezone"`
}

type CountdownProps struct {
	TextStyle
	Target       string `json:"target"` // RFC 3339
	Format       string `json:"format"` // hh:mm:ss | mm:ss
	FinishedText string `json:"finished_text"`
}

type TickerProps struct {
	TextStyle
	Text        string  `json:"text"`
	Speed       int     `json:"speed"` // pixels per second
	BandColor   string  `json:"band_color"`
	BandOpacity float64 `json:"band_opacity"`
}

type ShapeProps struct {
	Shape       string  `json:"shape"` // rect | ellipse | line
	Fill        string  `json:"fill"`
	FillOpacity float64 `json:"fill_opacity"`
	Stroke      string  `json:"stroke"`
	StrokeWidth float64 `json:"stroke_width"`
	Radius      float64 `json:"radius"`
}

type FrameProps struct {
	Color  string  `json:"color"`
	Width  float64 `json:"width"`
	Radius float64 `json:"radius"`
}

type BackgroundProps struct {
	Color   string  `json:"color"`
	Opacity float64 `json:"opacity"`
}

type LowerThirdProps struct {
	Title         string    `json:"title"`
	Subtitle      string    `json:"subtitle"`
	TitleStyle    TextStyle `json:"title_style"`
	SubtitleStyle TextStyle `json:"subtitle_style"`
	BarColor      string    `json:"bar_color"`
	BarOpacity    float64   `json:"bar_opacity"`
	AccentColor   string    `json:"accent_color"`
	AccentWidth   float64   `json:"accent_width"`
	Padding       int       `json:"padding"`
}

type BannerProps struct {
	TextStyle
	Text      string  `json:"text"`
	BgColor   string  `json:"bg_color"`
	BgOpacity float64 `json:"bg_opacity"`
	Radius    float64 `json:"radius"`
}

// ---- validation

var (
	ErrInvalidScene = errors.New("invalid overlay")
	hexColor        = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	clockFormats    = map[string]string{"HH:mm:ss": `%H\:%M\:%S`, "HH:mm": `%H\:%M`, "hh:mm a": `%I\:%M %p`, "hh:mm:ss a": `%I\:%M\:%S %p`}
	dateFormats     = map[string]string{"YYYY-MM-DD": "%Y-%m-%d", "DD/MM/YYYY": "%d/%m/%Y", "MM/DD/YYYY": "%m/%d/%Y", "D MMM YYYY": "%e %b %Y", "dddd, D MMMM": "%A, %e %B"}
)

const (
	maxElements = 40
	maxTextLen  = 2000
)

func invalid(el *Element, format string, args ...any) error {
	where := "overlay"
	if el != nil {
		where = fmt.Sprintf("%q", el.Name)
		if el.Name == "" {
			where = string(el.Type)
		}
	}
	return fmt.Errorf("%w: %s: %s", ErrInvalidScene, where, fmt.Sprintf(format, args...))
}

// AssetChecker reports whether an asset id refers to a ready image.
type AssetChecker func(id string) error

// FontChecker reports whether a font id is registered and which scripts
// ("latin", "arabic") it covers. FFmpeg's drawtext has no per-character
// font fallback, so text a font cannot draw would show as empty boxes.
type FontChecker func(id string) (scripts []string, ok bool)

// Validate checks the whole scene. It never mutates it.
func Validate(s *Scene, assets AssetChecker, fonts FontChecker) error {
	if s.Version != SchemaVersion {
		return invalid(nil, "unsupported version %d", s.Version)
	}
	c := s.Canvas
	if c.Width < 320 || c.Width > 3840 || c.Height < 180 || c.Height > 2160 || c.Width%2 != 0 || c.Height%2 != 0 {
		return invalid(nil, "canvas must be even and between 320x180 and 3840x2160")
	}
	if len(s.Elements) > maxElements {
		return invalid(nil, "at most %d elements", maxElements)
	}
	ids := map[string]bool{}
	tz := ""
	for i := range s.Elements {
		el := &s.Elements[i]
		if el.ID == "" || len(el.ID) > 64 || ids[el.ID] {
			return invalid(el, "each element needs a unique id")
		}
		ids[el.ID] = true
		if len(el.Name) > 120 {
			return invalid(el, "name is too long")
		}
		if el.Width < 2 || el.Height < 2 || el.Width > 4096 || el.Height > 4096 {
			return invalid(el, "size must be between 2 and 4096 pixels")
		}
		cw, ch := float64(c.Width), float64(c.Height)
		if el.X < -cw || el.X > 2*cw || el.Y < -ch || el.Y > 2*ch {
			return invalid(el, "position is too far outside the canvas")
		}
		if el.Opacity < 0 || el.Opacity > 1 {
			return invalid(el, "opacity must be between 0 and 1")
		}
		if el.Rotation < -360 || el.Rotation > 360 {
			return invalid(el, "rotation must be between -360 and 360 degrees")
		}
		if err := validateTimeline(el); err != nil {
			return err
		}
		elTZ, err := validateProps(el, assets, fonts)
		if err != nil {
			return err
		}
		if elTZ != "" {
			if tz != "" && tz != elTZ {
				return invalid(el, "all clocks and dates in one overlay must use the same time zone")
			}
			tz = elTZ
		}
	}
	return nil
}

func validateTimeline(el *Element) error {
	t := el.Timeline
	if t == nil {
		return nil
	}
	const day = 24 * 3600 * 1000
	if t.InMs < 0 || t.InMs > day || t.OutMs < 0 || t.OutMs > day || t.LoopMs < 0 || t.LoopMs > day {
		return invalid(el, "timeline values must be between 0 and 24 hours")
	}
	if t.OutMs != 0 && t.OutMs <= t.InMs {
		return invalid(el, "the element must disappear after it appears")
	}
	if t.FadeInMs < 0 || t.FadeOutMs < 0 || t.FadeInMs > 10000 || t.FadeOutMs > 10000 {
		return invalid(el, "fades must be between 0 and 10 seconds")
	}
	if t.LoopMs > 0 {
		if t.OutMs == 0 {
			return invalid(el, "a looping element needs an end time")
		}
		if t.LoopMs < t.OutMs-t.InMs {
			return invalid(el, "the loop must be at least as long as the element is shown")
		}
		if t.FadeInMs > 0 || t.FadeOutMs > 0 {
			return invalid(el, "fades aren't available on looping elements")
		}
	}
	if t.FadeOutMs > 0 && t.OutMs == 0 {
		return invalid(el, "a fade-out needs an end time")
	}
	return nil
}

func decode(el *Element, v any) error {
	if len(el.Props) == 0 {
		return invalid(el, "missing properties")
	}
	if err := json.Unmarshal(el.Props, v); err != nil {
		return invalid(el, "properties are malformed")
	}
	return nil
}

func checkColor(el *Element, field, c string) error {
	if !hexColor.MatchString(c) {
		return invalid(el, "%s must be a #RRGGBB color", field)
	}
	return nil
}

func checkUnit(el *Element, field string, v float64) error {
	if v < 0 || v > 1 {
		return invalid(el, "%s must be between 0 and 1", field)
	}
	return nil
}

func checkText(el *Element, field, s string, required bool) error {
	if required && strings.TrimSpace(s) == "" {
		return invalid(el, "%s is empty", field)
	}
	if len(s) > maxTextLen {
		return invalid(el, "%s is longer than %d characters", field, maxTextLen)
	}
	if strings.ContainsRune(s, 0) {
		return invalid(el, "%s contains invalid characters", field)
	}
	return nil
}

func hasScript(scripts []string, s string) bool {
	for _, x := range scripts {
		if x == s {
			return true
		}
	}
	return false
}

// checkCoverage rejects text with Arabic or Latin letters the font lacks.
func checkCoverage(el *Element, text string, st *TextStyle, fonts FontChecker) error {
	scripts, _ := fonts(st.FontID)
	arabic, latin := false, false
	for _, r := range text {
		switch {
		case r >= 0x0600 && r <= 0x06FF, r >= 0x0750 && r <= 0x077F, r >= 0xFB50 && r <= 0xFDFF, r >= 0xFE70 && r <= 0xFEFF:
			arabic = true
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
			latin = true
		}
	}
	if arabic && !hasScript(scripts, "arabic") {
		return invalid(el, "the chosen font has no Arabic letters; pick a font marked Arabic (DejaVu Sans covers both)")
	}
	if latin && !hasScript(scripts, "latin") {
		return invalid(el, "the chosen font has no Latin letters; pick a font marked Latin (DejaVu Sans covers both)")
	}
	return nil
}

func checkStyle(el *Element, st *TextStyle, fonts FontChecker) error {
	if _, ok := fonts(st.FontID); st.FontID == "" || !ok {
		return invalid(el, "choose a font that exists on this server")
	}
	if st.FontSize < 6 || st.FontSize > 400 {
		return invalid(el, "font size must be between 6 and 400")
	}
	if err := checkColor(el, "text color", st.Color); err != nil {
		return err
	}
	switch st.Align {
	case "", "left", "center", "right":
	default:
		return invalid(el, "unknown alignment %q", st.Align)
	}
	switch st.VAlign {
	case "", "top", "middle", "bottom":
	default:
		return invalid(el, "unknown vertical alignment %q", st.VAlign)
	}
	if st.LineHeight != 0 && (st.LineHeight < 0.8 || st.LineHeight > 3) {
		return invalid(el, "line height must be between 0.8 and 3")
	}
	if st.LetterSpacing != 0 {
		return invalid(el, "letter spacing isn't supported by FFmpeg's text renderer; set it to 0")
	}
	if b := st.Background; b != nil {
		if err := checkColor(el, "background color", b.Color); err != nil {
			return err
		}
		if err := checkUnit(el, "background opacity", b.Opacity); err != nil {
			return err
		}
		if b.Padding < 0 || b.Padding > 200 {
			return invalid(el, "background padding must be between 0 and 200")
		}
	}
	if o := st.Outline; o != nil {
		if err := checkColor(el, "outline color", o.Color); err != nil {
			return err
		}
		if o.Width < 0 || o.Width > 20 {
			return invalid(el, "outline width must be between 0 and 20")
		}
	}
	if sh := st.Shadow; sh != nil {
		if err := checkColor(el, "shadow color", sh.Color); err != nil {
			return err
		}
		if sh.X < -50 || sh.X > 50 || sh.Y < -50 || sh.Y > 50 {
			return invalid(el, "shadow offset must be between -50 and 50")
		}
	}
	return nil
}

// validateProps returns the element's time zone (clocks and dates only).
func validateProps(el *Element, assets AssetChecker, fonts FontChecker) (string, error) {
	needsAsset := el.Type == TypeImage || el.Type == TypeLogo || el.Type == TypeWatermark
	if el.Type == TypeBackground && el.AssetID != nil && *el.AssetID != "" {
		needsAsset = true
	}
	if needsAsset {
		if el.AssetID == nil || *el.AssetID == "" {
			return "", invalid(el, "choose an image")
		}
		if err := assets(*el.AssetID); err != nil {
			return "", invalid(el, "%s", err.Error())
		}
	}
	switch el.Type {
	case TypeImage, TypeLogo, TypeWatermark:
		var p ImageProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		switch p.Fit {
		case "", "contain", "cover", "stretch":
		default:
			return "", invalid(el, "unknown fit %q", p.Fit)
		}
	case TypeText:
		var p TextProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if err := checkText(el, "text", p.Text, true); err != nil {
			return "", err
		}
		if err := checkStyle(el, &p.TextStyle, fonts); err != nil {
			return "", err
		}
		return "", checkCoverage(el, p.Text, &p.TextStyle, fonts)
	case TypeClock, TypeDate:
		var p ClockProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		formats := clockFormats
		if el.Type == TypeDate {
			formats = dateFormats
		}
		if _, ok := formats[p.Format]; !ok {
			return "", invalid(el, "unknown format %q", p.Format)
		}
		if p.Timezone == "" {
			p.Timezone = "UTC"
		}
		if _, err := time.LoadLocation(p.Timezone); err != nil || strings.ContainsAny(p.Timezone, " \t\n") {
			return "", invalid(el, "unknown time zone %q", p.Timezone)
		}
		return p.Timezone, checkStyle(el, &p.TextStyle, fonts)
	case TypeCountdown:
		var p CountdownProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if _, err := time.Parse(time.RFC3339, p.Target); err != nil {
			return "", invalid(el, "the countdown needs a target date and time")
		}
		if p.Format != "hh:mm:ss" && p.Format != "mm:ss" {
			return "", invalid(el, "unknown format %q", p.Format)
		}
		if err := checkText(el, "finished text", p.FinishedText, false); err != nil {
			return "", err
		}
		if err := checkStyle(el, &p.TextStyle, fonts); err != nil {
			return "", err
		}
		return "", checkCoverage(el, p.FinishedText, &p.TextStyle, fonts)
	case TypeTicker, TypeScrollingText:
		var p TickerProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if err := checkText(el, "text", p.Text, true); err != nil {
			return "", err
		}
		if p.Speed < 10 || p.Speed > 1000 {
			return "", invalid(el, "speed must be between 10 and 1000 pixels per second")
		}
		if el.Type == TypeTicker {
			if err := checkColor(el, "band color", p.BandColor); err != nil {
				return "", err
			}
			if err := checkUnit(el, "band opacity", p.BandOpacity); err != nil {
				return "", err
			}
		}
		if err := checkStyle(el, &p.TextStyle, fonts); err != nil {
			return "", err
		}
		return "", checkCoverage(el, p.Text, &p.TextStyle, fonts)
	case TypeShape:
		var p ShapeProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if p.Shape != "rect" && p.Shape != "ellipse" && p.Shape != "line" {
			return "", invalid(el, "unknown shape %q", p.Shape)
		}
		if p.Fill != "" {
			if err := checkColor(el, "fill", p.Fill); err != nil {
				return "", err
			}
		}
		if p.Stroke != "" {
			if err := checkColor(el, "stroke", p.Stroke); err != nil {
				return "", err
			}
		}
		if err := checkUnit(el, "fill opacity", p.FillOpacity); err != nil {
			return "", err
		}
		if p.StrokeWidth < 0 || p.StrokeWidth > 200 || p.Radius < 0 || p.Radius > 2000 {
			return "", invalid(el, "stroke width or radius out of range")
		}
	case TypeFrame:
		var p FrameProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if err := checkColor(el, "color", p.Color); err != nil {
			return "", err
		}
		if p.Width <= 0 || p.Width > 200 || p.Radius < 0 || p.Radius > 2000 {
			return "", invalid(el, "frame width or radius out of range")
		}
	case TypeBackground:
		if el.AssetID != nil && *el.AssetID != "" {
			return "", nil
		}
		var p BackgroundProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if err := checkColor(el, "color", p.Color); err != nil {
			return "", err
		}
		return "", checkUnit(el, "opacity", p.Opacity)
	case TypeLowerThird:
		var p LowerThirdProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if err := checkText(el, "title", p.Title, true); err != nil {
			return "", err
		}
		if err := checkText(el, "subtitle", p.Subtitle, false); err != nil {
			return "", err
		}
		if err := checkStyle(el, &p.TitleStyle, fonts); err != nil {
			return "", err
		}
		if err := checkCoverage(el, p.Title, &p.TitleStyle, fonts); err != nil {
			return "", err
		}
		if p.Subtitle != "" {
			if err := checkStyle(el, &p.SubtitleStyle, fonts); err != nil {
				return "", err
			}
			if err := checkCoverage(el, p.Subtitle, &p.SubtitleStyle, fonts); err != nil {
				return "", err
			}
		}
		for f, c := range map[string]string{"bar color": p.BarColor, "accent color": p.AccentColor} {
			if err := checkColor(el, f, c); err != nil {
				return "", err
			}
		}
		if err := checkUnit(el, "bar opacity", p.BarOpacity); err != nil {
			return "", err
		}
		if p.AccentWidth < 0 || p.AccentWidth > 100 || p.Padding < 0 || p.Padding > 200 {
			return "", invalid(el, "accent width or padding out of range")
		}
	case TypeBanner:
		var p BannerProps
		if err := decode(el, &p); err != nil {
			return "", err
		}
		if err := checkText(el, "text", p.Text, true); err != nil {
			return "", err
		}
		if err := checkColor(el, "background color", p.BgColor); err != nil {
			return "", err
		}
		if err := checkUnit(el, "background opacity", p.BgOpacity); err != nil {
			return "", err
		}
		if p.Radius < 0 || p.Radius > 2000 {
			return "", invalid(el, "radius out of range")
		}
		if err := checkStyle(el, &p.TextStyle, fonts); err != nil {
			return "", err
		}
		return "", checkCoverage(el, p.Text, &p.TextStyle, fonts)
	default:
		return "", invalid(el, "unknown element type %q", el.Type)
	}
	return "", nil
}
