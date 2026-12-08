package media

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"
)

// FuzzValidateSVG re-checks every accepted document with a second, simpler
// pass: no event handlers, no external references, no CSS that could load
// anything, regardless of how the first pass reached its verdict.
func FuzzValidateSVG(f *testing.F) {
	for _, s := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>`,
		`<svg><use href="#a"/></svg>`,
		`<svg><style>.a{fill:url(#g)}</style></svg>`,
		`<svg><rect style="fill:url(http://x)"/></svg>`,
		`<svg><a href="http://x"/></svg>`,
		`<?xml version="1.0"?><svg onload="x"/>`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if ValidateSVG(data) != nil {
			return
		}
		dec := xml.NewDecoder(bytes.NewReader(data))
		dec.Strict = true
		for {
			tok, err := dec.Token()
			if err != nil {
				return
			}
			switch e := tok.(type) {
			case xml.StartElement:
				for _, a := range e.Attr {
					n, v := strings.ToLower(a.Name.Local), strings.ToLower(a.Value)
					if strings.HasPrefix(n, "on") {
						t.Fatalf("accepted event handler %q", a.Name.Local)
					}
					if n == "href" && !strings.HasPrefix(strings.TrimSpace(v), "#") {
						t.Fatalf("accepted external href %q", a.Value)
					}
					assertSafeCSS(t, v)
				}
			case xml.CharData:
				assertSafeCSS(t, strings.ToLower(string(e)))
			}
		}
	})
}

func assertSafeCSS(t *testing.T, v string) {
	t.Helper()
	if strings.Contains(v, `\`) && strings.ContainsAny(v, "({:") {
		t.Fatalf("accepted CSS escape sequence %q", v)
	}
	for _, part := range strings.Split(v, "url(")[1:] {
		if !strings.HasPrefix(strings.Trim(strings.TrimSpace(part), `'"`), "#") {
			t.Fatalf("accepted external url() %q", v)
		}
	}
}

// FuzzSniff only needs to never panic and never return a kind without a MIME.
func FuzzSniff(f *testing.F) {
	f.Add([]byte("\x89PNG\r\n\x1a\n"))
	f.Add([]byte("<svg"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, head []byte) {
		kind, mime, _ := Sniff(head)
		if kind != "" && mime == "" {
			t.Fatalf("kind %q without MIME", kind)
		}
	})
}
