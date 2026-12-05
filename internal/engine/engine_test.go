//go:build unix

package engine

import (
	"context"
	"os"
	osexec "os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for `transitloom engine run`, which Start runs as its supervisor.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "engine" && os.Args[2] == "run" {
		restartWait = 100 * time.Millisecond
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
		defer stop()
		e := Engines{Motis: os.Getenv("FAKE_MOTIS"), ReleasesDir: os.Getenv("FAKE_RELEASES")}
		if err := e.Run(ctx, os.Args[3]); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeMotis imports by making the data folder and serves by sleeping; every server start is counted.
const fakeMotis = `#!/bin/sh
case "$1" in
  import) mkdir -p "$5" ;;
  server) echo start >> starts; exec sleep 600 ;;
esac
`

func setup(t *testing.T) (Engines, string) {
	t.Helper()
	releases := t.TempDir()
	motis := filepath.Join(t.TempDir(), "motis")
	if err := os.WriteFile(motis, []byte(fakeMotis), 0o755); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_MOTIS", motis)
	t.Setenv("FAKE_RELEASES", releases)
	dir := filepath.Join(releases, "abc123")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, PortFile), []byte("41000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Engines{Motis: motis, ReleasesDir: releases, Self: self}, dir
}

func starts(dir string) int {
	raw, _ := os.ReadFile(filepath.Join(dir, "starts"))
	return strings.Count(string(raw), "start")
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestEngineLifecycle(t *testing.T) {
	e, dir := setup(t)
	name := NamePrefix + "abc123"

	if err := e.Import(context.Background(), name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data")); err != nil {
		t.Fatal("import made no data folder")
	}

	url, err := e.Start(name)
	if err != nil || url != "http://127.0.0.1:41000" {
		t.Fatalf("start: %q %v", url, err)
	}
	t.Cleanup(func() { _ = e.Stop(name) })
	if list, _ := e.List(); len(list) != 1 || list[0] != name {
		t.Fatalf("list %v", list)
	}
	waitFor(t, "the first server start", func() bool { return starts(dir) == 1 })

	// Starting again changes nothing: the lock shows it runs.
	if _, err := e.Start(name); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := starts(dir); n != 1 {
		t.Fatalf("a second start ran MOTIS again: %d starts", n)
	}

	// A crashed server is started again by its supervisor.
	if err := osexec.Command("pkill", "-f", "sleep 600").Run(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the restart after a crash", func() bool { return starts(dir) == 2 })

	if err := e.Stop(name); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.List(); len(list) != 0 {
		t.Fatalf("still listed after stop: %v", list)
	}
	if err := e.Stop(name); err != nil {
		t.Fatalf("stopping a stopped engine: %v", err)
	}
}

func TestNamesOutsideTheReleasesAreRefused(t *testing.T) {
	e, _ := setup(t)
	for _, name := range []string{"abc123", NamePrefix, NamePrefix + "../x", NamePrefix + "a/b"} {
		if _, err := e.Start(name); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}
