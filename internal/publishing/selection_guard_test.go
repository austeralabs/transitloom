package publishing

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/austeralabs/transitloom/internal/feeds"
)

func (f *fixture) checkedZip(name, source, extra string) *feeds.Check {
	f.t.Helper()
	path := source
	if source == feeds.SourcePanel || source == feeds.SourceUpload {
		path = filepath.Join(f.t.TempDir(), "feed.zip")
	}
	writeZip(f.t, path, extra)
	check, err := f.feeds.CheckRecorded(f.ctx, f.feed(name), path, source)
	if err != nil || check.Status != feeds.Accepted {
		f.t.Fatalf("checking %s: %+v, %v", name, check, err)
	}
	return check
}

func (f *fixture) latestCheck(name string) *feeds.Check {
	f.t.Helper()
	check, err := f.feeds.Latest(f.ctx, f.feed(name))
	if err != nil || check == nil {
		f.t.Fatalf("latest %s: %+v, %v", name, check, err)
	}
	return check
}

func (f *fixture) assertLive(checks ...*feeds.Check) {
	f.t.Helper()
	active, err := f.m.ActiveRelease(f.ctx, f.city)
	if err != nil || active == nil || len(active.Feeds) != len(checks) {
		f.t.Fatalf("active %+v, %v, want %d feeds", active, err, len(checks))
	}
	for _, file := range active.Feeds {
		id := f.feed(file.Name)
		if !slices.ContainsFunc(checks, func(c *feeds.Check) bool {
			return c.FeedID == id && c.SHA256 == file.Sha256
		}) {
			f.t.Fatalf("unexpected live file %+v", file)
		}
	}
}

func (f *fixture) writeRejectingValidator() {
	f.t.Helper()
	writeFile(f.t, f.cfg.ValidatorScript, `#!/bin/sh
if LC_ALL=C grep -aq 'reject.txt' "$1"; then
  echo '{"summary":{},"notices":[{"code":"foreign_key_violation","severity":"ERROR","totalNotices":1}]}' > "$2/report.json"
else
  echo '{"summary":{"feedInfo":{"feedServiceWindowEnd":"2999-12-31"}},"notices":[]}' > "$2/report.json"
fi
`, 0o755)
}

func (f *fixture) correction(reject bool) string {
	f.t.Helper()
	path := filepath.Join(f.t.TempDir(), "built.zip")
	if reject {
		writeZipFiles(f.t, path, map[string]string{"reject.txt": "bad"})
	} else {
		writeZip(f.t, path, "s4,Corrected,38.45,27.15")
	}
	return path
}

func TestRefreshDoesNotPublishUnapprovedPanelDraftWhileUpdatingHealthyAgency(t *testing.T) {
	f := setup(t)
	f.engine.set(func(e *fakeEngine) { e.feeds = []string{"feed0_", "feed1_"} })
	bus := f.checkedZip("bus", f.source, "")
	metroPath := filepath.Join(t.TempDir(), "metro.zip")
	metro := f.checkedZip("metro", metroPath, "s4,Metro,38.43,27.13")
	f.publish()
	f.editor.unpublished[bus.FeedID] = true
	f.checkedZip("bus", feeds.SourcePanel, "s4,Draft,38.44,27.14")
	f.resetCalls()
	if res := f.refresh(today); res[0].Outcome != RefreshUnchanged || len(f.callLog()) != 0 {
		t.Fatalf("draft triggered a build: %v", res)
	}
	f.assertLive(bus, metro)
	writeZip(t, metroPath, "s4,New,38.45,27.15")
	if res := f.refresh(today); res[0].Outcome != RefreshPublished {
		t.Fatalf("metro update: %v", res)
	}
	f.assertLive(bus, f.latestCheck("metro"))
}

func TestRefreshExcludesNewlyAddedUnapprovedPanelDraft(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.editor.unpublished[f.feed("tram")] = true
	f.checkedZip("tram", feeds.SourcePanel, "s4,Draft,38.44,27.14")
	if res := f.refresh(today); res[0].Outcome != RefreshUnchanged {
		t.Fatalf("draft triggered a build: %v", res)
	}
	f.writeSource("s4,New,38.45,27.15")
	if res := f.refresh(today); res[0].Outcome != RefreshPublished {
		t.Fatalf("bus update: %v", res)
	}
	f.assertLive(f.latestCheck("bus"))
}

func TestRefreshRebuildUsesLiveUploadInsteadOfCheckedDraft(t *testing.T) {
	f := setup(t)
	bus := f.checkedZip("bus", feeds.SourceUpload, "")
	f.publish()
	f.editor.unpublished[bus.FeedID] = true
	f.checkedZip("bus", feeds.SourcePanel, "s4,Draft,38.43,27.13")
	f.m.maxReleaseAge = 0
	if res := f.refresh(today); res[0].Outcome != RefreshPublished {
		t.Fatalf("expected an age-based rebuild: %+v", res)
	}
	f.assertLive(bus)
}

func TestRefreshKeepsLastRunningVersionWhenCorrectionsOnAcceptedRawFileAreRejected(t *testing.T) {
	f := setup(t)
	f.engine.set(func(e *fakeEngine) { e.feeds = []string{"feed0_", "feed1_"} })
	f.writeRejectingValidator()
	f.checkedZip("bus", f.source, "")
	bus := f.checkedZip("bus", feeds.SourcePanel, "s4,Previous,38.44,27.14")
	metroPath := filepath.Join(t.TempDir(), "metro.zip")
	metro := f.checkedZip("metro", metroPath, "")
	f.editor.edits[bus.FeedID] = 1
	f.publish()
	f.writeSource("s4,Raw,38.45,27.15")
	reject := true
	f.editor.buildFn = func(context.Context, string) (string, error) { return f.correction(reject), nil }

	f.resetCalls()
	if res := f.refresh(Today()); res[0].Outcome != RefreshUnchanged || len(f.callLog()) != 0 {
		t.Fatalf("rejected corrections triggered a build: %v", res)
	}
	history, err := f.feeds.History(f.ctx, bus.FeedID)
	if err != nil || len(history) < 2 || history[0].Source != feeds.SourcePanel || history[0].Status != feeds.Rejected ||
		history[1].Source != f.source || history[1].Status != feeds.Accepted {
		t.Fatalf("expected accepted source followed by rejected correction: %v, %v", history, err)
	}
	if msgs := f.alertMessages(t); !anyContains(msgs, "the source data was rejected") || anyContains(msgs, "leaving publishing") {
		t.Fatalf("alerts %v", msgs)
	}
	f.assertLive(bus, metro)

	writeZip(t, metroPath, "s4,Metro,38.47,27.17")
	if res := f.refresh(Today()); res[0].Outcome != RefreshPublished {
		t.Fatalf("metro update: %v", res)
	}
	metro = f.latestCheck("metro")
	f.assertLive(bus, metro)

	reject = false
	if res := f.refresh(Today()); res[0].Outcome != RefreshPublished {
		t.Fatalf("corrected update: %v", res)
	}
	fixed := f.latestCheck("bus")
	if fixed.Source != feeds.SourcePanel || fixed.SHA256 == bus.SHA256 {
		t.Fatalf("expected a new corrected file, got %+v", fixed)
	}
	f.assertLive(fixed, metro)
}

func TestRefreshKeepsActiveRawVersionWhenFirstCorrectionsAreRejectedAndExcludesNewRejectedDraft(t *testing.T) {
	f := setup(t)
	f.writeRejectingValidator()
	bus := f.checkedZip("bus", f.source, "")
	f.publish()
	tram := f.checkedZip("tram", filepath.Join(t.TempDir(), "tram.zip"), "")
	f.editor.edits[bus.FeedID], f.editor.edits[tram.FeedID] = 1, 1
	f.editor.buildFn = func(context.Context, string) (string, error) { return f.correction(true), nil }
	f.writeSource("s4,Changed,38.43,27.13")
	if res := f.refresh(today); res[0].Outcome != RefreshUnchanged {
		t.Fatalf("rejected updates: %v", res)
	}
	f.assertLive(bus)
}

func TestRejectedCorrectionStaysOutOfLaterPublish(t *testing.T) {
	f := setup(t)
	bus := f.checkedZip("bus", f.source, "")
	f.publish()
	f.editor.edits[bus.FeedID] = 1
	f.editor.buildFn = func(context.Context, string) (string, error) {
		path := filepath.Join(t.TempDir(), "bad.zip")
		writeFile(t, path, "invalid correction", 0o644)
		return path, nil
	}
	f.writeSource("s4,Changed,38.43,27.13")
	f.refresh(today)
	if latest := f.latestCheck("bus"); latest.Status != feeds.Rejected || latest.Source != feeds.SourcePanel {
		t.Fatalf("expected rejected correction, got %+v", latest)
	}
	if next := f.publish(); next.Status != StatusActive {
		t.Fatalf("manual publish: %+v", next)
	}
	f.assertLive(bus)
}

func TestRefreshAfterPanelCheckWithoutEditsUsesNewSource(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.checkedZip("bus", feeds.SourcePanel, "")
	f.writeSource("s4,New,38.43,27.13")
	if res := f.refresh(today); res[0].Outcome != RefreshPublished {
		t.Fatalf("a check without edits blocked refresh: %+v", res)
	}
	f.assertLive(f.latestCheck("bus"))
}

func TestRefreshSeesDraftStartedWhileBuildingCorrections(t *testing.T) {
	f := setup(t)
	bus := f.checkedZip("bus", f.source, "")
	f.publish()
	f.editor.edits[bus.FeedID] = 1
	f.editor.buildFn = func(_ context.Context, id string) (string, error) {
		f.editor.unpublished[id] = true
		return f.correction(false), nil
	}
	f.writeSource("s4,Changed,38.43,27.13")
	if res := f.refresh(today); res[0].Outcome != RefreshUnchanged {
		t.Fatalf("published an edit made during refresh: %+v", res)
	}
	if c := f.latestCheck("bus"); c.Source != feeds.SourcePanel || c.Status != feeds.Accepted {
		t.Fatalf("expected a checked draft: %+v", c)
	}
	f.assertLive(bus)
}
