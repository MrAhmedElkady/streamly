package media

import (
	"bytes"
	"net/http"
)

// Kind is the broad class of an upload, decided from its content.
type Kind string

const (
	KindImage   Kind = "image"
	KindVideo   Kind = "video"
	KindAudio   Kind = "audio"
	KindFont    Kind = "font"
	KindUnknown Kind = ""
)

// Sniff classifies a file from its first bytes. Video and audio containers
// need ffprobe for certainty; Sniff returns KindUnknown for them and the
// caller probes. The extension is never trusted.
func Sniff(head []byte) (Kind, string, string) {
	switch {
	case LooksLikeSVG(head):
		return KindImage, "image/svg+xml", ".svg"
	case bytes.HasPrefix(head, []byte{0x00, 0x01, 0x00, 0x00}) || bytes.HasPrefix(head, []byte("true")):
		return KindFont, "font/ttf", ".ttf"
	case bytes.HasPrefix(head, []byte("OTTO")):
		return KindFont, "font/otf", ".otf"
	}
	switch ct := http.DetectContentType(head); ct {
	case "image/png":
		return KindImage, ct, ".png"
	case "image/jpeg":
		return KindImage, ct, ".jpg"
	case "image/webp":
		return KindImage, ct, ".webp"
	case "image/gif":
		return KindImage, ct, ".gif"
	}
	return KindUnknown, "", ""
}
