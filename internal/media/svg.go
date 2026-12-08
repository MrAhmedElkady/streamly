// Package media handles uploaded media: content sniffing, SVG validation and
// content addressing.
package media

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

var ErrUnsafeSVG = errors.New("SVG contains content that isn't allowed")

// Elements and attributes an uploaded SVG may use. Anything else (scripts,
// foreignObject, external images, event handlers, external references) makes
// the upload fail: SVGs are rejected, never "cleaned", so what is stored is
// exactly what was checked.
var allowedSVGElements = map[string]bool{
	"svg": true, "g": true, "path": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "text": true, "tspan": true, "textPath": true, "defs": true, "symbol": true,
	"use": true, "linearGradient": true, "radialGradient": true, "stop": true, "clipPath": true, "mask": true,
	"pattern": true, "title": true, "desc": true, "metadata": true, "style": true,
	"filter": true, "feGaussianBlur": true, "feOffset": true, "feBlend": true, "feColorMatrix": true,
	"feComposite": true, "feFlood": true, "feMerge": true, "feMergeNode": true, "feDropShadow": true,
	// editor metadata namespaces (Inkscape, Sodipodi, RDF) are tolerated
	"namedview": true, "RDF": true, "Work": true, "format": true, "type": true,
}

// ValidateSVG returns nil if the document only uses allowed constructs.
func ValidateSVG(data []byte) error {
	if len(data) > 5<<20 {
		return fmt.Errorf("%w: larger than 5 MB", ErrUnsafeSVG)
	}
	lower := bytes.ToLower(data)
	for _, bad := range [][]byte{[]byte("<!doctype"), []byte("<!entity"), []byte("javascript:"), []byte("<script"), []byte("<foreignobject")} {
		if bytes.Contains(lower, bad) {
			return fmt.Errorf("%w: %s", ErrUnsafeSVG, strings.Trim(string(bad), "<!:"))
		}
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	sawRoot := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: not well-formed XML", ErrUnsafeSVG)
		}
		switch t := tok.(type) {
		case xml.ProcInst:
			if t.Target != "xml" {
				return fmt.Errorf("%w: processing instruction %q", ErrUnsafeSVG, t.Target)
			}
		case xml.Directive:
			return fmt.Errorf("%w: XML directive", ErrUnsafeSVG)
		case xml.StartElement:
			name := t.Name.Local
			if !sawRoot {
				if name != "svg" {
					return fmt.Errorf("%w: root element must be <svg>", ErrUnsafeSVG)
				}
				sawRoot = true
			}
			if !allowedSVGElements[name] {
				return fmt.Errorf("%w: <%s> element", ErrUnsafeSVG, name)
			}
			for _, a := range t.Attr {
				if err := checkSVGAttr(a); err != nil {
					return err
				}
			}
		case xml.CharData:
			// <style> contents and text: the same CSS rules as attributes.
			if err := checkCSS(strings.ToLower(string(t))); err != nil {
				return err
			}
		}
	}
	if !sawRoot {
		return fmt.Errorf("%w: no <svg> element", ErrUnsafeSVG)
	}
	return nil
}

func checkSVGAttr(a xml.Attr) error {
	name := strings.ToLower(a.Name.Local)
	val := strings.TrimSpace(strings.ToLower(a.Value))
	if strings.HasPrefix(name, "on") {
		return fmt.Errorf("%w: event handler %q", ErrUnsafeSVG, a.Name.Local)
	}
	if name == "href" && !strings.HasPrefix(val, "#") {
		return fmt.Errorf("%w: external reference", ErrUnsafeSVG)
	}
	return checkCSS(val)
}

// checkCSS rejects anything in a (lower-cased) value that could make the
// renderer load a resource: url() other than a #fragment, @import,
// expression(), and CSS backslash escapes, which can spell those keywords
// without matching them literally (u\72l( is url().
func checkCSS(val string) error {
	if strings.Contains(val, `\`) && strings.ContainsAny(val, "({:") {
		return fmt.Errorf("%w: CSS escape sequence", ErrUnsafeSVG)
	}
	for _, part := range strings.Split(val, "url(")[1:] {
		ref := strings.Trim(strings.TrimSpace(part), `'"`)
		if !strings.HasPrefix(ref, "#") {
			return fmt.Errorf("%w: external url()", ErrUnsafeSVG)
		}
	}
	if strings.Contains(val, "expression(") || strings.Contains(val, "@import") {
		return fmt.Errorf("%w: unsafe style", ErrUnsafeSVG)
	}
	return nil
}

// LooksLikeSVG reports whether the start of a file is an SVG document.
func LooksLikeSVG(head []byte) bool {
	h := bytes.ToLower(bytes.TrimSpace(head))
	h = bytes.TrimPrefix(h, []byte("\xef\xbb\xbf"))
	if bytes.HasPrefix(h, []byte("<svg")) {
		return true
	}
	return bytes.HasPrefix(h, []byte("<?xml")) && bytes.Contains(h, []byte("<svg"))
}
