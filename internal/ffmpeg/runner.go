// Package ffmpeg wraps the FFmpeg and FFprobe binaries: capability detection,
// media probing, argument building, progress parsing and log handling.
//
// It never builds shell strings. Every command is an argument slice, and every
// user-controlled value that reaches a filter graph goes through the escaping
// helpers in escape.go.
package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
)

// Runner executes short-lived commands (probe, version, capability checks).
// Long-running encoders are managed by internal/process instead.
type Runner interface {
	Run(ctx context.Context, env []string, name string, args ...string) (stdout, stderr []byte, err error)
}

// ExecRunner runs commands with os/exec. The context controls the timeout.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if env != nil {
		cmd.Env = env
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() != nil {
		err = errors.Join(ErrTimeout, ctx.Err())
	}
	return out.Bytes(), errb.Bytes(), err
}

var (
	ErrTimeout     = errors.New("ffmpeg: command timed out")
	ErrNotFound    = errors.New("ffmpeg: binary not found")
	ErrInvalidSpec = errors.New("ffmpeg: invalid pipeline spec")
)
