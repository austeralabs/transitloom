package publishing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
)

// refreshWith replaces the source with one that has an extra stop, then refreshes the city.
func (f *fixture) refreshWith(extraStop string) []RefreshResult {
	f.t.Helper()
	f.writeSource(extraStop)
	return f.refresh(today)
}

func (f *fixture) refresh(day time.Time) []RefreshResult {
	f.t.Helper()
	res, err := f.m.RefreshAll(f.ctx, day)
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func (f *fixture) alertMessages(t *testing.T) []string {
	t.Helper()
	alerts, err := f.m.Recent(f.ctx, f.city, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range alerts {
		out = append(out, a.Message)
	}
	return out
}

func anyContains(list []string, part string) bool {
	for _, v := range list {
		if strings.Contains(v, part) {
			return true
		}
	}
	return false
}

func TestRollbackReturnsToTheExactPreviousDataAndHoldsIt(t *testing.T) {
	f := setup(t)
	good := f.publishFromSource()
	goodSha := good.Feeds[0].Sha256
	f.resetCalls()
	res := f.refreshWith(" s4,Kötü,38.43,27.13")
	if len(res) != 1 || res[0].Outcome != RefreshPublished {
		t.Fatalf("refresh %+v", res)
	}
	bad, err := f.m.ActiveRelease(f.ctx, f.city)
	if err != nil || bad == nil || bad.Feeds[0].Sha256 == goodSha {
		t.Fatalf("active %+v %v", bad, err)
	}
	f.resetCalls()

	rolled, err := f.m.Rollback(f.ctx, f.city, today)
	if err != nil {
		t.Fatal(err)
	}

	if rolled.Status != StatusActive || !rolled.Pinned || len(rolled.Feeds) != 1 || rolled.Feeds[0].Sha256 != goodSha {
		t.Fatalf("rolled back %+v", rolled)
	}
	if got := strings.Join(f.callLog(), " "); got != "import start stop "+bad.EngineName {
		t.Fatalf("calls %q", got)
	}
	if got := f.releaseStatus(bad.ID); got != StatusRolledBack {
		t.Fatalf("bad status %s", got)
	}

	// The nightly run must not put the bad data straight back.
	f.resetCalls()
	res = f.refresh(today)
	if len(res) != 1 || res[0].Outcome != RefreshHeld || len(f.callLog()) != 0 {
		t.Fatalf("refresh after rollback %+v calls %v", res, f.callLog())
	}
	if !anyContains(f.alertMessages(t), "Automatic publishing is stopped") {
		t.Fatalf("no held alert: %v", f.alertMessages(t))
	}

	manual, err := f.m.Publish(f.ctx, f.city, f.mapPath, today)
	if err != nil {
		t.Fatal(err)
	}
	if manual.Pinned || manual.Feeds[0].Sha256 == goodSha {
		t.Fatalf("manual publish %+v", manual)
	}
	if res = f.refresh(today); res[0].Outcome != RefreshUnchanged {
		t.Fatalf("after manual publish %+v", res)
	}
}

func TestRollingBackTwiceGoesFurtherBackNotForwardToTheBadData(t *testing.T) {
	f := setup(t)
	first := f.publishFromSource()
	f.refreshWith(" s4,İkinci,38.43,27.13")
	f.refreshWith(" s4,Üçüncü,38.44,27.14")

	if _, err := f.m.Rollback(f.ctx, f.city, today); err != nil {
		t.Fatal(err)
	}
	again, err := f.m.Rollback(f.ctx, f.city, today)
	if err != nil {
		t.Fatal(err)
	}

	if again.Status != StatusActive || again.Feeds[0].Sha256 != first.Feeds[0].Sha256 {
		t.Fatalf("second rollback %+v", again)
	}
}

func TestRollbackStillWorksAfterManyReleasesWithTheSameData(t *testing.T) {
	f := setup(t)
	good := f.publishFromSource()
	f.refreshWith(" s4,Kötü,38.43,27.13")
	for range 6 {
		f.publish()
	}
	unused := f.addCheck("bus", feeds.Accepted, nil)
	f.addCheck("bus", feeds.Accepted, nil)
	old := time.Now().Add(-2 * time.Hour)
	var unusedPath string
	err := filepath.WalkDir(f.cfg.FeedsDir(), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() == unused+".zip" {
			unusedPath = path
		}
		return os.Chtimes(path, old, old)
	})
	if err != nil {
		t.Fatal(err)
	}

	f.m.pruneOldFeedFiles(f.ctx)
	if _, err := os.Stat(unusedPath); !os.IsNotExist(err) {
		t.Fatalf("an unused file was kept: %v", err)
	}
	rolled, err := f.m.Rollback(f.ctx, f.city, today)
	if err != nil {
		t.Fatal(err)
	}
	if rolled.Status != StatusActive || rolled.Feeds[0].Sha256 != good.Feeds[0].Sha256 {
		t.Fatalf("rolled back %+v", rolled)
	}
}

func TestRollbackWithoutAnEarlierReleaseChangesNothing(t *testing.T) {
	f := setup(t)
	rel, err := f.m.Rollback(f.ctx, f.city, today)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Error != errNoPreviousRelease {
		t.Fatalf("empty city: %+v", rel)
	}

	only := f.publishFromSource()
	f.resetCalls()
	rel, err = f.m.Rollback(f.ctx, f.city, today)
	if err != nil {
		t.Fatal(err)
	}

	if rel.Error != errNoPreviousRelease || len(f.callLog()) != 0 {
		t.Fatalf("rollback %+v calls %v", rel, f.callLog())
	}
	if f.cityEngine() != f.engine.srv.URL || f.releaseStatus(only.ID) != StatusActive {
		t.Fatalf("city on %s, release %s", f.cityEngine(), f.releaseStatus(only.ID))
	}
}

func TestFailedRollbackKeepsTheRunningRelease(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.refreshWith(" s4,Kötü,38.43,27.13")
	running, err := f.m.ActiveRelease(f.ctx, f.city)
	if err != nil || running == nil {
		t.Fatalf("active %v", err)
	}
	f.writeScript(1, f.engine.srv.URL)
	f.resetCalls()

	rel, err := f.m.Rollback(f.ctx, f.city, today)
	if err != nil {
		t.Fatal(err)
	}

	if rel.Error != errImportFailed {
		t.Fatalf("rollback %+v", rel)
	}
	if hasPrefix(f.callLog(), "stop "+running.EngineName) {
		t.Fatalf("running engine stopped: %v", f.callLog())
	}
	if f.releaseStatus(running.ID) != StatusActive {
		t.Fatalf("running release is %s", f.releaseStatus(running.ID))
	}
}

func TestRefreshWarnsWhenPublishedDataIsAboutToEnd(t *testing.T) {
	f := setup(t)
	f.publishFromSource()

	res := f.refresh(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))

	if len(res) != 1 || res[0].Outcome != RefreshUnchanged {
		t.Fatalf("refresh %+v", res)
	}
	if msgs := f.alertMessages(t); len(msgs) != 1 || !strings.Contains(msgs[0], "bus") || !strings.Contains(msgs[0], "2026-12-31") {
		t.Fatalf("alerts %v", msgs)
	}
	sent := f.hook.sent()
	if len(sent) != 1 || !strings.Contains(sent[0], "2026-12-31") || !strings.Contains(sent[0], "Transitloom (Test):") {
		t.Fatalf("webhook got %v", sent)
	}
}

func TestRefreshStaysQuietWhenAllIsWell(t *testing.T) {
	f := setup(t)
	f.publishFromSource()

	res := f.refresh(today)

	if len(res) != 1 || res[0].Outcome != RefreshUnchanged {
		t.Fatalf("refresh %+v", res)
	}
	if msgs := f.alertMessages(t); len(msgs) != 0 || len(f.hook.sent()) != 0 {
		t.Fatalf("alerts %v, webhook %v", msgs, f.hook.sent())
	}
}

func TestRefreshWarnsWhenTheSourceTurnsBadAndWhenPublishingFails(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	writeFile(t, f.source, "<!doctype html>", 0o644)

	f.refresh(Today())
	if !anyContains(f.alertMessages(t), "the source data was rejected") {
		t.Fatalf("no rejection alert: %v", f.alertMessages(t))
	}

	f.writeSource(" s4,Yeni,38.43,27.13")
	f.writeScript(1, f.engine.srv.URL)
	res := f.refresh(today)
	if len(res) != 1 || res[0].Outcome != RefreshPublishFailed || res[0].Detail != errImportFailed {
		t.Fatalf("refresh %+v", res)
	}
	if !anyContains(f.alertMessages(t), "import_failed") {
		t.Fatalf("no failure alert: %v", f.alertMessages(t))
	}
}

func TestRefreshWarnsWhenNoDataIsLeft(t *testing.T) {
	f := setup(t)
	f.publishFromSource()

	res := f.refresh(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))

	if len(res) != 1 || res[0].Outcome != RefreshNoPublishableFeeds {
		t.Fatalf("refresh %+v", res)
	}
	if !anyContains(f.alertMessages(t), "No valid data is left to publish") {
		t.Fatalf("alerts %v", f.alertMessages(t))
	}
}

func TestBrokenWebhookDoesNotStopTheRefreshOrLoseTheAlert(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.hook.setFail(true)

	res := f.refresh(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))

	if len(res) != 1 || res[0].Outcome != RefreshUnchanged {
		t.Fatalf("refresh %+v", res)
	}
	if len(f.alertMessages(t)) == 0 {
		t.Fatal("alert lost")
	}
}

func TestAnotherRunningRefreshIsNotJoined(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	holder, err := f.pool.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(f.ctx, `SELECT pg_advisory_lock($1)`, refreshLockKey); err != nil {
		t.Fatal(err)
	}

	if res := f.refresh(today); len(res) != 0 {
		t.Fatalf("refresh joined: %+v", res)
	}
}

func TestSchedulerPicksTheNextDailyTime(t *testing.T) {
	cases := []struct{ now, want string }{
		{"2026-11-03T03:00:00+03:00", "2026-11-03T04:00:00+03:00"},
		{"2026-11-03T04:00:00+03:00", "2026-11-04T04:00:00+03:00"},
		{"2026-11-03T22:15:00+03:00", "2026-11-04T04:00:00+03:00"},
	}
	for _, c := range cases {
		now, err := time.Parse(time.RFC3339, c.now)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := time.Parse(time.RFC3339, c.want)
		if got := nextRun(now, 4, 0); !got.Equal(want) {
			t.Fatalf("next run after %s is %s, want %s", c.now, got, c.want)
		}
	}
}

func TestRefreshRechecksFeedsButDoesNotRebuildWhenNothingChanged(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.resetCalls()

	res := f.refresh(today)

	if len(res) != 1 || res[0].Outcome != RefreshUnchanged || len(f.callLog()) != 0 {
		t.Fatalf("refresh %+v calls %v", res, f.callLog())
	}
	var checks int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM feeds.checks`).Scan(&checks); err != nil || checks != 2 {
		t.Fatalf("checks %d %v", checks, err)
	}
}

func TestRefreshPublishesChangedDataFromTheSameMap(t *testing.T) {
	f := setup(t)
	first := f.publishFromSource()
	f.resetCalls()

	res := f.refreshWith(" s4,Yeni,38.43,27.13")

	if len(res) != 1 || res[0].Outcome != RefreshPublished {
		t.Fatalf("refresh %+v", res)
	}
	if got := strings.Join(f.callLog(), " "); got != "import start stop "+first.EngineName {
		t.Fatalf("calls %q", got)
	}
	active, err := f.m.ActiveRelease(f.ctx, f.city)
	if err != nil || active == nil || active.ID == first.ID || active.MapPath != f.mapPath {
		t.Fatalf("active %+v %v", active, err)
	}
}

func TestRefreshLeavesAFeedWithDraftEditsUntouched(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.editor.unpublished[f.feed("bus")] = true
	f.resetCalls()

	res := f.refreshWith(" s4,Yeni,38.43,27.13")

	if len(res) != 1 || res[0].Outcome != RefreshUnchanged || len(f.callLog()) != 0 {
		t.Fatalf("refresh %+v calls %v", res, f.callLog())
	}
}

func TestRefreshKeepsTheEngineWhenNewDataIsRejected(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	writeFile(t, f.source, "<!doctype html>", 0o644)
	f.resetCalls()

	res := f.refresh(today)

	if len(res) != 1 || res[0].Outcome != RefreshUnchanged || len(f.callLog()) != 0 {
		t.Fatalf("refresh %+v calls %v", res, f.callLog())
	}
}

func TestRefreshRebuildsAnOldEngineEvenWithUnchangedData(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	if _, err := f.pool.Exec(f.ctx, `UPDATE publishing.releases SET created_at = now() - interval '31 days'`); err != nil {
		t.Fatal(err)
	}

	res := f.refresh(today)

	if len(res) != 1 || res[0].Outcome != RefreshPublished {
		t.Fatalf("refresh %+v", res)
	}
}

func TestRefreshLeavesTheEngineRunningWhenAllDataHasEnded(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.resetCalls()

	res := f.refresh(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))

	if len(res) != 1 || res[0].Outcome != RefreshNoPublishableFeeds || len(f.callLog()) != 0 {
		t.Fatalf("refresh %+v calls %v", res, f.callLog())
	}
	if f.cityEngine() != f.engine.srv.URL {
		t.Fatalf("city moved to %s", f.cityEngine())
	}
}

func TestRefreshReportsAFailedPublishAndKeepsTheCityOnItsEngine(t *testing.T) {
	f := setup(t)
	first := f.publishFromSource()
	f.writeScript(1, f.engine.srv.URL)
	f.resetCalls()

	res := f.refreshWith(" s4,Yeni,38.43,27.13")

	if len(res) != 1 || res[0].Outcome != RefreshPublishFailed || res[0].Detail != errImportFailed {
		t.Fatalf("refresh %+v", res)
	}
	if f.cityEngine() != f.engine.srv.URL || hasPrefix(f.callLog(), "stop "+first.EngineName) {
		t.Fatalf("city on %s, calls %v", f.cityEngine(), f.callLog())
	}
}

func TestRefreshIgnoresCitiesThatWereNeverPublished(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)

	if res := f.refresh(today); len(res) != 0 {
		t.Fatalf("refresh %+v", res)
	}
}

func TestRepublishRebuildsTheActiveReleaseEvenWithUnchangedData(t *testing.T) {
	f := setup(t)
	first := f.publishFromSource()
	f.resetCalls()

	res, err := f.m.RepublishAll(f.ctx, today)
	if err != nil {
		t.Fatal(err)
	}

	if len(res) != 1 || res[0].Outcome != RefreshPublished {
		t.Fatalf("republish %+v", res)
	}
	if got := strings.Join(f.callLog(), " "); got != "import start stop "+first.EngineName {
		t.Fatalf("calls %q", got)
	}
}

func TestRepublishSkipsCitiesWithoutARelease(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)

	res, err := f.m.RepublishAll(f.ctx, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 || len(f.callLog()) != 0 {
		t.Fatalf("republish %+v calls %v", res, f.callLog())
	}
}

func TestRepublishReportsAFailedBuildAndKeepsTheCityOnItsEngine(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.writeScript(1, f.engine.srv.URL)

	res, err := f.m.RepublishAll(f.ctx, today)
	if err != nil {
		t.Fatal(err)
	}

	if len(res) != 1 || res[0].Outcome != RefreshPublishFailed || res[0].Detail != errImportFailed {
		t.Fatalf("republish %+v", res)
	}
	if f.cityEngine() != f.engine.srv.URL {
		t.Fatalf("city moved to %s", f.cityEngine())
	}
}

func TestRepublishKeepsARolledBackCityOnItsDataAndHeld(t *testing.T) {
	f := setup(t)
	f.publishFromSource()
	f.refreshWith(" s4,Kötü,38.43,27.13")
	rolled, err := f.m.Rollback(f.ctx, f.city, today)
	if err != nil || !rolled.Pinned {
		t.Fatalf("rollback %+v %v", rolled, err)
	}

	res, err := f.m.RepublishAll(f.ctx, today)
	if err != nil {
		t.Fatal(err)
	}

	if len(res) != 1 || res[0].Outcome != RefreshPublished {
		t.Fatalf("republish %+v", res)
	}
	active, err := f.m.ActiveRelease(f.ctx, f.city)
	if err != nil || active == nil || !active.Pinned || active.ID == rolled.ID || active.Feeds[0].Sha256 != rolled.Feeds[0].Sha256 {
		t.Fatalf("active %+v %v", active, err)
	}
}

func TestTidyEnginesReportsAFailedEngineList(t *testing.T) {
	f := setup(t)
	// The list command fails, which must be reported, not guessed at.
	writeFile(t, f.script, "#!/bin/sh\nexit 3\n", 0o755)
	if err := f.m.TidyEngines(context.Background()); err == nil {
		t.Fatal("no error for a failed list")
	}
}

func TestRefreshKeepsCalendarGapsVisibleUntilResolved(t *testing.T) {
	f := setup(t)
	yesterday := today.AddDate(0, 0, -1)
	for _, name := range []string{"Current A", "Current B"} {
		f.addCheck(name, feeds.Accepted, nil)
	}
	for _, name := range []string{"Ended A", "Ended B", "Unknown"} {
		f.addCheck(name, feeds.Accepted, &yesterday)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE feeds.checks SET checked_for_date = $1,
		status = 'rejected', rejection_code = 'validation_failed', service_end = NULL WHERE feed_id = $2`,
		yesterday, f.feed("Unknown")); err != nil {
		t.Fatal(err)
	}
	active := &Release{CityID: f.city}
	messages := func() []string {
		t.Helper()
		sel, err := f.feeds.Publishable(f.ctx, f.city, today)
		if err != nil {
			t.Fatal(err)
		}
		msgs, err := f.m.refreshMessages(f.ctx, active, RefreshResult{}, &sel, today)
		if err != nil {
			t.Fatal(err)
		}
		return msgs
	}
	if got := messages(); len(got) != 3 || !anyContains(got, "Ended A") || !anyContains(got, "Ended B") || !anyContains(got, "Unknown") {
		t.Fatalf("expected all three excluded calendars, got %v", got)
	}
	for _, name := range []string{"Ended A", "Ended B", "Unknown"} {
		f.addCheck(name, feeds.Accepted, nil)
	}
	if got := messages(); len(got) != 0 {
		t.Fatalf("stale reminders after recovery: %v", got)
	}
}
