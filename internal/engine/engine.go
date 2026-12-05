//go:build unix

// Package engine runs MOTIS engines as processes on this machine, one per release folder. Each engine runs under
// a small supervisor (`transitloom engine run`) that holds a lock on the folder while it lives, starts MOTIS again
// when it crashes, and stops it on SIGTERM. The lock, not a process id, tells whether an engine runs: the kernel
// drops it with its holder, so a restarted machine or container leaves nothing stale behind.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// NamePrefix starts every engine's name; the rest is its release folder's name.
const NamePrefix = "transitloom-engine-"

const (
	lockFile = "engine.lock"
	// PortFile holds the port the release's config.yml gives MOTIS, written with the config.
	PortFile = "port"
	logFile  = "engine.log"

	stopWait = 15 * time.Second
)

// restartWait is the pause before MOTIS is started again after a crash; tests shorten it.
var restartWait = 5 * time.Second

// Engines finds the MOTIS program and the release folders.
type Engines struct {
	// Motis is the MOTIS program.
	Motis string
	// ReleasesDir holds one folder per release; an engine's name ends with its folder's name.
	ReleasesDir string
	// Self is this program, which runs the supervisor.
	Self string
}

func (e Engines) dirOf(name string) (string, error) {
	base, ok := strings.CutPrefix(name, NamePrefix)
	if !ok || base == "" || strings.ContainsAny(base, `/\.`) {
		return "", fmt.Errorf("not an engine name: %q", name)
	}
	return filepath.Join(e.ReleasesDir, base), nil
}

// Import builds the engine's data from the folder's config.yml into its data folder.
func (e Engines) Import(ctx context.Context, name string) error {
	dir, err := e.dirOf(name)
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(dir, "import.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.CommandContext(ctx, e.Motis, "import", "-c", filepath.Join(dir, "config.yml"), "-d", filepath.Join(dir, "data"))
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, log, log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("motis import: %w; see %s", err, filepath.Join(dir, "import.log"))
	}
	return nil
}

// Start starts the engine's supervisor unless it already runs, and returns the engine's address.
func (e Engines) Start(name string) (string, error) {
	dir, err := e.dirOf(name)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(dir, PortFile))
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return "", fmt.Errorf("bad port file: %w", err)
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	if running(dir) {
		return url, nil
	}
	log, err := os.OpenFile(filepath.Join(dir, logFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", err
	}
	defer log.Close()
	cmd := exec.Command(e.Self, "engine", "run", name)
	// Its own session and output, so it outlives this command and holds none of its caller's pipes open.
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	_ = cmd.Process.Release()
	// Wait for its lock, so that a list right after this sees the engine.
	for deadline := time.Now().Add(5 * time.Second); !running(dir); {
		if time.Now().After(deadline) {
			return "", errors.New("the engine supervisor did not start; see " + filepath.Join(dir, logFile))
		}
		time.Sleep(50 * time.Millisecond)
	}
	return url, nil
}

// Run supervises the engine until ctx ends: MOTIS is started again after a crash. It returns at once when another
// supervisor already runs the engine.
func (e Engines) Run(ctx context.Context, name string) error {
	dir, err := e.dirOf(name)
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if !takeLock(lock) {
		return nil
	}
	if err := lock.Truncate(0); err != nil {
		return err
	}
	if _, err := lock.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0); err != nil {
		return err
	}
	for {
		cmd := exec.Command(e.Motis, "server", "-d", filepath.Join(dir, "data"))
		cmd.Dir, cmd.Stdout, cmd.Stderr = dir, os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-ctx.Done():
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(stopWait - 5*time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
			return nil
		case err := <-done:
			slog.Error("engine stopped; starting it again", "engine", name, "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(restartWait):
		}
	}
}

// Stop stops the engine's supervisor and waits until it has gone. An engine that does not run is no error.
func (e Engines) Stop(name string) error {
	dir, err := e.dirOf(name)
	if err != nil {
		return err
	}
	if !running(dir) {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, lockFile))
	if err != nil {
		return err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 {
		return fmt.Errorf("no supervisor process id in %s", filepath.Join(dir, lockFile))
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	for deadline := time.Now().Add(stopWait); running(dir); {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			time.Sleep(time.Second)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if running(dir) {
		return errors.New("the engine did not stop: " + name)
	}
	return nil
}

// List returns the names of the engines that run.
func (e Engines) List() ([]string, error) {
	entries, err := os.ReadDir(e.ReleasesDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() && running(filepath.Join(e.ReleasesDir, entry.Name())) {
			out = append(out, NamePrefix+entry.Name())
		}
	}
	return out, nil
}

// takeLock takes the folder's lock. A few tries, because running holds it for a moment while it checks.
func takeLock(f *os.File) bool {
	for try := 0; try < 20; try++ {
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// running reports whether a supervisor holds the folder's lock.
func running(dir string) bool {
	f, err := os.Open(filepath.Join(dir, lockFile))
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}
