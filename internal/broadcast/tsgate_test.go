package broadcast

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"streamly/internal/process"
)

// encodedTS is what an encoder sends the pushers: H.264 + AAC in MPEG-TS,
// a keyframe every second, the codec headers only on keyframes.
func encodedTS(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	path := filepath.Join(t.TempDir(), "enc.ts")
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-bf", "0", "-g", "25", "-keyint_min", "25",
		"-c:a", "aac", "-f", "mpegts", path).CombinedOutput()
	require.NoError(t, err, string(out))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

// decodeErrors decodes MPEG-TS with FFmpeg and returns what it complained about.
func decodeErrors(t *testing.T, ts []byte) string {
	t.Helper()
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0", "-f", "null", "-")
	cmd.Stdin = bytes.NewReader(ts)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func TestTSTrackerStartsNewConnectionsOnAKeyframe(t *testing.T) {
	data := encodedTS(t)
	ts := newTSTracker()

	// Chunks as the fanout reads them; remember where keyframes are.
	var keys []int
	for off := 0; off < len(data); off += tsChunk {
		end := min(off+tsChunk, len(data))
		if k := ts.scan(data[off:end]); k >= 0 {
			keys = append(keys, off+k)
		}
	}
	require.True(t, ts.hasVideo(), "the video PID comes from the PMT")
	require.Len(t, ts.header(), 2*tsPacket, "PAT and PMT")
	require.GreaterOrEqual(t, len(keys), 3, "a keyframe a second, though a chunk may hold two")

	// Joining mid-GOP is what made FFmpeg log "non-existing PPS".
	mid := keys[1] + 40*tsPacket
	assert.Contains(t, decodeErrors(t, data[mid:]), "non-existing PPS", "control: a mid-GOP start is broken")

	// Tables + the next keyframe decode cleanly.
	clean := append(append([]byte{}, ts.header()...), data[keys[1]:]...)
	assert.Empty(t, decodeErrors(t, clean))
}

func TestPusherWaitsForTheNextKeyframe(t *testing.T) {
	p := newPusher(&run{e: &Engine{cfg: Config{PusherBufferChunks: 8}}}, PusherSpec{Label: "T"})
	p.handle = &process.Handle{}
	p.waitKey, p.waitSince = true, time.Now()
	header := bytes.Repeat([]byte{'h'}, 2*tsPacket)
	chunk := func(b byte) []byte { return bytes.Repeat([]byte{b}, 3*tsPacket) }

	p.offer(chunk('a'), -1, header, true)
	assert.Empty(t, p.ch, "no keyframe yet: nothing goes out")

	p.offer(chunk('b'), tsPacket, header, true)
	require.Len(t, p.ch, 1)
	assert.Equal(t, append(append([]byte{}, header...), chunk('b')[tsPacket:]...), <-p.ch, "tables, then from the keyframe")

	p.offer(chunk('c'), -1, header, true)
	assert.Equal(t, chunk('c'), <-p.ch, "after that the stream flows as is")

	// Audio only: nothing to wait for.
	p.waitKey = true
	p.offer(chunk('d'), -1, header, false)
	assert.Equal(t, chunk('d'), <-p.ch)

	// A source with keyframes far apart is taken as it is after a while.
	p.waitKey, p.waitSince = true, time.Now().Add(-keyWait-time.Second)
	p.offer(chunk('e'), -1, header, true)
	assert.Equal(t, chunk('e'), <-p.ch)
}

// TestRelayJoinWaitsForTheNextKeyframe: an encoder that joins a source
// relay mid-stream (a restart reusing the lingering connection, a second
// broadcast of the channel, a Studio preview) starts at the tables and the
// next keyframe, as a reconnecting destination does.
func TestRelayJoinWaitsForTheNextKeyframe(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer r.Close()
	defer w.Close()
	s := newRelaySub("run/0", nil, w)
	s.waitKey, s.waitSince = true, time.Now()
	header := bytes.Repeat([]byte{'h'}, 2*tsPacket)
	chunk := func(b byte) []byte { return bytes.Repeat([]byte{b}, 3*tsPacket) }
	next := func() []byte { c, ok := s.next(); require.True(t, ok); return c }

	s.offer(chunk('a'), -1, header, true)
	assert.Empty(t, s.queue, "no keyframe yet: nothing goes out")
	s.offer(chunk('b'), tsPacket, header, true)
	assert.Equal(t, append(append([]byte{}, header...), chunk('b')[tsPacket:]...), next(), "tables, then from the keyframe")
	s.offer(chunk('c'), -1, header, true)
	assert.Equal(t, chunk('c'), next(), "after that the stream flows as is")

	// The first encoder of a new relay gets the stream from its start.
	first := newRelaySub("run/1", nil, w)
	first.offer(chunk('d'), -1, nil, false)
	c, ok := first.next()
	require.True(t, ok)
	assert.Equal(t, chunk('d'), c)
}
