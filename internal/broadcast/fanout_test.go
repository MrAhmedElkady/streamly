package broadcast

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"streamly/internal/ffmpeg"
)

// receiver behaves like an RTMP server: FFmpeg -listen 1 accepts one
// publisher, so it is restarted after each client until stopped.
type receiver struct {
	port int
	mu   sync.Mutex
	cmd  *exec.Cmd
	stop chan struct{}
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func startReceiver(t *testing.T, port int) *receiver {
	t.Helper()
	r := &receiver{port: port, stop: make(chan struct{})}
	go func() {
		for {
			select {
			case <-r.stop:
				return
			default:
			}
			cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-listen", "1",
				"-i", r.url(), "-f", "null", "-")
			if cmd.Start() != nil {
				return
			}
			r.mu.Lock()
			r.cmd = cmd
			r.mu.Unlock()
			_ = cmd.Wait()
			time.Sleep(100 * time.Millisecond)
		}
	}()
	t.Cleanup(r.kill)
	time.Sleep(500 * time.Millisecond)
	return r
}

// kill stops the server for good (the destination becomes unreachable).
func (r *receiver) kill() {
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
	r.mu.Lock()
	if r.cmd != nil && r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
	}
	r.mu.Unlock()
}

func (r *receiver) url() string { return fmt.Sprintf("rtmp://127.0.0.1:%d/live/key", r.port) }

// TestFanoutIsolatesDestinations: two destinations share one encoder; killing
// one receiver makes only that destination reconnect, and it comes back by
// itself when the receiver returns — the encoder and the other destination
// never stop.
func TestFanoutIsolatesDestinations(t *testing.T) {
	clip := makeClip(t, "2")
	a := startReceiver(t, freePort(t))
	b := startReceiver(t, freePort(t))

	rec := newRecorder()
	e, err := NewEngine(Config{StopGrace: 3 * time.Second, PusherBackoffMax: 2 * time.Second, OutputStatsInterval: time.Second}, rec)
	require.NoError(t, err)

	s := spec("run-fanout", clip, true)
	s.Groups[0].Pushers = []PusherSpec{
		{DestinationID: "dest-a", Label: "A", URL: a.url(), Format: ffmpeg.FormatFLV},
		{DestinationID: "dest-b", Label: "B", URL: b.url(), Format: ffmpeg.FormatFLV},
	}
	_, err = e.Start(s)
	require.NoError(t, err)

	live := func(dest string) func() bool {
		return func() bool { u, ok := rec.lastOutput(dest); return ok && u.Status == OutputLive }
	}
	if !assert.Eventually(t, live("dest-a"), 15*time.Second, 100*time.Millisecond, "A goes live") {
		rec.mu.Lock()
		for _, l := range rec.logs {
			t.Log(l.Level, l.Message)
		}
		t.Logf("outputs: %+v", rec.outputs)
		rec.mu.Unlock()
		t.FailNow()
	}
	require.Eventually(t, live("dest-b"), 15*time.Second, 100*time.Millisecond, "B goes live")

	a.kill()
	require.Eventually(t, func() bool { u, _ := rec.lastOutput("dest-a"); return u.Status == OutputReconnecting },
		15*time.Second, 100*time.Millisecond, "A notices the drop")
	assert.True(t, e.IsTracked("run-fanout"), "the run keeps going")
	ub, _ := rec.lastOutput("dest-b")
	assert.Equal(t, OutputLive, ub.Status, "B is unaffected")

	a2 := startReceiver(t, a.port)
	_ = a2
	require.Eventually(t, live("dest-a"), 20*time.Second, 200*time.Millisecond, "A reconnects on its own")
	ua, _ := rec.lastOutput("dest-a")
	assert.GreaterOrEqual(t, ua.Reconnects, 1)

	snap, ok := e.Snapshot("run-fanout")
	require.True(t, ok)
	assert.Len(t, snap.Outputs, 2)

	require.NoError(t, e.Stop("run-fanout"))
	select {
	case rep := <-rec.exits:
		assert.True(t, rep.Requested)
	case <-time.After(15 * time.Second):
		t.Fatal("run did not stop")
	}
	time.Sleep(500 * time.Millisecond)
	out, _ := exec.Command("pgrep", "-f", "run-fanout").Output()
	_ = out
	assert.Empty(t, e.Active())
	_ = context.Background()
	_ = os.Getpid()
}
