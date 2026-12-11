package ffmpeg

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type InputType string

const (
	InputHLS  InputType = "hls"
	InputRTMP InputType = "rtmp"
	InputSRT  InputType = "srt"
	InputFile InputType = "file"
	// InputConcat plays a concat list file (playlist of local files).
	InputConcat InputType = "concat"
	// InputRelay reads MPEG-TS from stdin: a source relay that opened the
	// real source once and feeds every encoder using it (URL is ignored).
	InputRelay InputType = "relay"
)

// Shareable reports whether a source of this type can be opened once and
// shared by several encoders (network inputs; files keep their own offset).
func (t InputType) Shareable() bool {
	return t == InputHLS || t == InputRTMP || t == InputSRT
}

// InputSpec describes the source. URL must already be validated (scheme,
// SSRF policy) by the caller; this package only checks it is well-formed.
type InputSpec struct {
	Type          InputType
	URL           string // file path for InputFile
	Loop          bool   // files only
	StartOffset   time.Duration
	Timeout       time.Duration // read/write timeout for network inputs
	Reconnect     bool          // HTTP-level reconnects for HLS
	HasAudio      bool          // from probe; when false a silent track is generated
	HasVideo      bool
	ForceRealtime bool   // -re; default on for files
	UserAgent     string // HTTP inputs: User-Agent header
	Referer       string // HTTP inputs: Referer header
	// HWAccel decodes on the GPU ("cuda", "qsv", "vaapi"); frames come back to
	// system memory, so overlays and scaling work unchanged. Empty = CPU.
	HWAccel  string `json:"hwaccel,omitempty"`
	HWDevice string `json:"hwdevice,omitempty"` // vaapi: /dev/dri/renderD128
	// Playlist: an http(s) input that is an HLS playlist, not a plain stream
	// (MPEG-TS, FLV…). HLS-only options are passed only then; FFmpeg refuses
	// to open a plain stream given them ("Option live_start_index not found").
	Playlist bool
}

type OutputFormat string

const (
	FormatFLV    OutputFormat = "flv"
	FormatMPEGTS OutputFormat = "mpegts"
)

type OutputSpec struct {
	ID     string // destination id, used in tee/logging
	URL    string // rtmp(s)://… or "pipe:1"
	Format OutputFormat
}

type Strategy string

const (
	// StrategySingle writes one output.
	StrategySingle Strategy = "single"
	// StrategyTee encodes once and writes all outputs via the tee muxer with
	// onfail=ignore, so one failing destination does not stop the others.
	StrategyTee Strategy = "tee"
)

// PipelineSpec is everything needed to build one encoder process.
type PipelineSpec struct {
	Input    InputSpec
	Profile  EncodingProfile
	Outputs  []OutputSpec
	Strategy Strategy
	// FilterComplex, when set, must read [0:v] and write [vout]; it is built
	// by internal/overlay from a validated scene, never from user strings.
	FilterComplex string
	// ExtraInputs are additional inputs (overlay images), appended after the
	// main input and the optional silent-audio input.
	ExtraInputs []ExtraInput
	// ProgressFD is the file descriptor for -progress (3 when ExtraFiles[0]).
	ProgressFD int
	// VAAPIDevice is the render node for *_vaapi encoders (default
	// /dev/dri/renderD128); GPUIndex picks the NVIDIA GPU for *_nvenc.
	VAAPIDevice string `json:"vaapi_device,omitempty"`
	GPUIndex    int    `json:"gpu_index,omitempty"`
	// Snapshot, when set, is a JPEG the run rewrites once a second with a
	// small frame of the source (before overlays): the Studio shows it when
	// the source can't be opened a second time (IPTV accounts allow one
	// connection). Ignored when video is copied (it would cost a decode).
	Snapshot string
}

type ExtraInput struct {
	Path      string
	Loop      bool // -loop 1 for still images
	Framerate int  // input frame rate for looped images (0 = FFmpeg default)
	// Live re-reads the file on every frame, paced at real time, so
	// replacing it (atomically) changes the picture on air within ~2 s.
	Live bool `json:"live,omitempty"`
}

// InputPlaceholder is how a filter graph refers to ExtraInputs[i]; BuildArgs
// replaces it with the real input index (which depends on whether a silent
// audio input is added).
func InputPlaceholder(i int) string { return fmt.Sprintf("%%EXTRA%d%%", i) }

var allowedOutputSchemes = map[string]bool{"rtmp": true, "rtmps": true, "srt": true}

// BuildArgs returns the argument list for ffmpeg (without the binary name).
func BuildArgs(spec PipelineSpec) ([]string, error) {
	if err := spec.Profile.Validate(); err != nil {
		return nil, err
	}
	if len(spec.Outputs) == 0 {
		return nil, fmt.Errorf("%w: at least one output is required", ErrInvalidSpec)
	}
	if spec.Strategy == "" {
		spec.Strategy = StrategySingle
		if len(spec.Outputs) > 1 {
			spec.Strategy = StrategyTee
		}
	}
	if spec.Strategy == StrategySingle && len(spec.Outputs) != 1 {
		return nil, fmt.Errorf("%w: single strategy takes exactly one output", ErrInvalidSpec)
	}
	for _, o := range spec.Outputs {
		if err := validateOutput(o, spec.Strategy); err != nil {
			return nil, err
		}
	}

	args := []string{"-hide_banner", "-nostdin", "-loglevel", "level+info", "-nostats"}
	if spec.ProgressFD > 0 {
		args = append(args, "-progress", "pipe:"+strconv.Itoa(spec.ProgressFD), "-stats_period", "1")
	}

	vaapi := strings.HasSuffix(spec.Profile.Video.Encoder, "_vaapi")
	if vaapi {
		dev := spec.VAAPIDevice
		if dev == "" {
			dev = DefaultVAAPIDevice
		}
		if !validDevice(dev) {
			return nil, fmt.Errorf("%w: invalid VAAPI device", ErrInvalidSpec)
		}
		args = append(args, "-vaapi_device", dev)
	}
	in, err := inputArgs(spec.Input)
	if err != nil {
		return nil, err
	}
	args = append(args, in...)

	silentAudioIndex := -1
	if !spec.Input.HasAudio && spec.Profile.Audio.Encoder != "copy" {
		silentAudioIndex = 1
		args = append(args, "-f", "lavfi", "-i", "anullsrc=channel_layout=stereo:sample_rate=44100")
	}
	firstExtra := 1
	if silentAudioIndex >= 0 {
		firstExtra = 2
	}
	for _, ex := range spec.ExtraInputs {
		if !strings.HasPrefix(ex.Path, "/") || strings.ContainsAny(ex.Path, "\x00\n|") {
			return nil, fmt.Errorf("%w: invalid extra input path", ErrInvalidSpec)
		}
		args = append(args, "-protocol_whitelist", "file")
		if ex.Live {
			// The image2 demuxer opens the file for every frame (the png_pipe
			// demuxer FFmpeg would pick reads it once); -re keeps it from
			// reading seconds ahead, which would delay changes.
			args = append(args, "-re", "-thread_queue_size", "4", "-f", "image2")
		}
		if ex.Loop {
			args = append(args, "-loop", "1")
		}
		if ex.Framerate > 0 {
			args = append(args, "-framerate", strconv.Itoa(ex.Framerate))
		}
		args = append(args, "-i", ex.Path)
	}

	// Video
	v := spec.Profile.Video
	if spec.FilterComplex != "" {
		if v.Encoder == "copy" {
			return nil, fmt.Errorf("%w: overlays need video re-encoding, not copy", ErrInvalidSpec)
		}
		graph := spec.FilterComplex
		for i := range spec.ExtraInputs {
			graph = strings.ReplaceAll(graph, InputPlaceholder(i), strconv.Itoa(firstExtra+i))
		}
		if strings.Contains(graph, "%EXTRA") {
			return nil, fmt.Errorf("%w: filter graph references a missing input", ErrInvalidSpec)
		}
		sf := scaleFilter(v)
		if vaapi {
			sf = joinFilters(sf, vaapiUpload)
		}
		if sf != "" {
			graph += ";[vout]" + sf + "[vfinal]"
			args = append(args, "-filter_complex", graph, "-map", "[vfinal]")
		} else {
			args = append(args, "-filter_complex", graph, "-map", "[vout]")
		}
	} else {
		args = append(args, "-map", "0:v:0?")
		sf := scaleFilter(v)
		if vaapi {
			sf = joinFilters(sf, vaapiUpload)
		}
		if sf != "" && v.Encoder != "copy" {
			args = append(args, "-vf", sf)
		}
	}

	// Audio
	if silentAudioIndex >= 0 {
		args = append(args, "-map", strconv.Itoa(silentAudioIndex)+":a:0")
	} else {
		args = append(args, "-map", "0:a:0?")
	}

	args = append(args, videoCodecArgs(v)...)
	if strings.HasSuffix(v.Encoder, "_nvenc") && spec.GPUIndex > 0 {
		args = append(args, "-gpu", strconv.Itoa(spec.GPUIndex))
	}
	args = append(args, audioCodecArgs(spec.Profile.Audio)...)
	if silentAudioIndex >= 0 {
		args = append(args, "-shortest")
	}

	switch spec.Strategy {
	case StrategySingle:
		o := spec.Outputs[0]
		args = append(args, "-f", string(o.Format))
		if o.Format == FormatFLV {
			args = append(args, "-flvflags", "no_duration_filesize")
		}
		args = append(args, o.URL)
	case StrategyTee:
		slaves := make([]string, 0, len(spec.Outputs))
		for _, o := range spec.Outputs {
			opts := "f=" + string(o.Format) + ":onfail=ignore"
			if o.Format == FormatFLV {
				opts += ":flvflags=no_duration_filesize"
			}
			slaves = append(slaves, "["+opts+"]"+o.URL)
		}
		args = append(args, "-f", "tee", strings.Join(slaves, "|"))
	default:
		return nil, fmt.Errorf("%w: unknown strategy %q", ErrInvalidSpec, spec.Strategy)
	}
	if spec.Snapshot != "" && v.Encoder != "copy" {
		if !strings.HasPrefix(spec.Snapshot, "/") || strings.ContainsAny(spec.Snapshot, "\x00\n|%") {
			return nil, fmt.Errorf("%w: invalid snapshot path", ErrInvalidSpec)
		}
		args = append(args, "-map", "0:v:0",
			"-vf", "fps=1,scale=640:360:force_original_aspect_ratio=decrease,pad=640:360:(ow-iw)/2:(oh-ih)/2,setsar=1",
			"-an", "-c:v", "mjpeg", "-q:v", "6", "-f", "image2", "-update", "1", "-atomic_writing", "1", spec.Snapshot)
	}
	return args, nil
}

func inputArgs(in InputSpec) ([]string, error) {
	timeout := in.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	rw := strconv.FormatInt(timeout.Microseconds(), 10)
	var args []string

	switch in.Type {
	case InputHLS:
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("%w: HLS input must be an http(s) URL", ErrInvalidSpec)
		}
		args = append(args, "-protocol_whitelist", "http,https,tcp,tls,crypto,hls,httpproxy,data")
		if in.Reconnect {
			args = append(args, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_on_network_error", "1", "-reconnect_delay_max", "5")
		}
		args = append(args, HTTPHeaderArgs(in.UserAgent, in.Referer)...)
		args = append(args, "-rw_timeout", rw)
		if in.Playlist {
			args = append(args, "-live_start_index", "-3")
		}
	case InputRTMP:
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "rtmp" && u.Scheme != "rtmps") || u.Host == "" {
			return nil, fmt.Errorf("%w: RTMP input must be an rtmp(s) URL", ErrInvalidSpec)
		}
		args = append(args, "-protocol_whitelist", "rtmp,rtmps,tcp,tls", "-rw_timeout", rw)
	case InputSRT:
		u, err := url.Parse(in.URL)
		if err != nil || u.Scheme != "srt" || u.Host == "" {
			return nil, fmt.Errorf("%w: SRT input must be an srt URL", ErrInvalidSpec)
		}
		args = append(args, "-protocol_whitelist", "srt,udp", "-rw_timeout", rw)
	case InputFile:
		// Only absolute paths inside Streamly storage reach here; anything that
		// FFmpeg could read as a protocol ("concat:", "pipe:") is rejected.
		if !strings.HasPrefix(in.URL, "/") || strings.ContainsAny(in.URL, "\x00\n|") {
			return nil, fmt.Errorf("%w: file input must be an absolute local path", ErrInvalidSpec)
		}
		args = append(args, "-protocol_whitelist", "file")
		if in.Loop {
			args = append(args, "-stream_loop", "-1")
		}
		if in.StartOffset > 0 {
			args = append(args, "-ss", strconv.FormatFloat(in.StartOffset.Seconds(), 'f', 3, 64))
		}
		in.ForceRealtime = true
	case InputConcat:
		if !strings.HasPrefix(in.URL, "/") || !strings.HasSuffix(in.URL, ".txt") || strings.ContainsAny(in.URL, "\x00\n|") {
			return nil, fmt.Errorf("%w: playlist must be a local list file", ErrInvalidSpec)
		}
		// -safe 0 allows absolute paths inside the list; Streamly writes the
		// list itself from media library paths only.
		args = append(args, "-protocol_whitelist", "file", "-f", "concat", "-safe", "0")
		if in.Loop {
			args = append(args, "-stream_loop", "-1")
		}
		in.ForceRealtime = true
	case InputRelay:
		// Live packets arrive at real time already; no -re.
		hw, err := hwaccelArgs(in)
		if err != nil {
			return nil, err
		}
		args = append(args, hw...)
		args = append(args, "-protocol_whitelist", "pipe", "-thread_queue_size", "1024", "-f", "mpegts", "-i", "pipe:0")
		return args, nil
	default:
		return nil, fmt.Errorf("%w: unknown input type %q", ErrInvalidSpec, in.Type)
	}
	if in.ForceRealtime {
		args = append(args, "-re")
	}
	hw, err := hwaccelArgs(in)
	if err != nil {
		return nil, err
	}
	args = append(args, hw...)
	args = append(args, "-i", in.URL)
	return args, nil
}

// DefaultVAAPIDevice is the first render node (Intel and AMD GPUs).
const DefaultVAAPIDevice = "/dev/dri/renderD128"

const vaapiUpload = "format=nv12,hwupload"

func validDevice(dev string) bool {
	return strings.HasPrefix(dev, "/dev/dri/renderD") && !strings.ContainsAny(dev, " ,:;'\"\x00") && len(dev) < 40
}

func joinFilters(a, b string) string {
	if a == "" {
		return b
	}
	return a + "," + b
}

// hwaccelArgs decodes the input on the GPU. Without -hwaccel_output_format
// the frames are copied back to memory, so any filter graph still works;
// FFmpeg falls back to the CPU for codecs the GPU can't decode.
func hwaccelArgs(in InputSpec) ([]string, error) {
	switch in.HWAccel {
	case "":
		return nil, nil
	case "cuda", "qsv":
		return []string{"-hwaccel", in.HWAccel}, nil
	case "vaapi":
		dev := in.HWDevice
		if dev == "" {
			dev = DefaultVAAPIDevice
		}
		if !validDevice(dev) {
			return nil, fmt.Errorf("%w: invalid VAAPI device", ErrInvalidSpec)
		}
		return []string{"-hwaccel", "vaapi", "-hwaccel_device", dev}, nil
	}
	return nil, fmt.Errorf("%w: unknown hwaccel %q", ErrInvalidSpec, in.HWAccel)
}

// BuildRelayArgs opens a network source once and remuxes its first video and
// first audio stream, without re-encoding, to MPEG-TS on stdout. Encoders
// read it with InputRelay, so they keep mapping 0:v:0 and 0:a:0.
func BuildRelayArgs(in InputSpec) ([]string, error) {
	if !in.Type.Shareable() {
		return nil, fmt.Errorf("%w: only network sources can be relayed", ErrInvalidSpec)
	}
	in.ForceRealtime = false
	ia, err := inputArgs(in)
	if err != nil {
		return nil, err
	}
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "level+info", "-nostats"}
	args = append(args, ia...)
	args = append(args, "-map", "0:v:0?", "-map", "0:a:0?", "-c", "copy", "-sn", "-dn",
		"-f", "mpegts", "-mpegts_flags", "+resend_headers", "-flush_packets", "1", "pipe:1")
	return args, nil
}

func scaleFilter(v VideoProfile) string {
	var parts []string
	// Frame rate first: a 50/60 fps source is then scaled at the output
	// rate, not its own.
	if v.FPS > 0 {
		parts = append(parts, "fps="+strconv.Itoa(v.FPS))
	}
	if v.Width > 0 && v.Height > 0 {
		w, h := strconv.Itoa(v.Width), strconv.Itoa(v.Height)
		// Fit inside the target, keep aspect ratio, letterbox the rest.
		parts = append(parts,
			"scale="+w+":"+h+":force_original_aspect_ratio=decrease",
			"pad="+w+":"+h+":(ow-iw)/2:(oh-ih)/2",
			"setsar=1")
	}
	return strings.Join(parts, ",")
}

func videoCodecArgs(v VideoProfile) []string {
	if v.Encoder == "copy" {
		return []string{"-c:v", "copy"}
	}
	args := []string{"-c:v", v.Encoder}
	nvenc := strings.HasSuffix(v.Encoder, "_nvenc")
	switch {
	case nvenc:
		// NVENC takes p1 (fastest) to p7; x264 names are translated.
		if p := nvencPreset(v.Preset); p != "" {
			args = append(args, "-preset", p)
		}
		if v.Tune == "zerolatency" {
			args = append(args, "-tune", "ll")
		}
		if v.BitrateKbps > 0 && (v.MaxrateKbps == 0 || v.MaxrateKbps == v.BitrateKbps) {
			args = append(args, "-rc", "cbr")
		}
	case strings.HasSuffix(v.Encoder, "_qsv"):
		if slices.Contains(x26xPresets, v.Preset) {
			args = append(args, "-preset", v.Preset)
		}
	case strings.HasSuffix(v.Encoder, "_vaapi"), strings.HasSuffix(v.Encoder, "_amf"):
		// Their presets differ; the bitrate settings below are what counts.
	default:
		if v.Preset != "" {
			args = append(args, "-preset", v.Preset)
		}
	}
	if v.Profile != "" && strings.HasPrefix(v.Encoder, "libx264") || v.Profile != "" && strings.HasPrefix(v.Encoder, "h264_") {
		args = append(args, "-profile:v", v.Profile)
	}
	if v.Tune != "" && strings.HasPrefix(v.Encoder, "libx26") {
		args = append(args, "-tune", v.Tune)
	}
	if v.BitrateKbps > 0 {
		args = append(args, "-b:v", strconv.Itoa(v.BitrateKbps)+"k")
	}
	if v.MaxrateKbps > 0 {
		args = append(args, "-maxrate", strconv.Itoa(v.MaxrateKbps)+"k")
	}
	if v.BufsizeKbps > 0 {
		args = append(args, "-bufsize", strconv.Itoa(v.BufsizeKbps)+"k")
	}
	if v.GOPSeconds > 0 {
		fps := v.FPS
		if fps == 0 {
			fps = 30
		}
		gop := strconv.Itoa(fps * v.GOPSeconds)
		args = append(args, "-g", gop, "-keyint_min", gop)
		if strings.HasPrefix(v.Encoder, "libx26") {
			args = append(args, "-sc_threshold", "0")
		}
	}
	if strings.HasSuffix(v.Encoder, "_vaapi") {
		return args // frames are already on the GPU (hwupload)
	}
	pix := v.PixFmt
	if pix == "" {
		pix = "yuv420p"
	}
	if strings.HasSuffix(v.Encoder, "_qsv") && pix == "yuv420p" {
		pix = "nv12"
	}
	args = append(args, "-pix_fmt", pix)
	return args
}

func nvencPreset(p string) string {
	switch p {
	case "":
		return ""
	case "ultrafast", "superfast":
		return "p1"
	case "veryfast":
		return "p2"
	case "faster":
		return "p3"
	case "fast":
		return "p4"
	case "medium":
		return "p5"
	case "slow":
		return "p6"
	case "slower", "veryslow":
		return "p7"
	}
	if slices.Contains(nvencPresets, p) {
		return p
	}
	return ""
}

func audioCodecArgs(a AudioProfile) []string {
	if a.Encoder == "copy" {
		return []string{"-c:a", "copy"}
	}
	args := []string{"-c:a", a.Encoder}
	if a.BitrateKbps > 0 {
		args = append(args, "-b:a", strconv.Itoa(a.BitrateKbps)+"k")
	}
	if a.SampleRate > 0 {
		args = append(args, "-ar", strconv.Itoa(a.SampleRate))
	}
	if a.Channels > 0 {
		args = append(args, "-ac", strconv.Itoa(a.Channels))
	}
	if a.Loudnorm {
		args = append(args, "-af", "loudnorm=I=-16:TP=-1.5:LRA=11")
	}
	return args
}

func validateOutput(o OutputSpec, s Strategy) error {
	if o.Format != FormatFLV && o.Format != FormatMPEGTS {
		return fmt.Errorf("%w: unsupported output format %q", ErrInvalidSpec, o.Format)
	}
	if o.URL == "pipe:1" && s == StrategySingle {
		return nil
	}
	u, err := url.Parse(o.URL)
	if err != nil || !allowedOutputSchemes[u.Scheme] || u.Host == "" {
		return fmt.Errorf("%w: output must be an rtmp://, rtmps:// or srt:// URL", ErrInvalidSpec)
	}
	// The tee muxer treats | [ ] as syntax; reject rather than escape.
	if strings.ContainsAny(o.URL, "|[]\x00\n ") {
		return fmt.Errorf("%w: output URL contains characters that are not allowed", ErrInvalidSpec)
	}
	return nil
}

// BuildPushArgs returns arguments for a copy-only push process that reads
// MPEG-TS on stdin and sends it to one destination (fan-out strategy).
func BuildPushArgs(url string, format OutputFormat, progressFD int) ([]string, error) {
	if err := validateOutput(OutputSpec{URL: url, Format: format}, StrategyTee); err != nil {
		return nil, err
	}
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "level+info", "-nostats"}
	if progressFD > 0 {
		args = append(args, "-progress", "pipe:"+strconv.Itoa(progressFD), "-stats_period", "1")
	}
	// Input options: tolerate joining mid-stream; generate timestamps if needed.
	args = append(args, "-protocol_whitelist", "pipe", "-fflags", "+genpts+discardcorrupt", "-f", "mpegts", "-i", "pipe:0",
		"-map", "0", "-c", "copy", "-f", string(format))
	if format == FormatFLV {
		args = append(args, "-flvflags", "no_duration_filesize")
	}
	return append(args, url), nil
}

// BuildSnapshotArgs renders one PNG frame: the input (or a test pattern when
// input is nil) through an optional filter graph, at atSeconds.
func BuildSnapshotArgs(input *InputSpec, width, height int, graph string, extra []ExtraInput, atSeconds float64, out string) ([]string, error) {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-y"}
	if input == nil {
		args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=25", width, height))
	} else {
		in := *input
		in.ForceRealtime = false
		in.Loop = false
		ia, err := inputArgs(in)
		if err != nil {
			return nil, err
		}
		// drop -re: snapshots should be as fast as possible
		for i := 0; i < len(ia); i++ {
			if ia[i] == "-re" {
				ia = append(ia[:i], ia[i+1:]...)
				i--
			}
		}
		args = append(args, ia...)
	}
	for _, ex := range extra {
		if !strings.HasPrefix(ex.Path, "/") || strings.ContainsAny(ex.Path, "\x00\n|") {
			return nil, fmt.Errorf("%w: invalid extra input path", ErrInvalidSpec)
		}
		args = append(args, "-protocol_whitelist", "file", "-loop", "1", "-framerate", "25", "-i", ex.Path)
	}
	if graph != "" {
		for i := range extra {
			graph = strings.ReplaceAll(graph, InputPlaceholder(i), strconv.Itoa(1+i))
		}
		args = append(args, "-filter_complex", graph, "-map", "[vout]")
	} else {
		args = append(args, "-map", "0:v:0", "-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2", width, height, width, height))
	}
	if atSeconds > 0 {
		args = append(args, "-ss", strconv.FormatFloat(atSeconds, 'f', 3, 64))
	}
	return append(args, "-frames:v", "1", "-f", "image2", "-c:v", "png", out), nil
}

// HTTPHeaderArgs returns the input options that set the User-Agent and
// Referer of HTTP requests (empty values are left out).
func HTTPHeaderArgs(userAgent, referer string) []string {
	var args []string
	if userAgent != "" {
		args = append(args, "-user_agent", userAgent)
	}
	if referer != "" {
		args = append(args, "-referer", referer)
	}
	return args
}
