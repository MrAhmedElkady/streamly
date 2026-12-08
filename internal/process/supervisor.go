package process

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// Spec describes one process to start.
type Spec struct {
	RunID string
	Node  string // owner node id (STREAMLY_NODE)
	Path  string
	Args  []string
	Env   []string // full environment; RunEnvKey is appended automatically
	Dir   string
	// Stdout, when set, receives the process's stdout (fan-out pipelines).
	Stdout io.Writer
	// Stdin, when set, feeds the process (fan-out pushers).
	Stdin io.Reader
}

// Callbacks are invoked from supervisor goroutines; they must not block.
type Callbacks struct {
	OnStderrLine func(line string)
	// OnProgress receives raw lines written to fd 3 (FFmpeg -progress pipe:3).
	OnProgressLine func(line string)
}

// Exit describes how a process ended.
type Exit struct {
	Code      int
	Signal    string
	Requested bool // Stop() was called
	Err       error
	At        time.Time
}

// Handle is a running process.
type Handle struct {
	Identity Identity
	cmd      *exec.Cmd
	done     chan struct{}
	exit     Exit
	mu       sync.Mutex
	stopping bool
}

// Start launches the process in its own process group with fd 3 wired to a
// progress pipe, and starts goroutines that read stderr and progress.
func Start(spec Spec, cb Callbacks) (*Handle, error) {
	if spec.RunID == "" || spec.Path == "" {
		return nil, errors.New("process: run id and path are required")
	}
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Env = append(append([]string{}, spec.Env...), RunEnvKey+"="+spec.RunID)
	if spec.Node != "" {
		cmd.Env = append(cmd.Env, NodeEnvKey+"="+spec.Node)
	}
	cmd.Dir = spec.Dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: 0}
	cmd.Stdout = spec.Stdout
	cmd.Stdin = spec.Stdin

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	progR, progW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{progW} // becomes fd 3 in the child

	if err := cmd.Start(); err != nil {
		progR.Close()
		progW.Close()
		return nil, err
	}
	progW.Close() // the child holds its own copy

	id, err := Capture(cmd.Process.Pid, spec.RunID)
	if err != nil {
		id = Identity{PID: cmd.Process.Pid, RunID: spec.RunID, BootID: BootID()}
	}
	id.Node = spec.Node
	h := &Handle{Identity: id, cmd: cmd, done: make(chan struct{})}

	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		scanLines(stderr, cb.OnStderrLine)
	}()
	go func() {
		defer readers.Done()
		scanLines(progR, cb.OnProgressLine)
		progR.Close()
	}()
	go func() {
		readers.Wait() // drain output before Wait closes the pipes
		err := cmd.Wait()
		h.mu.Lock()
		h.exit = exitFrom(cmd, err, h.stopping)
		h.mu.Unlock()
		close(h.done)
	}()
	return h, nil
}

func scanLines(r io.Reader, fn func(string)) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if fn != nil {
			fn(sc.Text())
		}
	}
}

func exitFrom(cmd *exec.Cmd, err error, requested bool) Exit {
	e := Exit{Requested: requested, At: time.Now().UTC(), Err: err, Code: -1}
	if cmd.ProcessState != nil {
		e.Code = cmd.ProcessState.ExitCode()
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			e.Signal = ws.Signal().String()
		}
	}
	return e
}

// Done is closed when the process has exited and its output is drained.
func (h *Handle) Done() <-chan struct{} { return h.done }

// Exit returns the exit information; valid after Done is closed.
func (h *Handle) Exit() Exit {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.exit
}

// Stop sends SIGINT to the process group (FFmpeg finalizes outputs), then
// SIGKILL after grace. It blocks until the process is gone or ctx ends.
func (h *Handle) Stop(ctx context.Context, grace time.Duration) error {
	h.mu.Lock()
	h.stopping = true
	h.mu.Unlock()

	select {
	case <-h.done:
		return nil
	default:
	}
	_ = KillGroup(h.Identity.PID, syscall.SIGINT)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-h.done:
		return nil
	case <-timer.C:
		_ = KillGroup(h.Identity.PID, syscall.SIGKILL)
	case <-ctx.Done():
		_ = KillGroup(h.Identity.PID, syscall.SIGKILL)
	}
	select {
	case <-h.done:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("process did not exit after SIGKILL")
	}
}

// KillOrphan stops a process found by Scan after verifying its identity.
func KillOrphan(id Identity, grace time.Duration) error {
	if err := Verify(id); err != nil {
		return err
	}
	_ = KillGroup(id.PID, syscall.SIGINT)
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if Verify(id) != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return KillGroup(id.PID, syscall.SIGKILL)
}
