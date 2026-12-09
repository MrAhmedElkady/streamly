// Package m3u parses IPTV channel playlists (extended M3U):
//
//	#EXTM3U
//	#EXTINF:-1 tvg-id="x" tvg-logo="https://…/logo.png" group-title="News",Channel name
//	#EXTVLCOPT:http-user-agent=VLC/3.0
//	#EXTVLCOPT:http-referrer=https://example.com/
//	https://example.com/live/channel.m3u8
//
// It also reads the Kodi form `URL|User-Agent=…&Referer=…`, #EXTGRP group
// lines, and relative URLs (resolved against the playlist's own URL).
package m3u

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"unicode"
)

// Channel is one playable entry.
type Channel struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Group     string `json:"group,omitempty"`
	Logo      string `json:"logo,omitempty"`
	TvgID     string `json:"tvg_id,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	Referer   string `json:"referer,omitempty"`
}

// MaxChannels caps one playlist; big IPTV lists have tens of thousands.
const MaxChannels = 20000

var (
	// ErrSingleStream means the text is one HLS stream (a media or master
	// playlist), not a channel list: add it as a source directly.
	ErrSingleStream = errors.New("this is a single HLS stream, not a channel list: add its URL as an HLS source")
	ErrEmpty        = errors.New("no channels found: the file is empty or is not an M3U playlist")
)

// errTooMany stops Parse at MaxChannels.
var errTooMany = fmt.Errorf("the playlist has more than %d channels", MaxChannels)

// Parse reads a playlist. base, when not nil, resolves relative entries.
// Entries that are not http(s), rtmp(s) or srt URLs are skipped.
func Parse(r io.Reader, base *url.URL) ([]Channel, error) {
	var out []Channel
	err := Scan(r, base, func(ch Channel) error {
		out = append(out, ch)
		if len(out) > MaxChannels {
			return errTooMany
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Scan reads a playlist of any size and calls fn for each channel as it is
// read; an error from fn stops the scan and is returned. It returns ErrEmpty
// when no channel was found.
func Scan(r io.Reader, base *url.URL, fn func(Channel) error) error {
	lr := newLineReader(r)

	var (
		count   int
		pending Channel // info gathered from #-lines for the next URL
		lineNo  int
	)
	for lr.next() {
		lineNo++
		line := strings.TrimSpace(lr.text())
		if lineNo == 1 {
			line = strings.TrimPrefix(line, "\ufeff") // UTF-8 BOM
		}
		if line == "" {
			continue
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "#EXT-X-STREAM-INF"), strings.HasPrefix(upper, "#EXT-X-TARGETDURATION"),
			strings.HasPrefix(upper, "#EXT-X-MEDIA-SEQUENCE"):
			return ErrSingleStream
		case strings.HasPrefix(upper, "#EXTINF:"):
			info := parseExtinf(line[len("#EXTINF:"):])
			// #EXTGRP / #EXTVLCOPT may come before #EXTINF: keep what they set.
			info.Group = cmp.Or(info.Group, pending.Group)
			info.UserAgent = cmp.Or(info.UserAgent, pending.UserAgent)
			info.Referer = cmp.Or(info.Referer, pending.Referer)
			pending = info
		case strings.HasPrefix(upper, "#EXTGRP:"):
			if pending.Group == "" {
				pending.Group = strings.TrimSpace(line[len("#EXTGRP:"):])
			}
		case strings.HasPrefix(upper, "#EXTVLCOPT:"):
			k, v, _ := strings.Cut(line[len("#EXTVLCOPT:"):], "=")
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "http-user-agent":
				pending.UserAgent = strings.TrimSpace(v)
			case "http-referrer", "http-referer":
				pending.Referer = strings.TrimSpace(v)
			}
		case strings.HasPrefix(line, "#"):
			// #EXTM3U and other directives
		default:
			ch := pending
			pending = Channel{}
			raw, opts, _ := strings.Cut(line, "|")
			u, err := resolve(strings.TrimSpace(raw), base)
			if err != nil {
				continue
			}
			ch.URL = u
			applyKodiOptions(&ch, opts)
			if ch.Name == "" {
				ch.Name = nameFromURL(u)
			}
			ch.Name = clean(ch.Name, 120)
			ch.Group = clean(ch.Group, 80)
			count++
			if err := fn(ch); err != nil {
				return err
			}
		}
	}
	if err := lr.err; err != nil {
		return fmt.Errorf("read playlist: %w", err)
	}
	if count == 0 {
		return ErrEmpty
	}
	return nil
}

// parseExtinf reads `-1 key="value" key=value,Display name`.
func parseExtinf(s string) Channel {
	var ch Channel
	attrs, name := splitTitle(s)
	ch.Name = strings.TrimSpace(name)
	for k, v := range parseAttrs(attrs) {
		switch k {
		case "tvg-logo", "logo":
			ch.Logo = v
		case "group-title":
			ch.Group = v
		case "tvg-id":
			ch.TvgID = v
		case "tvg-name":
			if ch.Name == "" {
				ch.Name = v
			}
		case "user-agent", "http-user-agent":
			ch.UserAgent = v
		case "referer", "referrer", "http-referrer":
			ch.Referer = v
		}
	}
	if !strings.HasPrefix(ch.Logo, "http://") && !strings.HasPrefix(ch.Logo, "https://") {
		ch.Logo = ""
	}
	return ch
}

// splitTitle splits at the first comma outside quotes: attributes may hold
// commas (group-title="News, Sports").
func splitTitle(s string) (attrs, title string) {
	inQuote := false
	for i, r := range s {
		switch r {
		case '"':
			inQuote = !inQuote
		case ',':
			if !inQuote {
				return s[:i], s[i+1:]
			}
		}
	}
	return s, ""
}

func parseAttrs(s string) map[string]string {
	out := map[string]string{}
	i := 0
	for i < len(s) {
		for i < len(s) && s[i] == ' ' {
			i++
		}
		start := i
		for i < len(s) && s[i] != '=' && s[i] != ' ' {
			i++
		}
		key := strings.ToLower(s[start:i])
		if i >= len(s) || s[i] != '=' {
			continue // a bare token such as the duration "-1"
		}
		i++ // '='
		var val string
		if i < len(s) && s[i] == '"' {
			end := strings.IndexByte(s[i+1:], '"')
			if end < 0 {
				val, i = s[i+1:], len(s)
			} else {
				val, i = s[i+1:i+1+end], i+2+end
			}
		} else {
			start = i
			for i < len(s) && s[i] != ' ' {
				i++
			}
			val = s[start:i]
		}
		if key != "" {
			out[key] = strings.TrimSpace(val)
		}
	}
	return out
}

func applyKodiOptions(ch *Channel, opts string) {
	if opts == "" {
		return
	}
	for _, kv := range strings.Split(opts, "&") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if dv, err := url.QueryUnescape(v); err == nil {
			v = dv
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "user-agent":
			ch.UserAgent = v
		case "referer", "referrer":
			ch.Referer = v
		}
	}
}

func resolve(raw string, base *url.URL) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if !u.IsAbs() {
		if base == nil {
			return "", errors.New("relative URL without a base")
		}
		u = base.ResolveReference(u)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "rtmp", "rtmps", "srt":
	default:
		return "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("URL has no host")
	}
	return u.String(), nil
}

func nameFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	p := strings.Trim(u.Path, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return u.Host
	}
	return u.Host + "/" + p
}

// clean drops control characters and limits the length (in runes).
func clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

// maxLine is the longest line kept; longer ones (junk, embedded images) are
// skipped instead of failing the whole playlist.
const maxLine = 64 * 1024

// lineReader yields lines of any length, skipping over-long ones.
type lineReader struct {
	r    *bufio.Reader
	line []byte
	err  error
}

func newLineReader(r io.Reader) *lineReader {
	return &lineReader{r: bufio.NewReaderSize(r, 256*1024)}
}

func (l *lineReader) next() bool {
	l.line = l.line[:0]
	tooLong := false
	for {
		chunk, err := l.r.ReadSlice('\n')
		if !tooLong {
			if len(l.line)+len(chunk) > maxLine {
				tooLong = true
				l.line = l.line[:0]
			} else {
				l.line = append(l.line, chunk...)
			}
		}
		switch {
		case err == nil:
			if tooLong {
				tooLong = false
				continue // drop it, read the next line
			}
			return true
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return len(l.line) > 0 && !tooLong
		default:
			l.err = err
			return false
		}
	}
}

func (l *lineReader) text() string { return string(l.line) }
