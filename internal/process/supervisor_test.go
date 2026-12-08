package process

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartCapturesStderrProgressAndExit(t *testing.T) {
	var mu sync.Mutex
	var stderr, progress []string
	h, err := Start(Spec{
		RunID: "run-test-1",
		Path:  "/bin/sh",
		Args:  []string{"-c", `echo err-line >&2; echo "frame=1" >&3; echo "progress=end" >&3; exit 3`},
		Env:   os.Environ(),
	}, Callbacks{
		OnStderrLine:   func(l string) { mu.Lock(); stderr = append(stderr, l); mu.Unlock() },
		OnProgressLine: func(l string) { mu.Lock(); progress = append(progress, l); mu.Unlock() },
	})
	require.NoError(t, err)
	<-h.Done()
	assert.Equal(t, 3, h.Exit().Code)
	assert.False(t, h.Exit().Requested)
	assert.Equal(t, []string{"err-line"}, stderr)
	assert.Equal(t, []string{"frame=1", "progress=end"}, progress)
}

func TestIdentityVerifyAndScan(t *testing.T) {
	h, err := Start(Spec{RunID: "run-test-2", Path: "/bin/sleep", Args: []string{"30"}, Env: os.Environ()}, Callbacks{})
	require.NoError(t, err)
	defer h.Stop(context.Background(), time.Second)

	// /proc/<pid>/environ can read empty for a moment right after exec.
	require.Eventually(t, func() bool { return Verify(h.Identity) == nil }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, "run-test-2", RunIDOf(h.Identity.PID))

	found, err := Scan()
	require.NoError(t, err)
	assert.Equal(t, h.Identity.PID, found["run-test-2"].PID)

	forged := h.Identity
	forged.StartTicks++
	assert.ErrorIs(t, Verify(forged), ErrNotOurs, "a different start time means a different process")
	forged = h.Identity
	forged.RunID = "someone-else"
	assert.ErrorIs(t, Verify(forged), ErrNotOurs)
}

func TestStopIsGracefulThenForced(t *testing.T) {
	// Ignores SIGINT, so Stop must escalate to SIGKILL after the grace period.
	h, err := Start(Spec{RunID: "run-test-3", Path: "/bin/sh", Args: []string{"-c", `trap "" INT; sleep 30`}, Env: os.Environ()}, Callbacks{})
	require.NoError(t, err)
	time.Sleep(100 * time.Millisecond)
	begin := time.Now()
	require.NoError(t, h.Stop(context.Background(), 300*time.Millisecond))
	assert.GreaterOrEqual(t, time.Since(begin), 300*time.Millisecond)
	assert.True(t, h.Exit().Requested)
	assert.Equal(t, "killed", h.Exit().Signal)
}

func TestStopKillsWholeGroup(t *testing.T) {
	h, err := Start(Spec{RunID: "run-test-4", Path: "/bin/sh", Args: []string{"-c", `sleep 30 & echo $! >&2; wait`}, Env: os.Environ()},
		Callbacks{OnStderrLine: func(string) {}})
	require.NoError(t, err)
	time.Sleep(200 * time.Millisecond)
	require.NoError(t, h.Stop(context.Background(), time.Second))
	out, _ := exec.Command("pgrep", "-g", strconv.Itoa(h.Identity.PID)).Output()
	assert.Empty(t, strings.TrimSpace(string(out)), "children in the group must be gone")
}

func TestKillOrphan(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "30")
	cmd.Env = append(os.Environ(), RunEnvKey+"=orphan-1")
	require.NoError(t, cmd.Start())
	go cmd.Wait()
	time.Sleep(50 * time.Millisecond)
	found, err := Scan()
	require.NoError(t, err)
	id, ok := found["orphan-1"]
	require.True(t, ok)
	require.NoError(t, KillOrphan(id, time.Second))
	time.Sleep(100 * time.Millisecond)
	assert.Error(t, Verify(id))
}
