//go:build unix

package process

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTimeoutKillsTheChildrenToo(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-lived")
	// The shell's child would write the marker after a second unless the timeout kills it with its parent.
	script := "(sleep 1; touch " + marker + ") & wait"
	res, err := Run(context.Background(), "/bin/sh", []string{"-c", script}, 200*time.Millisecond)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err %v, result %+v", err, res)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the child outlived the timeout")
	}
}

func TestExitCodeIsReported(t *testing.T) {
	res, err := Run(context.Background(), "/bin/sh", []string{"-c", "echo out; echo err >&2; exit 3"}, time.Second)
	if err != nil || res.ExitCode != 3 || res.Output != "out\n" || res.Error != "err\n" {
		t.Fatalf("%+v %v", res, err)
	}
}
