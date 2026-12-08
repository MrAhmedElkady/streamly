package ffmpeg

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
)

// EncodingProfile is the output configuration for one encoder group.
type EncodingProfile struct {
	Video VideoProfile `json:"video"`
	Audio AudioProfile `json:"audio"`
}

type VideoProfile struct {
	// Encoder: libx264, libx265, h264_nvenc, ..., or "copy".
	Encoder     string `json:"encoder"`
	Preset      string `json:"preset,omitempty"`  // ultrafast..veryslow (x264/x265); p1..p7 (nvenc)
	Profile     string `json:"profile,omitempty"` // baseline, main, high
	Width       int    `json:"width,omitempty"`   // 0 = keep source
	Height      int    `json:"height,omitempty"`
	FPS         int    `json:"fps,omitempty"` // 0 = keep source
	BitrateKbps int    `json:"bitrate_kbps,omitempty"`
	MaxrateKbps int    `json:"maxrate_kbps,omitempty"`
	BufsizeKbps int    `json:"bufsize_kbps,omitempty"`
	GOPSeconds  int    `json:"gop_seconds,omitempty"` // keyframe interval; 2 is what most platforms require
	PixFmt      string `json:"pix_fmt,omitempty"`
	Tune        string `json:"tune,omitempty"` // zerolatency, film, ...
}

type AudioProfile struct {
	Encoder     string `json:"encoder"` // aac, libopus, or "copy"
	BitrateKbps int    `json:"bitrate_kbps,omitempty"`
	SampleRate  int    `json:"sample_rate,omitempty"`
	Channels    int    `json:"channels,omitempty"`
	Loudnorm    bool   `json:"loudnorm,omitempty"`
}

var (
	x26xPresets  = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
	nvencPresets = []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7"}
	h264Profiles = []string{"baseline", "main", "high"}
	tunes        = []string{"zerolatency", "film", "animation", "grain", "stillimage", "fastdecode"}
	pixFmts      = []string{"yuv420p", "nv12", "yuv420p10le"}
	videoEncs    = []string{"copy", "libx264", "libx265", "h264_nvenc", "hevc_nvenc", "h264_qsv", "hevc_qsv", "h264_vaapi", "hevc_vaapi", "h264_amf", "hevc_amf"}
	audioEncs    = []string{"copy", "aac", "libfdk_aac", "libopus"}
)

// DefaultProfile is 1080p30 H.264 at 4.5 Mbps with AAC 128k — accepted by
// YouTube, Telegram and Facebook.
func DefaultProfile() EncodingProfile {
	return EncodingProfile{
		Video: VideoProfile{Encoder: "libx264", Preset: "veryfast", Profile: "high", Width: 1920, Height: 1080, FPS: 30,
			BitrateKbps: 4500, MaxrateKbps: 4500, BufsizeKbps: 9000, GOPSeconds: 2, PixFmt: "yuv420p", Tune: "zerolatency"},
		Audio: AudioProfile{Encoder: "aac", BitrateKbps: 128, SampleRate: 44100, Channels: 2},
	}
}

// Validate checks every field against allow-lists and sane ranges. Nothing in
// a profile reaches FFmpeg without passing here.
func (p EncodingProfile) Validate() error {
	v, a := p.Video, p.Audio
	if !slices.Contains(videoEncs, v.Encoder) {
		return fmt.Errorf("%w: unsupported video encoder %q", ErrInvalidSpec, v.Encoder)
	}
	if !slices.Contains(audioEncs, a.Encoder) {
		return fmt.Errorf("%w: unsupported audio encoder %q", ErrInvalidSpec, a.Encoder)
	}
	if v.Encoder != "copy" {
		if v.Preset != "" && !slices.Contains(x26xPresets, v.Preset) && !slices.Contains(nvencPresets, v.Preset) {
			return fmt.Errorf("%w: unknown preset %q", ErrInvalidSpec, v.Preset)
		}
		if v.Profile != "" && !slices.Contains(h264Profiles, v.Profile) {
			return fmt.Errorf("%w: unknown profile %q", ErrInvalidSpec, v.Profile)
		}
		if v.Tune != "" && !slices.Contains(tunes, v.Tune) {
			return fmt.Errorf("%w: unknown tune %q", ErrInvalidSpec, v.Tune)
		}
		if v.PixFmt != "" && !slices.Contains(pixFmts, v.PixFmt) {
			return fmt.Errorf("%w: unknown pixel format %q", ErrInvalidSpec, v.PixFmt)
		}
		if (v.Width == 0) != (v.Height == 0) {
			return fmt.Errorf("%w: width and height must be set together", ErrInvalidSpec)
		}
		if v.Width != 0 && (v.Width < 160 || v.Width > 7680 || v.Height < 90 || v.Height > 4320 || v.Width%2 != 0 || v.Height%2 != 0) {
			return fmt.Errorf("%w: resolution must be even and between 160x90 and 7680x4320", ErrInvalidSpec)
		}
		if v.FPS < 0 || v.FPS > 120 {
			return fmt.Errorf("%w: fps must be between 1 and 120", ErrInvalidSpec)
		}
		if v.BitrateKbps < 0 || v.BitrateKbps > 100_000 || v.MaxrateKbps < 0 || v.MaxrateKbps > 100_000 || v.BufsizeKbps < 0 || v.BufsizeKbps > 200_000 {
			return fmt.Errorf("%w: video bitrate out of range", ErrInvalidSpec)
		}
		if v.GOPSeconds < 0 || v.GOPSeconds > 10 {
			return fmt.Errorf("%w: keyframe interval must be 1-10 seconds", ErrInvalidSpec)
		}
	}
	if a.Encoder != "copy" {
		if a.BitrateKbps < 0 || a.BitrateKbps > 512 {
			return fmt.Errorf("%w: audio bitrate out of range", ErrInvalidSpec)
		}
		if a.SampleRate != 0 && !slices.Contains([]int{22050, 32000, 44100, 48000}, a.SampleRate) {
			return fmt.Errorf("%w: unsupported sample rate %d", ErrInvalidSpec, a.SampleRate)
		}
		if a.Channels < 0 || a.Channels > 2 {
			return fmt.Errorf("%w: channels must be 1 or 2", ErrInvalidSpec)
		}
	}
	return nil
}

// Hash identifies identical output configurations so destinations sharing a
// profile can share one encoder.
func (p EncodingProfile) Hash() string {
	b, _ := json.Marshal(p)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
