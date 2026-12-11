package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Capabilities describes what an FFmpeg installation can actually do on this
// machine. Hardware encoders are listed only if a trial encode succeeds:
// being compiled in does not mean a GPU is present.
type Capabilities struct {
	FFmpegPath     string          `json:"ffmpeg_path"`
	FFprobePath    string          `json:"ffprobe_path"`
	Version        string          `json:"version"`
	FFprobeVersion string          `json:"ffprobe_version"`
	Encoders       []string        `json:"encoders"`       // usable video/audio encoders we care about
	Protocols      map[string]bool `json:"protocols"`      // input+output protocols
	Filters        map[string]bool `json:"filters"`        // filters we depend on
	Muxers         map[string]bool `json:"muxers"`         // muxers we depend on
	HardwareTried  map[string]bool `json:"hardware_tried"` // hw encoder -> trial result
	Hwaccels       []string        `json:"hwaccels"`       // -hwaccels FFmpeg was built with
	HWDecoders     []string        `json:"hw_decoders"`    // hwaccels that decoded a trial clip here
	GPUs           []GPUInfo       `json:"gpus,omitempty"` // cards this machine has
	DetectedAt     time.Time       `json:"detected_at"`
}

func (c *Capabilities) HasEncoder(name string) bool {
	for _, e := range c.Encoders {
		if e == name {
			return true
		}
	}
	return false
}

// AtLeast reports whether FFmpeg's major version is at least major. Git
// builds ("N-…") and versions it cannot read count as new.
func (c *Capabilities) AtLeast(major int) bool {
	v := strings.TrimPrefix(c.Version, "n")
	end := strings.IndexFunc(v, func(r rune) bool { return r < '0' || r > '9' })
	if end == 0 {
		return true
	}
	if end > 0 {
		v = v[:end]
	}
	n, err := strconv.Atoi(v)
	return err != nil || n >= major
}

func (c *Capabilities) SupportsRTMPS() bool { return c.Protocols["rtmps"] && c.Protocols["tls"] }

// Encoders Streamly knows how to drive.
var (
	softwareEncoders = []string{"libx264", "libx265", "aac", "libfdk_aac", "libopus"}
	hardwareEncoders = []string{"h264_nvenc", "hevc_nvenc", "h264_qsv", "hevc_qsv", "h264_vaapi", "hevc_vaapi", "h264_amf", "hevc_amf"}
	wantedFilters    = []string{"drawtext", "overlay", "scale", "pad", "fps", "colorchannelmixer", "rotate", "loudnorm", "split", "format"}
	wantedMuxers     = []string{"flv", "mpegts", "tee", "hls"}
)

var (
	versionRe    = regexp.MustCompile(`version (\S+)`)
	filterLineRe = regexp.MustCompile(`(?m)^ [T.][S.][C.] (\S+)\s`)
)

// parseFilterList reads `ffmpeg -filters` lines like " T.C overlay  VV->V ...".
func parseFilterList(out []byte) map[string]bool {
	names := map[string]bool{}
	for _, m := range filterLineRe.FindAllSubmatch(out, -1) {
		names[string(m[1])] = true
	}
	return names
}

// Detect inspects the binaries. Paths may be names resolved through PATH.
func Detect(ctx context.Context, r Runner, ffmpegPath, ffprobePath string) (*Capabilities, error) {
	var err error
	if ffmpegPath, err = exec.LookPath(ffmpegPath); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, ffmpegPath)
	}
	if ffprobePath, err = exec.LookPath(ffprobePath); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, ffprobePath)
	}
	caps := &Capabilities{
		FFmpegPath: ffmpegPath, FFprobePath: ffprobePath,
		Protocols: map[string]bool{}, Filters: map[string]bool{}, Muxers: map[string]bool{},
		HardwareTried: map[string]bool{}, DetectedAt: time.Now().UTC(),
	}

	run := func(bin string, args ...string) ([]byte, error) {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		out, _, err := r.Run(cctx, nil, bin, args...)
		return out, err
	}

	out, err := run(ffmpegPath, "-hide_banner", "-version")
	if err != nil {
		return nil, fmt.Errorf("ffmpeg -version: %w", err)
	}
	caps.Version = firstMatch(versionRe, out)
	if out, err = run(ffprobePath, "-hide_banner", "-version"); err == nil {
		caps.FFprobeVersion = firstMatch(versionRe, out)
	}

	if out, err = run(ffmpegPath, "-hide_banner", "-encoders"); err == nil {
		listed := parseCodecList(out)
		for _, e := range softwareEncoders {
			if listed[e] {
				caps.Encoders = append(caps.Encoders, e)
			}
		}
		for _, e := range hardwareEncoders {
			if !listed[e] {
				continue
			}
			ok := trialEncode(ctx, r, ffmpegPath, e)
			caps.HardwareTried[e] = ok
			if ok {
				caps.Encoders = append(caps.Encoders, e)
			}
		}
	}
	if out, err = run(ffmpegPath, "-hide_banner", "-hwaccels"); err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.Contains(l, ":") {
				caps.Hwaccels = append(caps.Hwaccels, l)
			}
		}
	}
	caps.GPUs = DetectGPUs(ctx)
	caps.HWDecoders = trialDecoders(ctx, r, ffmpegPath, caps.Hwaccels)
	if out, err = run(ffmpegPath, "-hide_banner", "-protocols"); err == nil {
		for _, p := range strings.Fields(string(out)) {
			caps.Protocols[p] = true
		}
		delete(caps.Protocols, "Supported")
		delete(caps.Protocols, "file")
		caps.Protocols["file"] = true
	}
	if out, err = run(ffmpegPath, "-hide_banner", "-filters"); err == nil {
		listed := parseFilterList(out)
		for _, f := range wantedFilters {
			caps.Filters[f] = listed[f]
		}
	}
	if out, err = run(ffmpegPath, "-hide_banner", "-muxers"); err == nil {
		listed := parseNameColumn(out, 1)
		for _, m := range wantedMuxers {
			caps.Muxers[m] = listed[m]
		}
	}
	sort.Strings(caps.Encoders)
	return caps, nil
}

func trialEncode(ctx context.Context, r Runner, ffmpegPath, encoder string) bool {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=256x144:r=25:d=0.2"}
	if strings.HasSuffix(encoder, "_vaapi") {
		args = append(args, "-vaapi_device", "/dev/dri/renderD128", "-vf", "format=nv12,hwupload")
	}
	args = append(args, "-frames:v", "2", "-c:v", encoder, "-f", "null", "-")
	_, _, err := r.Run(cctx, nil, ffmpegPath, args...)
	return err == nil
}

// trialDecoders decodes a short H.264 clip with each GPU decoder FFmpeg has,
// keeping the ones that work on this machine.
func trialDecoders(ctx context.Context, r Runner, ffmpegPath string, built []string) []string {
	var want []string
	for _, h := range []string{"cuda", "qsv", "vaapi"} {
		if slices.Contains(built, h) {
			want = append(want, h)
		}
	}
	if len(want) == 0 {
		return nil
	}
	dir, err := os.MkdirTemp("", "streamly-hwdec-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	clip := filepath.Join(dir, "clip.mp4")
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, _, err = r.Run(cctx, nil, ffmpegPath, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25",
		"-t", "0.4", "-c:v", "libx264", "-pix_fmt", "yuv420p", clip)
	cancel()
	if err != nil {
		return nil
	}
	var ok []string
	for _, h := range want {
		args := []string{"-hide_banner", "-loglevel", "error", "-hwaccel", h}
		if h == "vaapi" {
			args = append(args, "-hwaccel_device", DefaultVAAPIDevice)
		}
		// -hwaccel_flags +... isn't enough: FFmpeg silently falls back to the
		// CPU, so require the decoder to report the hardware frames.
		args = append(args, "-hwaccel_output_format", h, "-i", clip, "-f", "null", "-")
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		_, _, err := r.Run(cctx, nil, ffmpegPath, args...)
		cancel()
		if err == nil {
			ok = append(ok, h)
		}
	}
	return ok
}

// parseCodecList reads `ffmpeg -encoders` lines like " V....D libx264  desc".
func parseCodecList(out []byte) map[string]bool {
	return parseNameColumn(out, 1)
}

// parseNameColumn returns the set of tokens found at field index col on lines
// after the "--" / "------" separator that FFmpeg list commands print.
func parseNameColumn(out []byte, col int) map[string]bool {
	names := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	started := false
	for sc.Scan() {
		line := sc.Text()
		if !started {
			if strings.HasPrefix(strings.TrimSpace(line), "--") || strings.HasPrefix(strings.TrimSpace(line), "------") {
				started = true
			}
			continue
		}
		f := strings.Fields(line)
		if len(f) > col {
			names[f[col]] = true
		}
	}
	return names
}

func firstMatch(re *regexp.Regexp, b []byte) string {
	m := re.FindSubmatch(b)
	if len(m) < 2 {
		return ""
	}
	return string(m[1])
}
