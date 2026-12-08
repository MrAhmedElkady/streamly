// Package hls picks one variant from an HLS master playlist.
//
// Given a master playlist, FFmpeg's HLS demuxer may download several variants
// at once (for example the 1080p video and the audio of the 576p variant), so a
// 720p broadcast pulls two full streams and decodes 1080p only to scale it
// down. On a slow link that starves the input (speed 0.02x), and RTMP servers
// such as Telegram's close the connection ("End of file"). Streamly therefore
// resolves the master playlist itself and hands FFmpeg the one variant that
// matches the output.
package hls

import (
	"bufio"
	"net/url"
	"strconv"
	"strings"
)

type variant struct {
	uri       string
	height    int
	bandwidth int
}

// PickVariant returns the URL of the variant to use for an output of
// maxHeight lines (0 = no limit): the tallest variant not taller than
// maxHeight, or the shortest one when all are taller. Ties go to the higher
// bandwidth. ok is false when the text is not a master playlist, or when its
// audio lives in separate renditions (a video variant alone would be silent);
// then the caller should keep the original URL.
func PickVariant(playlist string, base *url.URL, maxHeight int) (pick string, ok bool) {
	var (
		variants []variant
		pending  *variant
	)
	sc := bufio.NewScanner(strings.NewReader(playlist))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXT-X-MEDIA:"):
			a := attributes(line[len("#EXT-X-MEDIA:"):])
			if strings.EqualFold(a["TYPE"], "AUDIO") && a["URI"] != "" {
				return "", false
			}
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			a := attributes(line[len("#EXT-X-STREAM-INF:"):])
			v := variant{}
			v.bandwidth, _ = strconv.Atoi(a["BANDWIDTH"])
			if _, h, found := strings.Cut(a["RESOLUTION"], "x"); found {
				v.height, _ = strconv.Atoi(h)
			}
			pending = &v
		case strings.HasPrefix(line, "#"):
		default:
			if pending != nil {
				pending.uri = line
				variants = append(variants, *pending)
				pending = nil
			}
		}
	}
	if len(variants) == 0 {
		return "", false
	}

	best := -1
	better := func(i int) bool {
		if best < 0 {
			return true
		}
		a, b := variants[i], variants[best]
		aFits, bFits := maxHeight == 0 || a.height <= maxHeight, maxHeight == 0 || b.height <= maxHeight
		switch {
		case aFits != bFits:
			return aFits
		case a.height != b.height && aFits:
			return a.height > b.height // tallest that fits
		case a.height != b.height:
			return a.height < b.height // none fit: the shortest
		default:
			return a.bandwidth > b.bandwidth
		}
	}
	for i := range variants {
		if better(i) {
			best = i
		}
	}
	u, err := url.Parse(variants[best].uri)
	if err != nil {
		return "", false
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	return u.String(), true
}

// attributes parses an HLS attribute list: KEY=value,KEY="quoted, value".
func attributes(s string) map[string]string {
	out := map[string]string{}
	for len(s) > 0 {
		k, rest, found := strings.Cut(s, "=")
		if !found {
			break
		}
		k = strings.ToUpper(strings.TrimSpace(k))
		var v string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				v, s = rest[1:], ""
			} else {
				v, s = rest[1:1+end], rest[2+end:]
			}
			s = strings.TrimPrefix(s, ",")
		} else {
			v, s, _ = strings.Cut(rest, ",")
		}
		out[k] = v
	}
	return out
}
