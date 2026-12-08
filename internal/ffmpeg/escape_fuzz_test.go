package ffmpeg

import (
	"strings"
	"testing"
)

// unescapeLevel undoes one FFmpeg escaping level: backslash takes the next
// byte literally. It also reports whether any of the structural bytes
// appeared unescaped.
func unescapeLevel(s, structural string) (string, bool) {
	var b strings.Builder
	leak := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			continue
		}
		if strings.IndexByte(structural, c) >= 0 {
			leak = true
		}
		b.WriteByte(c)
	}
	return b.String(), leak
}

// FuzzFilterValue checks that an escaped value can never break out of its
// option (no bare ':' ',' ';' '[' ']' or quote) and decodes back to itself.
func FuzzFilterValue(f *testing.F) {
	for _, s := range []string{"", "a:b", `x\`, "[out];[in]", "it's", `\\:,;[]'`, "text='a'"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		graph := FilterValue(v)
		opt, leak := unescapeLevel(graph, ",;[]'")
		if leak {
			t.Fatalf("graph-level structural byte leaked: %q -> %q", v, graph)
		}
		got, leak := unescapeLevel(opt, ":'")
		if leak {
			t.Fatalf("option-level structural byte leaked: %q -> %q", v, opt)
		}
		if got != v {
			t.Fatalf("round trip: %q -> %q -> %q", v, graph, got)
		}
	})
}
