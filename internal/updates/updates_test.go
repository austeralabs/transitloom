package updates

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

const releasesJSON = `[
 {"tag_name":"v0.3.0","name":"Third","body":"notes 3","html_url":"https://github.com/x/releases/3","published_at":"2026-12-01T00:00:00Z"},
 {"tag_name":"v0.10.0","name":"Tenth","body":"notes 10","html_url":"https://github.com/x/releases/10","published_at":"2026-12-02T00:00:00Z"},
 {"tag_name":"v0.4.0-rc.1","name":"rc","prerelease":true},
 {"tag_name":"v0.5.0","name":"draft","draft":true},
 {"tag_name":"v0.2.0","name":"Current"},
 {"tag_name":"v0.1.0","name":"Older"},
 {"tag_name":"latest","name":"not a release"}
]`

func newModule(t *testing.T) (*Module, time.Time) {
	t.Helper()
	old := Version
	Version = "0.2.0"
	t.Cleanup(func() { Version = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(releasesJSON)) }))
	t.Cleanup(srv.Close)
	now := time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC)
	m := &Module{dir: t.TempDir(), enabled: true, releasesURL: srv.URL, client: srv.Client(), now: func() time.Time { return now }}
	m.check(context.Background())
	return m, now
}

func heartbeat(t *testing.T, m *Module, at time.Time) {
	t.Helper()
	path := filepath.Join(m.dir, "updater")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyNewerPublishedReleasesNewestFirst(t *testing.T) {
	m, _ := newModule(t)
	st := m.Status()
	if st.CheckFailed || st.CheckedAt == nil {
		t.Fatalf("check failed: %+v", st)
	}
	var got []string
	for _, r := range st.Releases {
		got = append(got, r.Version)
	}
	if len(got) != 2 || got[0] != "0.10.0" || got[1] != "0.3.0" {
		t.Fatalf("releases = %v, want [0.10.0 0.3.0]", got)
	}
}

func TestPlanWritesTheRequestOnlyForANewerReleaseWithAnUpdater(t *testing.T) {
	m, now := newModule(t)
	var refused ErrRefused
	if err := m.Plan("0.3.0", "now"); !errors.As(err, &refused) {
		t.Fatalf("without an updater: %v", err)
	}
	heartbeat(t, m, now.Add(-time.Minute))
	for _, v := range []string{"0.1.0", "0.2.0", "0.4.0-rc.1", "0.3.0 99", "../x"} {
		if err := m.Plan(v, "now"); !errors.As(err, &refused) {
			t.Fatalf("Plan(%q) = %v, want refused", v, err)
		}
	}
	if err := m.Plan("0.3.0", "someday"); !errors.As(err, &refused) {
		t.Fatalf("unknown time: %v", err)
	}
	if err := m.Plan("0.3.0", "tonight"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(m.dir, "request"))
	want := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	if string(b) != "0.3.0 "+strconv.FormatInt(want.Unix(), 10)+"\n" {
		t.Fatalf("request = %q", b)
	}
	if r := m.Status().Request; r == nil || r.Version != "0.3.0" || !r.At.Equal(want) {
		t.Fatalf("status request = %+v", r)
	}
	if err := m.Plan("0.10.0", "now"); !errors.As(err, &refused) {
		t.Fatalf("second plan: %v", err)
	}
	if err := m.Cancel(); err != nil {
		t.Fatal(err)
	}
	if m.Status().Request != nil {
		t.Fatal("the request is still there after cancel")
	}
}

func TestStaleUpdaterAndRunningUpdate(t *testing.T) {
	m, now := newModule(t)
	heartbeat(t, m, now.Add(-10*time.Minute))
	if m.Status().Updater {
		t.Fatal("an updater silent for 10 minutes counts as running")
	}
	heartbeat(t, m, now)
	status := `{"state":"running","step":"backup","from":"0.2.0","to":"0.3.0","updatedAt":"2026-12-05T13:59:00Z"}`
	if err := os.WriteFile(filepath.Join(m.dir, "status.json"), []byte(status), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := m.Status().Progress; p == nil || p.Step != "backup" {
		t.Fatalf("progress = %+v", p)
	}
	var refused ErrRefused
	if err := m.Plan("0.3.0", "now"); !errors.As(err, &refused) {
		t.Fatalf("plan while running: %v", err)
	}
	if err := m.Cancel(); !errors.As(err, &refused) {
		t.Fatalf("cancel while running: %v", err)
	}
}

func TestNextAt(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 12, 5, 1, 59, 0, 0, loc), time.Date(2026, 12, 5, 2, 0, 0, 0, loc)},
		{time.Date(2026, 12, 5, 2, 0, 0, 0, loc), time.Date(2026, 12, 6, 2, 0, 0, 0, loc)},
		{time.Date(2026, 12, 31, 23, 0, 0, 0, loc), time.Date(2027, 1, 1, 2, 0, 0, 0, loc)},
	}
	for _, c := range cases {
		if got := nextAt(c.now, 2); !got.Equal(c.want) {
			t.Errorf("nextAt(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}

func TestParse(t *testing.T) {
	for _, s := range []string{"dev", "1.2", "1.2.3.4", "01.2.3", "1.-2.3", "v1.2.3", "1.2.3-rc.1", ""} {
		if _, ok := parse(s); ok {
			t.Errorf("parse(%q) accepted", s)
		}
	}
	a, _ := parse("0.10.0")
	b, _ := parse("0.9.9")
	if !newer(a, b) || newer(b, a) {
		t.Fatal("0.10.0 must be newer than 0.9.9")
	}
}
