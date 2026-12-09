package ffmpeg

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func baseSpec() PipelineSpec {
	return PipelineSpec{
		Input:      InputSpec{Type: InputHLS, URL: "https://cdn.example.com/live.m3u8", HasAudio: true, HasVideo: true, Reconnect: true},
		Profile:    DefaultProfile(),
		Outputs:    []OutputSpec{{ID: "d1", URL: "rtmp://live.example.com/app/KEY123", Format: FormatFLV}},
		ProgressFD: 3,
	}
}

func indexOf(args []string, v string) int {
	for i, a := range args {
		if a == v {
			return i
		}
	}
	return -1
}

func TestBuildArgsSingleOutput(t *testing.T) {
	args, err := BuildArgs(baseSpec())
	require.NoError(t, err)

	joined := strings.Join(args, " ")
	assert.Contains(t, joined, "-progress pipe:3")
	assert.Contains(t, joined, "-protocol_whitelist http,https,tcp,tls,crypto,hls,httpproxy,data")
	assert.Contains(t, joined, "-reconnect 1")
	assert.Contains(t, joined, "-c:v libx264 -preset veryfast -profile:v high -tune zerolatency -b:v 4500k")
	assert.Contains(t, joined, "-g 60 -keyint_min 60 -sc_threshold 0")
	assert.Contains(t, joined, "fps=30,scale=1920:1080:force_original_aspect_ratio=decrease,pad=1920:1080:(ow-iw)/2:(oh-ih)/2,setsar=1")
	assert.Equal(t, "rtmp://live.example.com/app/KEY123", args[len(args)-1])
	assert.Equal(t, "flv", args[indexOf(args, "-f")+1])
	assert.Less(t, indexOf(args, "-rw_timeout"), indexOf(args, "-i"), "input options must precede -i")
}

func TestBuildArgsTee(t *testing.T) {
	spec := baseSpec()
	spec.Outputs = append(spec.Outputs, OutputSpec{ID: "d2", URL: "rtmps://dc4-1.rtmp.t.me/s/abc", Format: FormatFLV})
	args, err := BuildArgs(spec)
	require.NoError(t, err)
	assert.Equal(t, "tee", args[len(args)-2])
	assert.Equal(t,
		"[f=flv:onfail=ignore:flvflags=no_duration_filesize]rtmp://live.example.com/app/KEY123|[f=flv:onfail=ignore:flvflags=no_duration_filesize]rtmps://dc4-1.rtmp.t.me/s/abc",
		args[len(args)-1])
}

func TestBuildArgsSilentAudioWhenSourceHasNone(t *testing.T) {
	spec := baseSpec()
	spec.Input.HasAudio = false
	args, err := BuildArgs(spec)
	require.NoError(t, err)
	joined := strings.Join(args, " ")
	assert.Contains(t, joined, "-f lavfi -i anullsrc=channel_layout=stereo:sample_rate=44100")
	assert.Contains(t, joined, "-map 1:a:0")
	assert.Contains(t, joined, "-shortest")
}

func TestBuildArgsFileInput(t *testing.T) {
	spec := baseSpec()
	spec.Input = InputSpec{Type: InputFile, URL: "/srv/media/ab/cd.mp4", Loop: true, StartOffset: 90 * time.Second, HasAudio: true}
	args, err := BuildArgs(spec)
	require.NoError(t, err)
	joined := strings.Join(args, " ")
	assert.Contains(t, joined, "-protocol_whitelist file -stream_loop -1 -ss 90.000 -re -i /srv/media/ab/cd.mp4")
}

func TestBuildArgsCopy(t *testing.T) {
	spec := baseSpec()
	spec.Profile.Video = VideoProfile{Encoder: "copy"}
	spec.Profile.Audio = AudioProfile{Encoder: "copy"}
	args, err := BuildArgs(spec)
	require.NoError(t, err)
	joined := strings.Join(args, " ")
	assert.Contains(t, joined, "-c:v copy")
	assert.Contains(t, joined, "-c:a copy")
	assert.NotContains(t, joined, "-vf")
	assert.NotContains(t, joined, "anullsrc")
}

func TestBuildArgsRejectsUnsafeInput(t *testing.T) {
	cases := map[string]func(*PipelineSpec){
		"hls with file scheme":    func(s *PipelineSpec) { s.Input.URL = "file:///etc/passwd" },
		"hls without host":        func(s *PipelineSpec) { s.Input.URL = "http:///x.m3u8" },
		"file path with scheme":   func(s *PipelineSpec) { s.Input = InputSpec{Type: InputFile, URL: "concat:/a|/b"} },
		"file path as option":     func(s *PipelineSpec) { s.Input = InputSpec{Type: InputFile, URL: "-filter_complex"} },
		"output with tee syntax":  func(s *PipelineSpec) { s.Outputs[0].URL = "rtmp://a/b|[f=null]-" },
		"output with http scheme": func(s *PipelineSpec) { s.Outputs[0].URL = "http://evil/upload" },
		"output file path":        func(s *PipelineSpec) { s.Outputs[0].URL = "/tmp/out.flv" },
		"unknown encoder":         func(s *PipelineSpec) { s.Profile.Video.Encoder = "libx264 -y" },
		"odd resolution":          func(s *PipelineSpec) { s.Profile.Video.Width = 1281 },
		"preset injection":        func(s *PipelineSpec) { s.Profile.Video.Preset = "fast -i /etc/passwd" },
		"no outputs":              func(s *PipelineSpec) { s.Outputs = nil },
		"overlay with copy video": func(s *PipelineSpec) {
			s.Profile.Video = VideoProfile{Encoder: "copy"}
			s.FilterComplex = "[0:v]null[vout]"
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			spec := baseSpec()
			mutate(&spec)
			_, err := BuildArgs(spec)
			assert.ErrorIs(t, err, ErrInvalidSpec)
		})
	}
}

func TestFilterValueEscaping(t *testing.T) {
	assert.Equal(t, `a\\:b`, FilterValue("a:b"))
	assert.Equal(t, `it\\\'s`, FilterValue("it's"))
	assert.Equal(t, `x\,y\;z\[0\]`, FilterValue("x,y;z[0]"))
	assert.Equal(t, `c\\\\d`, FilterValue(`c\d`))
}

func TestProfileHashStable(t *testing.T) {
	a, b := DefaultProfile(), DefaultProfile()
	assert.Equal(t, a.Hash(), b.Hash())
	b.Video.BitrateKbps = 6000
	assert.NotEqual(t, a.Hash(), b.Hash())
}

func TestBuildArgsHTTPHeaders(t *testing.T) {
	spec := baseSpec()
	spec.Input.UserAgent = "VLC/3.0.20 LibVLC/3.0.20"
	spec.Input.Referer = "https://player.example.com/"
	args, err := BuildArgs(spec)
	require.NoError(t, err)
	ua, ref, in := indexOf(args, "-user_agent"), indexOf(args, "-referer"), indexOf(args, "-i")
	require.Positive(t, ua)
	require.Positive(t, ref)
	assert.Equal(t, "VLC/3.0.20 LibVLC/3.0.20", args[ua+1], "one argument, spaces kept")
	assert.Equal(t, "https://player.example.com/", args[ref+1])
	assert.Less(t, ua, in, "headers are input options")
	assert.Less(t, ref, in)

	none, err := BuildArgs(baseSpec())
	require.NoError(t, err)
	assert.Equal(t, -1, indexOf(none, "-user_agent"))
	assert.Equal(t, -1, indexOf(none, "-referer"))
}

func TestHLSOnlyOptionsOnlyForPlaylists(t *testing.T) {
	base := InputSpec{Type: InputHLS, URL: "http://iptv.example.com/user/pass/1836254", HasVideo: true, HasAudio: true}
	plain, err := inputArgs(base)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(plain, " "), "live_start_index") {
		t.Fatalf("plain stream got an HLS option: %v", plain)
	}
	base.Playlist = true
	hls, _ := inputArgs(base)
	if !strings.Contains(strings.Join(hls, " "), "-live_start_index -3") {
		t.Fatalf("playlist lost live_start_index: %v", hls)
	}
}
