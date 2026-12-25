package feeds

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/austeralabs/transitloom/internal/platform/ids"
)

func tripsZip(t *testing.T, trips string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "feed.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{"stops.txt": "stop_id\nS1\n", "trips.txt": "route_id,trip_id\n" + trips} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// reportOf checks the feed's own file and then, if there is one, the file the panel built from it.
func reportOf(t *testing.T, validator, source, panel string) string {
	t.Helper()
	ctx := context.Background()
	m := newModule(t, reportValidator(t, validator))
	city := ids.New()
	feed := createFeed(t, m, city, "bus")
	if _, err := m.Check(ctx, feed.ID, source); err != nil {
		t.Fatal(err)
	}
	if panel != "" {
		if _, err := m.CheckRecorded(ctx, feed.ID, panel, SourcePanel); err != nil {
			t.Fatal(err)
		}
	}
	report, err := m.Report(ctx, city, "Test")
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestReportSaysThatAFeedWasCorrectedAndHowManyTripsWereRemoved(t *testing.T) {
	source := "R1,T1\nR1,T2\nR2,T3\n"
	report := reportOf(t, cleanReport, tripsZip(t, source), tripsZip(t, "R1,T1\n"))
	for _, want := range []string{"| bus | Accepted (corrected) |", "**Corrected in Transitloom:**", "changed `trips.txt`. Trips removed: 2 of 3."} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	for name, panel := range map[string]string{"the source's own file": "", "a panel file with the same content": tripsZip(t, source)} {
		if report := reportOf(t, cleanReport, tripsZip(t, source), panel); strings.Contains(report, "(corrected)") || strings.Contains(report, "**Corrected") {
			t.Errorf("%s is called corrected:\n%s", name, report)
		}
	}
}

func TestRejectionNamesMissingServiceOnlyWhenNothingElseBlocks(t *testing.T) {
	const noService = `{"code":"trip_coverage_not_active_for_next7_days","severity":"WARNING","totalNotices":1,"sampleNotices":[]}`
	// The validator raises the same warning for a timetable that has ended and for one that ends within the week.
	for end, want := range map[string]string{
		"2020-04-30": "**Rejected because:** No trips are valid for the next 7 days.",
		today().AddDate(0, 0, 5).Format(dateLayout): "**Rejected because:** The regular timetable does not cover all of the next 7 days.",
	} {
		report := reportOf(t, `{"summary":{"feedInfo":{"feedServiceWindowStart":"2020-01-01","feedServiceWindowEnd":"`+end+`"}},"notices":[`+noService+`]}`, zipFile(t), "")
		if !strings.Contains(report, want) {
			t.Errorf("a timetable that ends on %s lacks %q:\n%s", end, want, report)
		}
	}
	report := reportOf(t, `{"summary":{},"notices":[`+noService+`,{"code":"foreign_key_violation","severity":"ERROR","totalNotices":1,"sampleNotices":[]}]}`, zipFile(t), "")
	if !strings.Contains(report, "**Rejected because:** Validation found blocking problems.") {
		t.Errorf("errors block this feed too:\n%s", report)
	}
}

func TestReportNamesTheTablesTheValidatorCouldNotRead(t *testing.T) {
	report := reportOf(t, `{"summary":{},"notices":[
		{"code":"invalid_integer","severity":"ERROR","totalNotices":5,"sampleNotices":[
			{"filename":"trips.txt","fieldName":"direction_id"},{"filename":"trips.txt","fieldName":"direction_id"},
			{"filename":"trips.txt","fieldName":"direction_id"},{"filename":"trips.txt","fieldName":"direction_id"},
			{"filename":"routes.txt","fieldName":"route_type"}]},
		{"code":"missing_required_field","severity":"ERROR","totalNotices":1,"sampleNotices":[{"filename":"stop_times.txt","fieldName":"stop_id"}]},
		{"code":"mixed_case_recommended_field","severity":"WARNING","totalNotices":1,"sampleNotices":[{"filename":"stops.txt","fieldName":"stop_name"}]}]}`, zipFile(t), "")
	for _, want := range []string{"| bus | Rejected (incomplete check) |", "could not read `routes.txt`, `trips.txt` and treated"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	// With more errors than samples, a table that has rows but counts none is named too; an empty one is not.
	cut := `{"summary":{"counts":{"Trips":0,"Stops":0,"Routes":0}},"notices":[{"code":"invalid_character","severity":"ERROR","totalNotices":2,"sampleNotices":[{"filename":"stops.txt"}]}]}`
	if report = reportOf(t, cut, tripsZip(t, "R1,T1\n"), ""); !strings.Contains(report, "could not read `stops.txt`, `trips.txt` and treated") {
		t.Errorf("trips.txt is not named:\n%s", report)
	}
	if report = reportOf(t, cut, tripsZip(t, ""), ""); !strings.Contains(report, "could not read `stops.txt` and treated") {
		t.Errorf("only stops.txt has rows:\n%s", report)
	}
	// The validator reads stop_times.txt before it reports a missing stop_id.
	report = reportOf(t, `{"summary":{},"notices":[{"code":"missing_required_field","severity":"ERROR","totalNotices":1,"sampleNotices":[{"filename":"stop_times.txt","fieldName":"stop_id"}]}]}`, zipFile(t), "")
	if strings.Contains(strings.ToLower(report), "incomplete") {
		t.Errorf("a table that was read is called unread:\n%s", report)
	}
}
