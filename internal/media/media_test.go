package media

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateSVG(t *testing.T) {
	ok := []string{
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#fff"/></svg>`,
		`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><defs><linearGradient id="g"><stop offset="0"/></linearGradient></defs><rect fill="url(#g)" width="1" height="1"/><use href="#g"/></svg>`,
	}
	for _, s := range ok {
		assert.NoError(t, ValidateSVG([]byte(s)), s)
	}
	bad := map[string]string{
		"script":          `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"onload":          `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`,
		"foreignObject":   `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><div/></foreignObject></svg>`,
		"external image":  `<svg xmlns="http://www.w3.org/2000/svg"><image href="http://evil/x.png"/></svg>`,
		"external use":    `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="http://evil/x.svg#a"/></svg>`,
		"external url":    `<svg xmlns="http://www.w3.org/2000/svg"><rect style="fill:url(http://evil/a)"/></svg>`,
		"entity":          `<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg>&x;</svg>`,
		"javascript href": `<svg xmlns="http://www.w3.org/2000/svg"><a href="javascript:alert(1)"/></svg>`,
		"css import":      `<svg xmlns="http://www.w3.org/2000/svg"><style>@import url(http://evil);</style></svg>`,
		"not svg root":    `<html><svg/></html>`,
		"malformed":       `<svg><rect></svg>`,
	}
	for name, s := range bad {
		assert.ErrorIs(t, ValidateSVG([]byte(s)), ErrUnsafeSVG, name)
	}
}

func TestSniff(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	k, mime, ext := Sniff(png)
	assert.Equal(t, KindImage, k)
	assert.Equal(t, "image/png", mime)
	assert.Equal(t, ".png", ext)

	k, mime, _ = Sniff([]byte("  <?xml version='1.0'?>\n<svg xmlns='http://www.w3.org/2000/svg'/>"))
	assert.Equal(t, KindImage, k)
	assert.Equal(t, "image/svg+xml", mime)

	k, _, _ = Sniff([]byte("OTTO\x00\x0b"))
	assert.Equal(t, KindFont, k)

	k, _, _ = Sniff([]byte("<html><script>"))
	assert.Equal(t, KindUnknown, k, "HTML must never be accepted as an image")
	k, _, _ = Sniff([]byte("\x00\x00\x00\x18ftypisom"))
	assert.Equal(t, KindUnknown, k, "videos are confirmed by ffprobe, not sniffing")
}
