package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MediaInfo is the subset of ffprobe output Streamly uses.
type MediaInfo struct {
	FormatName  string        `json:"format_name"`
	DurationSec float64       `json:"duration_sec"` // 0 for live streams
	BitRateKbps int           `json:"bit_rate_kbps"`
	Live        bool          `json:"live"`
	Video       *VideoStream  `json:"video,omitempty"`
	Audio       *AudioStream  `json:"audio,omitempty"`
	Streams     []StreamBrief `json:"streams"`
	ProbedAt    time.Time     `json:"probed_at"`
}

type VideoStream struct {
	Codec   string  `json:"codec"`
	Profile string  `json:"profile,omitempty"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	FPS     float64 `json:"fps"`
	PixFmt  string  `json:"pix_fmt,omitempty"`
}

type AudioStream struct {
	Codec      string `json:"codec"`
	SampleRate int    `json:"sample_rate"`
	Channels   int    `json:"channels"`
}

type StreamBrief struct {
	Index int    `json:"index"`
	Type  string `json:"type"`
	Codec string `json:"codec"`
}

type ProbeOptions struct {
	Timeout time.Duration
	// Env is the full environment for ffprobe (proxy settings included).
	Env []string
	// ProtocolWhitelist restricts what ffprobe may open, e.g. "file" or
	// "http,https,tcp,tls,crypto,hls,httpproxy".
	ProtocolWhitelist string
	// HTTP inputs: headers some servers require.
	UserAgent, Referer string
}

// Probe runs ffprobe against a URL or file path.
func Probe(ctx context.Context, r Runner, ffprobePath, input string, opt ProbeOptions) (*MediaInfo, error) {
	if opt.Timeout <= 0 {
		opt.Timeout = 20 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, opt.Timeout)
	defer cancel()

	args := []string{"-hide_banner", "-v", "error", "-print_format", "json", "-show_format", "-show_streams"}
	if opt.ProtocolWhitelist != "" {
		args = append(args, "-protocol_whitelist", opt.ProtocolWhitelist)
	}
	args = append(args, HTTPHeaderArgs(opt.UserAgent, opt.Referer)...)
	args = append(args, "-rw_timeout", strconv.FormatInt(opt.Timeout.Microseconds(), 10), "-i", input)

	out, stderr, err := r.Run(cctx, opt.Env, ffprobePath, args...)
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = err.Error()
		}
		return nil, &ProbeError{Message: lastLine(msg)}
	}
	return ParseProbe(out)
}

// ProbeError carries ffprobe's own explanation (already user-readable,
// e.g. "Server returned 404 Not Found").
type ProbeError struct{ Message string }

func (e *ProbeError) Error() string { return "probe failed: " + e.Message }

type rawProbe struct {
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		BitRate    string `json:"bit_rate"`
	} `json:"format"`
	Streams []struct {
		Index        int    `json:"index"`
		CodecType    string `json:"codec_type"`
		CodecName    string `json:"codec_name"`
		Profile      string `json:"profile"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		PixFmt       string `json:"pix_fmt"`
		AvgFrameRate string `json:"avg_frame_rate"`
		RFrameRate   string `json:"r_frame_rate"`
		SampleRate   string `json:"sample_rate"`
		Channels     int    `json:"channels"`
		Disposition  struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
}

func ParseProbe(data []byte) (*MediaInfo, error) {
	var raw rawProbe
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse ffprobe output: %w", err)
	}
	info := &MediaInfo{FormatName: raw.Format.FormatName, ProbedAt: time.Now().UTC(), Streams: []StreamBrief{}}
	info.DurationSec, _ = strconv.ParseFloat(raw.Format.Duration, 64)
	if br, err := strconv.Atoi(raw.Format.BitRate); err == nil {
		info.BitRateKbps = br / 1000
	}
	info.Live = info.DurationSec == 0

	for _, s := range raw.Streams {
		info.Streams = append(info.Streams, StreamBrief{Index: s.Index, Type: s.CodecType, Codec: s.CodecName})
		switch s.CodecType {
		case "video":
			if info.Video != nil || s.Disposition.AttachedPic == 1 {
				continue
			}
			fps := ParseRational(s.AvgFrameRate)
			if fps == 0 {
				fps = ParseRational(s.RFrameRate)
			}
			info.Video = &VideoStream{Codec: s.CodecName, Profile: s.Profile, Width: s.Width, Height: s.Height, FPS: fps, PixFmt: s.PixFmt}
		case "audio":
			if info.Audio != nil {
				continue
			}
			sr, _ := strconv.Atoi(s.SampleRate)
			info.Audio = &AudioStream{Codec: s.CodecName, SampleRate: sr, Channels: s.Channels}
		}
	}
	if info.Video == nil && info.Audio == nil {
		return nil, &ProbeError{Message: "no audio or video streams found"}
	}
	return info, nil
}

// ParseRational parses FFmpeg rationals like "30000/1001" (rounded to 3 dp).
func ParseRational(s string) float64 {
	num, den, found := strings.Cut(s, "/")
	n, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0
	}
	if !found {
		return n
	}
	d, err := strconv.ParseFloat(den, 64)
	if err != nil || d == 0 {
		return 0
	}
	return float64(int(n/d*1000+0.5)) / 1000
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
