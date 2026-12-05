// Package process runs the outside tools: the validator, the engine commands and osmium.
package process

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

type Result struct {
	ExitCode int
	Output   string
	Error    string
}

// ErrTimeout means the process did not finish in time and was killed.
var ErrTimeout = errors.New("process timed out")

// Run starts path with args and waits at most timeout. A non-zero exit is not an error: read ExitCode.
func Run(ctx context.Context, path string, args []string, timeout time.Duration) (Result, error) {
	limit, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(limit, path, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	// The kill reaches the process's own children too, such as MOTIS under `transitloom engine import`.
	killGroup(cmd)
	// A child that escaped the kill may keep the pipes open; this bounds the wait after it.
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	result := Result{Output: out.String(), Error: errOut.String()}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if limit.Err() != nil {
		return result, ErrTimeout
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		result.ExitCode = exit.ExitCode()
		return result, nil
	}
	return result, err
}
