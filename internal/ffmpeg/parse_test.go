package ffmpeg

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadProgress(t *testing.T) {
	in := "frame=50\nfps=25.00\nbitrate=4512.3kbits/s\ntotal_size=1024\nout_time_us=2000000\ndup_frames=1\ndrop_frames=2\nspeed=1.01x\nprogress=continue\n" +
		"frame=75\nbitrate=N/A\nspeed=N/A\nprogress=end\n"
	var got []Progress
	require.NoError(t, ReadProgress(strings.NewReader(in), func(p Progress) { got = append(got, p) }))
	require.Len(t, got, 2)
	assert.Equal(t, int64(50), got[0].Frame)
	assert.InDelta(t, 4512.3, got[0].BitrateKbps, 0.01)
	assert.Equal(t, 2*time.Second, got[0].OutTime)
	assert.InDelta(t, 1.01, got[0].Speed, 0.001)
	assert.Equal(t, int64(2), got[0].DropFrames)
	assert.False(t, got[0].End)
	assert.True(t, got[1].End)
	assert.Zero(t, got[1].BitrateKbps)
}

func TestParseProbe(t *testing.T) {
	data := `{"streams":[
	  {"index":0,"codec_type":"video","codec_name":"h264","profile":"High","width":1280,"height":720,"pix_fmt":"yuv420p","avg_frame_rate":"30000/1001","r_frame_rate":"30000/1001"},
	  {"index":1,"codec_type":"audio","codec_name":"aac","sample_rate":"48000","channels":2}],
	  "format":{"format_name":"hls","duration":"","bit_rate":"3500000"}}`
	info, err := ParseProbe([]byte(data))
	require.NoError(t, err)
	assert.True(t, info.Live)
	assert.Equal(t, 3500, info.BitRateKbps)
	assert.Equal(t, 1280, info.Video.Width)
	assert.InDelta(t, 29.97, info.Video.FPS, 0.001)
	assert.Equal(t, 48000, info.Audio.SampleRate)
	assert.Len(t, info.Streams, 2)
}

func TestParseProbeRejectsNoStreams(t *testing.T) {
	_, err := ParseProbe([]byte(`{"streams":[],"format":{}}`))
	var pe *ProbeError
	assert.ErrorAs(t, err, &pe)
}

func TestClassifierRedactsAndClassifies(t *testing.T) {
	c := NewClassifier("live_abc123secret")
	cases := []struct {
		raw   string
		level LogLevel
		cat   LogCategory
		want  string
	}{
		{"[flv @ 0x55aa] [error] Failed to update header with correct duration.", LevelError, CatOutput, "[flv] Failed to update header with correct duration."},
		{"[info] Output #0, flv, to 'rtmp://a.example/app/live_abc123secret':", LevelInfo, CatOutput, "Output #0, flv, to 'rtmp://a.example/app/****':"},
		{"[hls @ 0x1] [warning] Will reconnect at 1024 in 2 second(s)", LevelWarning, CatReconnect, "[hls] Will reconnect at 1024 in 2 second(s)"},
		{"[info] Input #0, hls, from 'https://u:p4ss@cdn.example/x.m3u8?token=zzz':", LevelInfo, CatInput, "Input #0, hls, from 'https://****:****@cdn.example/x.m3u8?token=****':"},
		{"[hls @ 0x3] [info] Opening 'http://cdn.example/seg1.ts' for reading", LevelDebug, CatInput, "[hls] Opening 'http://cdn.example/seg1.ts' for reading"},
		{"[tcp @ 0x2] [info] Connection to tcp://1.2.3.4:1935 failed: Connection refused", LevelError, CatInput, "[tcp] Connection to tcp://1.2.3.4:1935 failed: Connection refused"},
	}
	for _, tc := range cases {
		got := c.Classify(tc.raw)
		assert.Equal(t, tc.level, got.Level, tc.raw)
		assert.Equal(t, tc.cat, got.Category, tc.raw)
		assert.Equal(t, tc.want, got.Message)
		assert.NotContains(t, got.Message, "live_abc123secret")
	}
}
