package feeds

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestZipProblemEnforcesActualDecompressedLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("stops.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(bytes.Repeat([]byte("A"), 2048)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	m := &Module{maxUncompressed: 1024}
	if got := m.zipProblem(path); got != RejectTooLarge {
		t.Fatalf("zipProblem = %q, want %q", got, RejectTooLarge)
	}
	m.maxUncompressed = 4096
	if got := m.zipProblem(path); got != "" {
		t.Fatalf("zipProblem within limit = %q, want empty", got)
	}
}

func TestPruneDirRemovesOnlyUnprotectedOldZips(t *testing.T) {
	root := t.TempDir()
	feedDir := filepath.Join(root, "city1", "feed1")
	tmpDir := filepath.Join(root, "tmp")
	for _, d := range []string{feedDir, tmpDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	touch := func(p string, mod time.Time) {
		if err := os.WriteFile(p, []byte("zip"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	keepProtected := filepath.Join(feedDir, "aaa.zip")
	keepRelease := filepath.Join(feedDir, "bbb.zip")
	keepRecent := filepath.Join(feedDir, "ccc.zip")
	keepTmp := filepath.Join(tmpDir, "work.zip")
	stale := filepath.Join(feedDir, "ddd.zip")

	touch(keepProtected, oldTime)
	touch(keepRelease, oldTime)
	touch(keepRecent, time.Now())
	touch(keepTmp, oldTime)
	touch(stale, oldTime)

	removed, err := pruneDir(root,
		map[string]bool{filepath.Join("city1", "feed1", "aaa.zip"): true},
		map[string]bool{"bbb": true},
		time.Now().Add(-time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale file was not removed")
	}
	for _, p := range []string{keepProtected, keepRelease, keepRecent, keepTmp} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected %s to remain: %v", p, err)
		}
	}
}
