package feeds

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

const cleanReport = `{"summary":{"feedInfo":{"feedServiceWindowStart":"2026-01-01","feedServiceWindowEnd":"2999-12-31"}},"notices":[]}`

func newModule(t *testing.T, validator string) *Module {
	t.Helper()
	m := New(dbtest.New(t, Migrations()), config.Config{DataDir: t.TempDir(), ValidatorScript: validator})
	// The test servers listen on loopback, which the real client refuses.
	m.client = &http.Client{}
	return m
}

func TestDownloadRefusesNonPublicAddresses(t *testing.T) {
	var asked bool
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer srv.Close()
	m := New(dbtest.New(t, Migrations()), config.Config{DataDir: t.TempDir(), ValidatorScript: "/nonexistent/validator"})
	feed := createFeed(t, m, ids.New(), "bus")
	c, err := m.Check(context.Background(), feed.ID, srv.URL+"/gtfs.zip")
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectDownloadFailed || asked {
		t.Fatalf("a loopback address was requested: %+v", c)
	}
}

// script writes a validator stand-in whose body runs with the arguments zip, output directory and date.
func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "validator.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// reportValidator stands in for the GTFS validator and writes report as its report.json.
func reportValidator(t *testing.T, report string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	return script(t, `cp "`+path+`" "$2/report.json"`)
}

func zipFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "feed.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("agency.txt")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("agency_id,agency_name\na1,Test\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func createFeed(t *testing.T, m *Module, cityID, name string) *Feed {
	t.Helper()
	f, err := m.Create(context.Background(), cityID, name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestValidFeedIsAcceptedAndStoredUnderItsHash(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, reportValidator(t, cleanReport))
	city := ids.New()
	feed := createFeed(t, m, city, "bus")

	c, err := m.Check(ctx, feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != Accepted || c.RejectionCode != "" || len(c.Findings) != 0 {
		t.Fatalf("check %+v", c)
	}
	if day(c.ServiceStart) != "2026-01-01" || day(c.ServiceEnd) != "2999-12-31" {
		t.Fatalf("service window %s – %s", day(c.ServiceStart), day(c.ServiceEnd))
	}
	if c.StoredPath != filepath.Join(city, feed.ID, c.SHA256+".zip") {
		t.Fatalf("stored at %s", c.StoredPath)
	}
	if _, err := os.Stat(filepath.Join(m.dir, c.StoredPath)); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(filepath.Join(m.dir, "tmp")); len(entries) != 0 {
		t.Fatalf("work directories left behind: %d", len(entries))
	}
	if !c.CheckedForDate.Equal(today()) {
		t.Fatalf("checked for %v", c.CheckedForDate)
	}
}

func TestFeedWithoutServiceInTheComingWeekIsRejectedAlthoughTheValidatorOnlyWarns(t *testing.T) {
	m := newModule(t, reportValidator(t, `{"summary":{"feedInfo":{"feedServiceWindowStart":"2026-01-01","feedServiceWindowEnd":"2026-12-31"}},"notices":[{"code":"trip_coverage_not_active_for_next7_days","severity":"WARNING","totalNotices":1,"sampleNotices":[]}]}`))
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != Rejected || c.RejectionCode != RejectValidationFailed {
		t.Fatalf("check %+v", c)
	}
	if len(c.Findings) != 1 || c.Findings[0].Code != noServiceSoon || c.Findings[0].Severity != "WARNING" {
		t.Fatalf("findings %+v", c.Findings)
	}
	if c.StoredPath == "" {
		t.Fatal("a rejected file is kept for the panel to correct")
	}
}

func TestStopTimeWithMissingTripIsRejectedWithExamples(t *testing.T) {
	m := newModule(t, reportValidator(t, `{"summary":{},"notices":[{"code":"foreign_key_violation","severity":"ERROR","totalNotices":1,"sampleNotices":[{"tripId":"ghost"}]}]}`))
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != Rejected || len(c.Findings) != 1 || c.Findings[0].Severity != "ERROR" || !strings.Contains(string(c.Findings[0].Samples), "ghost") {
		t.Fatalf("check %+v", c)
	}
}

func TestWebPageInsteadOfZipIsRejectedWithoutRunningTheValidator(t *testing.T) {
	m := newModule(t, "/nonexistent/validator")
	feed := createFeed(t, m, ids.New(), "bus")
	path := filepath.Join(t.TempDir(), "page.zip")
	if err := os.WriteFile(path, []byte("<!doctype html><html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := m.Check(context.Background(), feed.ID, path)
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectNotAZip || c.SHA256 == "" {
		t.Fatalf("check %+v", c)
	}
}

func TestOversizedFileIsRejected(t *testing.T) {
	m := newModule(t, "/nonexistent/validator")
	m.maxDownload = 10
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectTooLarge || c.SHA256 != "" {
		t.Fatalf("check %+v", c)
	}
}

func TestFailedDownloadIsRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	}))
	defer srv.Close()
	m := newModule(t, "/nonexistent/validator")
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, srv.URL+"/gtfs.zip")
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectDownloadFailed {
		t.Fatalf("check %+v", c)
	}
}

func TestUnreachableHostIsRejected(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/gtfs.zip"
	srv.Close()
	m := newModule(t, "/nonexistent/validator")
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, url)
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectDownloadFailed || c.Source != url {
		t.Fatalf("check %+v", c)
	}
}

func TestMissingLocalFileIsRejected(t *testing.T) {
	m := newModule(t, "/nonexistent/validator")
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, filepath.Join(t.TempDir(), "missing.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectDownloadFailed {
		t.Fatalf("check %+v", c)
	}
}

func TestDownloadedFeedIsValidatedAndRecordedWithItsAddress(t *testing.T) {
	body, err := os.ReadFile(zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "Transitloom/1.0" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		w.Write(body)
	}))
	defer srv.Close()
	m := newModule(t, reportValidator(t, cleanReport))
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, srv.URL+"/gtfs.zip")
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != Accepted || c.Source != srv.URL+"/gtfs.zip" {
		t.Fatalf("check %+v", c)
	}
}

func TestValidatorCrashIsRejected(t *testing.T) {
	m := newModule(t, script(t, "exit 1"))
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectValidatorFailed || c.StoredPath != "" {
		t.Fatalf("check %+v", c)
	}
}

func TestReportWithInternalValidatorErrorsIsNotTrusted(t *testing.T) {
	m := newModule(t, script(t, `echo '{"summary":{},"notices":[]}' > "$2/report.json"
echo '{"notices":[{"code":"thread_execution_error"}]}' > "$2/system_errors.json"`))
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.Check(context.Background(), feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.RejectionCode != RejectValidatorFailed {
		t.Fatalf("check %+v", c)
	}
}

func TestLatestAcceptedIgnoresNewerRejectedChecks(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, reportValidator(t, cleanReport))
	feed := createFeed(t, m, ids.New(), "bus")
	accepted, err := m.Check(ctx, feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	m.validator = reportValidator(t, `{"summary":{},"notices":[{"code":"foreign_key_violation","severity":"ERROR","totalNotices":1,"sampleNotices":[]}]}`)
	rejected, err := m.Check(ctx, feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}

	latest, err := m.Latest(ctx, feed.ID)
	if err != nil || latest.ID != rejected.ID {
		t.Fatalf("latest %+v %v", latest, err)
	}
	publishable, err := m.LatestAccepted(ctx, feed.ID)
	if err != nil || publishable.ID != accepted.ID {
		t.Fatalf("latest accepted %+v %v", publishable, err)
	}
	history, err := m.History(ctx, feed.ID)
	if err != nil || len(history) != 2 || history[0].ID != rejected.ID {
		t.Fatalf("history %d %v", len(history), err)
	}
	if none, err := m.Latest(ctx, createFeed(t, m, ids.New(), "metro").ID); err != nil || none != nil {
		t.Fatalf("a feed never checked: %+v %v", none, err)
	}
}

func TestPublishableUsesAcceptedFilesThatHaveNotEnded(t *testing.T) {
	ctx := context.Background()
	city := ids.New()
	m := newModule(t, reportValidator(t, cleanReport))
	bus := createFeed(t, m, city, "bus")
	busCheck, err := m.Check(ctx, bus.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	m.validator = reportValidator(t, `{"summary":{"feedInfo":{"feedServiceWindowEnd":"2000-01-01"}},"notices":[]}`)
	metro := createFeed(t, m, city, "metro")
	if _, err := m.Check(ctx, metro.ID, zipFile(t)); err != nil {
		t.Fatal(err)
	}
	m.validator = reportValidator(t, cleanReport)
	blank := createFeed(t, m, city, "blank")
	if _, err := m.CheckRecorded(ctx, blank.ID, zipFile(t), SourceBlank); err != nil {
		t.Fatal(err)
	}
	// A newer rejected check does not displace the accepted file.
	m.validator = reportValidator(t, `{"summary":{},"notices":[{"code":"foreign_key_violation","severity":"ERROR","totalNotices":1,"sampleNotices":[]}]}`)
	if _, err := m.Check(ctx, bus.ID, zipFile(t)); err != nil {
		t.Fatal(err)
	}

	sel, err := m.Publishable(ctx, city, today())
	if err != nil {
		t.Fatal(err)
	}
	if len(sel.Feeds) != 1 || sel.Feeds[0].Name != "bus" || sel.Feeds[0].SHA256 != busCheck.SHA256 {
		t.Fatalf("publishable %+v", sel.Feeds)
	}
	if len(sel.Excluded) != 2 || sel.Excluded[0] != "blank" || sel.Excluded[1] != "metro" {
		t.Fatalf("excluded %v", sel.Excluded)
	}
	versions, ok, err := m.Versions(ctx, city, []Version{{Name: "bus", SHA256: busCheck.SHA256}})
	if err != nil || !ok || len(versions) != 1 {
		t.Fatalf("versions %+v %v %v", versions, ok, err)
	}
	if _, ok, _ := m.Versions(ctx, city, []Version{{Name: "bus", SHA256: "missing"}}); ok {
		t.Fatal("an unknown version was found")
	}
}

func TestDroppedCorrectionsAreNotPublishedAgain(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, reportValidator(t, cleanReport))
	feed := createFeed(t, m, ids.New(), "bus")
	upstream, err := m.Check(ctx, feed.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	panel, err := m.CheckRecorded(ctx, feed.ID, zipFile(t), SourcePanel)
	if err != nil || panel.Status != Accepted {
		t.Fatalf("panel %+v %v", panel, err)
	}
	if latest, _ := m.LatestAccepted(ctx, feed.ID); latest.ID != panel.ID {
		t.Fatal("the panel's file should be the publishable one before the corrections are dropped")
	}

	if err := m.MarkCorrectionsDropped(ctx, feed.ID); err != nil {
		t.Fatal(err)
	}
	if latest, _ := m.LatestAccepted(ctx, feed.ID); latest == nil || latest.ID != upstream.ID {
		t.Fatalf("after dropping, latest accepted %+v", latest)
	}
	path, source, err := m.UpstreamFile(ctx, feed.ID)
	if err != nil || source != upstream.Source || path != filepath.Join(m.dir, upstream.StoredPath) {
		t.Fatalf("upstream %q %q %v", path, source, err)
	}
	if src, err := m.UpstreamSource(ctx, feed.ID); err != nil || src != upstream.Source {
		t.Fatalf("upstream source %q %v", src, err)
	}
}

func TestSourcesSkipPanelBlankAndUploadedFiles(t *testing.T) {
	ctx := context.Background()
	city := ids.New()
	m := newModule(t, reportValidator(t, cleanReport))
	bus := createFeed(t, m, city, "bus")
	c, err := m.Check(ctx, bus.ID, zipFile(t))
	if err != nil {
		t.Fatal(err)
	}
	upload := createFeed(t, m, city, "upload")
	if _, err := m.CheckUpload(ctx, upload.ID, "gtfs.zip", strings.NewReader("not a zip")); err != nil {
		t.Fatal(err)
	}

	sources, err := m.Sources(ctx, city)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].FeedID != bus.ID || sources[0].Source != c.Source {
		t.Fatalf("sources %+v", sources)
	}
}

func TestReportShowsLatestCheckOfEachFeedOfTheCity(t *testing.T) {
	ctx := context.Background()
	city := ids.New()
	m := newModule(t, reportValidator(t, `{"summary":{"feedInfo":{"feedServiceWindowStart":"2026-01-01","feedServiceWindowEnd":"2026-12-31"}},"notices":[{"code":"trip_coverage_not_active_for_next7_days","severity":"WARNING","totalNotices":1,"sampleNotices":[]}]}`))
	bus := createFeed(t, m, city, "bus")
	if _, err := m.Check(ctx, bus.ID, zipFile(t)); err != nil {
		t.Fatal(err)
	}
	other := createFeed(t, m, ids.New(), "other-city-feed")
	if _, err := m.Check(ctx, other.ID, zipFile(t)); err != nil {
		t.Fatal(err)
	}

	report, err := m.Report(ctx, city, "Test Belediyesi")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# Test Belediyesi: GTFS data quality report",
		"| bus | Rejected | " + today().Format(dateLayout) + " | 2026-01-01 – 2026-12-31 | 0 | 1 |",
		"The regular timetable does not cover all of the next 7 days.",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "other-city-feed") {
		t.Error("the report shows another city's feed")
	}
}

func TestReportForCityWithoutFeedsSaysSo(t *testing.T) {
	m := newModule(t, "")
	report, err := m.Report(context.Background(), ids.New(), "Boş")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report, "No data has been checked yet.") {
		t.Fatalf("report %q", report)
	}
}

func TestUploadedFileIsRecordedAsUpload(t *testing.T) {
	m := newModule(t, reportValidator(t, cleanReport))
	feed := createFeed(t, m, ids.New(), "bus")

	c, err := m.CheckUpload(context.Background(), feed.ID, "gtfs.zip", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != SourceUpload || c.RejectionCode != RejectNotAZip {
		t.Fatalf("check %+v", c)
	}
}

func TestParseDay(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want *time.Time
	}{
		{name: "leap day in a leap year", in: "2028-02-29", want: func() *time.Time { v := time.Date(2028, time.February, 29, 0, 0, 0, 0, time.UTC); return &v }()},
		{name: "leap day in a common year", in: "2027-02-29"},
		{name: "empty", in: ""},
		{name: "malformed", in: "29-02-2028"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseDay(tc.in)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("parseDay(%q) = %v, want nil", tc.in, got)
				}
				return
			}
			if got == nil || !got.Equal(*tc.want) {
				t.Fatalf("parseDay(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
