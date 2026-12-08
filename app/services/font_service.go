package services

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"streamly/app/facades"
	"streamly/app/models"
)

// Font is a font available to overlays. The browser loads the same file
// (via /api/v1/fonts/{id}/file) so the Studio preview matches FFmpeg.
type Font struct {
	ID      string   `json:"id"`
	Family  string   `json:"family"`
	Style   string   `json:"style"`
	Source  string   `json:"source"`  // system | upload
	Scripts []string `json:"scripts"` // latin, arabic (from fontconfig language coverage)
	path    string
}

// scriptsFromLangs maps fontconfig language coverage to the scripts the
// Studio cares about.
func scriptsFromLangs(langs string) []string {
	set := map[string]bool{}
	for _, l := range strings.Split(langs, "|") {
		switch l {
		case "en":
			set["latin"] = true
		case "ar":
			set["arabic"] = true
		}
	}
	out := []string{}
	for _, s := range []string{"latin", "arabic"} {
		if set[s] {
			out = append(out, s)
		}
	}
	return out
}

var (
	assetScriptsMu sync.Mutex
	assetScripts   = map[string][]string{}
)

func fileScripts(path string) []string {
	assetScriptsMu.Lock()
	defer assetScriptsMu.Unlock()
	if s, ok := assetScripts[path]; ok {
		return s
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "fc-query", "--format", "%{lang}", path).Output()
	s := scriptsFromLangs(strings.TrimSpace(string(out)))
	assetScripts[path] = s
	return s
}

var (
	systemFontsOnce sync.Once
	systemFonts     []Font
)

// scanSystemFonts lists TrueType/OpenType fonts known to fontconfig.
func scanSystemFonts() []Font {
	systemFontsOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "fc-list", "--format", "%{family[0]}\t%{style[0]}\t%{file}\t%{lang}\n", ":scalable=true").Output()
		if err != nil {
			return
		}
		seen := map[string]bool{}
		for _, line := range strings.Split(string(out), "\n") {
			parts := strings.SplitN(line, "\t", 4)
			if len(parts) != 4 {
				continue
			}
			family, style, file := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
			lower := strings.ToLower(file)
			if !(strings.HasSuffix(lower, ".ttf") || strings.HasSuffix(lower, ".otf")) || strings.Contains(strings.ToLower(family), "emoji") {
				continue
			}
			key := family + "|" + style
			if seen[key] {
				continue
			}
			seen[key] = true
			sum := sha1.Sum([]byte(file))
			systemFonts = append(systemFonts, Font{ID: "sys-" + hex.EncodeToString(sum[:6]), Family: family, Style: style,
				Source: "system", Scripts: scriptsFromLangs(parts[3]), path: file})
		}
		sort.Slice(systemFonts, func(i, j int) bool {
			if systemFonts[i].Family != systemFonts[j].Family {
				return systemFonts[i].Family < systemFonts[j].Family
			}
			return systemFonts[i].Style < systemFonts[j].Style
		})
	})
	return systemFonts
}

// Fonts returns uploaded fonts first, then system fonts.
func Fonts() []Font {
	var assets []models.MediaAsset
	_ = facades.Orm().Query().Where("kind", "font").Where("deleted_at IS NULL").Order("name").Find(&assets)
	out := make([]Font, 0, len(assets)+len(systemFonts))
	m := Media()
	for _, a := range assets {
		path := m.Abs(a.StoragePath)
		out = append(out, Font{ID: "asset-" + a.ID, Family: a.Name, Style: "Regular", Source: "upload", Scripts: fileScripts(path), path: path})
	}
	return append(out, scanSystemFonts()...)
}

// FontPath resolves a font id to a file. Only registered fonts resolve, so
// a font id can never point FFmpeg at an arbitrary file.
func FontPath(id string) (string, bool) {
	for _, f := range Fonts() {
		if f.ID == id {
			return f.path, true
		}
	}
	return "", false
}

// DefaultFontID picks a font that covers Latin and Arabic when available.
func DefaultFontID() string {
	prefs := []string{"DejaVu Sans|Book", "Noto Sans|Regular", "Liberation Sans|Regular"}
	fonts := scanSystemFonts()
	for _, p := range prefs {
		for _, f := range fonts {
			if f.Family+"|"+f.Style == p {
				return f.ID
			}
		}
	}
	if len(fonts) > 0 {
		return fonts[0].ID
	}
	return ""
}

// FontScripts reports which scripts a registered font covers.
func FontScripts(id string) ([]string, bool) {
	for _, f := range Fonts() {
		if f.ID == id {
			return f.Scripts, true
		}
	}
	return nil, false
}
