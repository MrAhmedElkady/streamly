// Package process supervises long-running FFmpeg processes: start in their
// own process group, stream stderr and progress, stop gracefully, and verify
// process identity so a reused PID is never mistaken for one of ours.
package process

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// RunEnvKey marks every process Streamly starts. Reconciliation finds orphans
// by scanning /proc for it.
const RunEnvKey = "STREAMLY_RUN_ID"

// NodeEnvKey tells which Streamly node started a process, so a control plane
// and an agent on the same machine never touch each other's processes.
const NodeEnvKey = "STREAMLY_NODE"

// Identity pins a process beyond its PID: the kernel start time (in clock
// ticks since boot) and the boot id change if the PID is reused or the
// machine reboots.
type Identity struct {
	PID        int    `json:"pid"`
	StartTicks uint64 `json:"start_ticks"`
	BootID     string `json:"boot_id"`
	RunID      string `json:"run_id"`
	Node       string `json:"node,omitempty"`
}

var ErrNotOurs = errors.New("process identity does not match")

// procRoot is overridden in tests.
var procRoot = "/proc"

func BootID() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// StartTicks reads field 22 of /proc/<pid>/stat.
func StartTicks(pid int) (uint64, error) {
	b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, err
	}
	// comm (field 2) may contain spaces and parentheses; split after the last ')'.
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0, fmt.Errorf("malformed stat for pid %d", pid)
	}
	fields := strings.Fields(string(b[i+1:]))
	// fields[0] is field 3 (state); starttime is field 22 → index 19.
	if len(fields) < 20 {
		return 0, fmt.Errorf("short stat for pid %d", pid)
	}
	return strconv.ParseUint(fields[19], 10, 64)
}

// RunIDOf returns the STREAMLY_RUN_ID in a process's environment, or "".
func RunIDOf(pid int) string { return envOf(pid, RunEnvKey) }

// NodeOf returns the STREAMLY_NODE in a process's environment, or "".
func NodeOf(pid int) string { return envOf(pid, NodeEnvKey) }

// envOf reads one variable from /proc/<pid>/environ.
// Reading another process's environ only works for our own user (or root),
// which is exactly the set of processes we may manage.
func envOf(pid int, key string) string {
	b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "environ"))
	if err != nil {
		return ""
	}
	prefix := []byte(key + "=")
	for _, kv := range bytes.Split(b, []byte{0}) {
		if bytes.HasPrefix(kv, prefix) {
			return string(kv[len(prefix):])
		}
	}
	return ""
}

// Capture records the identity of a just-started process.
func Capture(pid int, runID string) (Identity, error) {
	ticks, err := StartTicks(pid)
	if err != nil {
		return Identity{}, err
	}
	return Identity{PID: pid, StartTicks: ticks, BootID: BootID(), RunID: runID}, nil
}

// Verify reports whether id still refers to the same live process.
func Verify(id Identity) error {
	if id.PID <= 0 {
		return ErrNotOurs
	}
	if id.BootID != "" && id.BootID != BootID() {
		return fmt.Errorf("%w: machine rebooted", ErrNotOurs)
	}
	ticks, err := StartTicks(id.PID)
	if err != nil {
		return fmt.Errorf("%w: pid %d is gone", ErrNotOurs, id.PID)
	}
	if ticks != id.StartTicks {
		return fmt.Errorf("%w: pid %d was reused", ErrNotOurs, id.PID)
	}
	if got := RunIDOf(id.PID); got != id.RunID {
		return fmt.Errorf("%w: pid %d belongs to run %q", ErrNotOurs, id.PID, got)
	}
	return nil
}

// Scan lists live processes carrying RunEnvKey started by node (any node
// when node is ""), keyed by run id.
func Scan(node ...string) (map[string]Identity, error) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	found := map[string]Identity{}
	boot := BootID()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		runID := RunIDOf(pid)
		if runID == "" {
			continue
		}
		ticks, err := StartTicks(pid)
		if err != nil {
			continue
		}
		owner := NodeOf(pid)
		if len(node) > 0 && node[0] != "" && owner != node[0] {
			continue
		}
		found[runID] = Identity{PID: pid, StartTicks: ticks, BootID: boot, RunID: runID, Node: owner}
	}
	return found, nil
}

// KillGroup signals the process group led by pid (processes are started with
// Setpgid, so the group id equals the leader's pid). If pid does not lead its
// own group, only pid is signalled — never someone else's group.
func KillGroup(pid int, sig syscall.Signal) error {
	if pid <= 1 {
		return errors.New("refusing to signal pid <= 1")
	}
	target := pid
	if pgid, err := syscall.Getpgid(pid); err == nil && pgid == pid {
		target = -pid
	}
	err := syscall.Kill(target, sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
