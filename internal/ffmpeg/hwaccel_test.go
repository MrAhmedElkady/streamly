package ffmpeg

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gpuSpec(kind string, decode bool) PipelineSpec {
	p := Accelerate(DefaultProfile(), kind)
	in := InputSpec{Type: InputHLS, URL: "https://example.com/live.m3u8", HasAudio: true, HasVideo: true}
	if decode {
		in.HWAccel = DecoderFor(kind)
	}
	return PipelineSpec{Input: in, Profile: p, Outputs: []OutputSpec{{ID: "a", URL: "rtmp://example.com/live/key", Format: FormatFLV}}}
}

func TestPickAccelerator(t *testing.T) {
	caps := &Capabilities{Encoders: []string{"aac", "h264_qsv", "h264_vaapi", "libx264"}}
	assert.Equal(t, "", PickAccelerator("off", caps))
	assert.Equal(t, "qsv", PickAccelerator("auto", caps), "nvenc isn't verified here; qsv is next")
	assert.Equal(t, "vaapi", PickAccelerator("vaapi", caps))
	assert.Equal(t, "", PickAccelerator("nvenc", caps), "never a GPU that failed its trial encode")
	assert.Equal(t, "", PickAccelerator("auto", nil))
}

func TestNVENCArgs(t *testing.T) {
	args, err := BuildArgs(gpuSpec("nvenc", true))
	require.NoError(t, err)
	cmd := strings.Join(args, " ")
	assert.Contains(t, cmd, "-hwaccel cuda -i https://example.com/live.m3u8")
	assert.Contains(t, cmd, "-c:v h264_nvenc -preset p2 -tune ll -rc cbr", "x264's veryfast becomes p2; zerolatency becomes ll")
	assert.NotContains(t, cmd, "veryfast")
	assert.NotContains(t, cmd, "-sc_threshold")
}

func TestVAAPIArgs(t *testing.T) {
	args, err := BuildArgs(gpuSpec("vaapi", true))
	require.NoError(t, err)
	cmd := strings.Join(args, " ")
	assert.True(t, strings.HasPrefix(cmd, "-hide_banner") && strings.Contains(cmd, "-vaapi_device /dev/dri/renderD128"))
	assert.Contains(t, cmd, "-hwaccel vaapi -hwaccel_device /dev/dri/renderD128")
	assert.Contains(t, cmd, "setsar=1,format=nv12,hwupload", "frames go up to the GPU after scaling")
	assert.NotContains(t, cmd, "-pix_fmt", "VAAPI frames are already on the GPU")

	spec := gpuSpec("vaapi", false)
	spec.VAAPIDevice = "/dev/dri/renderD128; rm -rf /"
	_, err = BuildArgs(spec)
	assert.ErrorIs(t, err, ErrInvalidSpec)
}

func TestQSVAndCopyUntouched(t *testing.T) {
	args, err := BuildArgs(gpuSpec("qsv", false))
	require.NoError(t, err)
	cmd := strings.Join(args, " ")
	assert.Contains(t, cmd, "-c:v h264_qsv -preset veryfast")
	assert.Contains(t, cmd, "-pix_fmt nv12")

	p := DefaultProfile()
	p.Video.Encoder = "copy"
	assert.Equal(t, "copy", Accelerate(p, "nvenc").Video.Encoder)
}
