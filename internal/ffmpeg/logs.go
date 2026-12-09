package ffmpeg

import (
	"regexp"
	"strings"
)

type LogLevel string

const (
	LevelError   LogLevel = "error"
	LevelWarning LogLevel = "warning"
	LevelInfo    LogLevel = "info"
	LevelDebug   LogLevel = "debug"
)

type LogCategory string

const (
	CatInput     LogCategory = "input"
	CatOutput    LogCategory = "output"
	CatReconnect LogCategory = "reconnect"
	CatEncoder   LogCategory = "encoder"
	CatGeneral   LogCategory = "general"
)

// LogLine is a classified, redacted stderr line.
type LogLine struct {
	Level    LogLevel    `json:"level"`
	Category LogCategory `json:"category"`
	Message  string      `json:"message"`
}

var (
	levelPrefixRe = regexp.MustCompile(`^\s*(\[[^\]]+\]\s*)*\[(fatal|panic|error|warning|info|verbose|debug|trace)\]\s*`)
	componentRe   = regexp.MustCompile(`\[(\w+) @ 0x[0-9a-f]+\]`)
	userinfoRe    = regexp.MustCompile(`(\w+://)[^/@\s:]+:[^/@\s]+@`)
	// Query-string secrets some platforms use (?key=..., ?token=..., ?sig=...).
	querySecretRe = regexp.MustCompile(`(?i)([?&](key|token|sig|signature|auth|secret|password|pass)=)[^&\s'"]+`)
)

// Classifier turns raw stderr lines into LogLines and removes secrets.
type Classifier struct {
	secrets []string
}

// NewClassifier redacts every given secret (stream keys, full destination
// URLs with keys) wherever it appears in a line.
func NewClassifier(secrets ...string) *Classifier {
	c := &Classifier{}
	for _, s := range secrets {
		if len(s) >= 4 {
			c.secrets = append(c.secrets, s)
		}
	}
	return c
}

func (c *Classifier) Redact(s string) string {
	for _, secret := range c.secrets {
		s = strings.ReplaceAll(s, secret, "****")
	}
	s = userinfoRe.ReplaceAllString(s, "${1}****:****@")
	s = querySecretRe.ReplaceAllString(s, "${1}****")
	return s
}

func (c *Classifier) Classify(raw string) LogLine {
	line := strings.TrimRight(raw, "\r\n")
	level := LevelInfo
	if m := levelPrefixRe.FindStringSubmatch(line); m != nil {
		switch m[2] {
		case "fatal", "panic", "error":
			level = LevelError
		case "warning":
			level = LevelWarning
		case "verbose", "debug", "trace":
			level = LevelDebug
		}
		line = line[len(m[0]):]
		// keep a component tag like "[hls @ 0x..]" from before the level prefix
		if comp := componentRe.FindStringSubmatch(m[0]); comp != nil {
			line = "[" + comp[1] + "] " + line
		}
	}
	line = componentRe.ReplaceAllString(line, "[$1]")
	line = c.Redact(line)
	if hint := HTTPHint(line); hint != "" {
		line += " — " + hint
	}

	lower := strings.ToLower(line)
	cat := CatGeneral
	switch {
	case strings.Contains(lower, "reconnect"):
		cat = CatReconnect
	case strings.HasPrefix(lower, "[hls]"), strings.HasPrefix(lower, "[http"), strings.HasPrefix(lower, "[tcp]"),
		strings.Contains(lower, "input #"), strings.Contains(lower, "server returned"):
		cat = CatInput
	case strings.HasPrefix(lower, "[flv]"), strings.HasPrefix(lower, "[rtmp"), strings.HasPrefix(lower, "[tee]"),
		strings.Contains(lower, "output #"), strings.Contains(lower, "broken pipe"):
		cat = CatOutput
	case strings.HasPrefix(lower, "[libx26"), strings.Contains(lower, "nvenc"), strings.HasPrefix(lower, "[aac]"):
		cat = CatEncoder
	}
	// Per-segment chatter from HLS/HTTP inputs: useful in the file, noise in the live view.
	if level == LevelInfo && ((strings.Contains(lower, "opening '") && strings.HasSuffix(lower, "for reading")) ||
		strings.HasPrefix(lower, "[hls] skip (")) {
		level = LevelDebug
	}
	// FFmpeg reports some fatal conditions at info level.
	if level == LevelInfo && (strings.Contains(lower, "conversion failed") || strings.Contains(lower, "error opening") ||
		strings.Contains(lower, "connection refused") || strings.Contains(lower, "i/o error")) {
		level = LevelError
	}
	return LogLine{Level: level, Category: cat, Message: line}
}

// HTTPHint explains HTTP errors that FFmpeg reports only as a number.
// IPTV panels answer 458 (or 456/429) when the account's connection limit
// is reached: another player or broadcast is using it.
func HTTPHint(line string) string {
	switch {
	case strings.Contains(line, "HTTP error 458"), strings.Contains(line, "HTTP error 456"):
		return "the IPTV server refused: this account's connections are all in use (another player, app or broadcast is using it)"
	case strings.Contains(line, "HTTP error 429"):
		return "the server refused: too many requests or connections"
	case strings.Contains(line, "Server returned 403"):
		return "the server refused access (expired account, blocked IP or User-Agent)"
	}
	return ""
}
