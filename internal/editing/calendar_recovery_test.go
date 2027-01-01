package editing

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/gtfs"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

// fixedTestDay is a Thursday (2026-12-31) used for deterministic calendar tests.
var fixedTestDay = time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

func readZipTable(t *testing.T, zipPath, file string) []map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var rows []map[string]string
	if err := gtfs.Rows(&zr.Reader, file, func(r map[string]string) error {
		rows = append(rows, r)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return rows
}

func analyzeZip(t *testing.T, zipPath, source string, stored []storedEdit, today time.Time) calendarRecoverySnapshot {
	t.Helper()
	var snap calendarRecoverySnapshot
	err := withZip(zipPath, func(zr *zip.Reader) error {
		var err error
		snap, err = analyzeCalendarRecovery(zr, zipPath, source, stored, today)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestCalendarRecoveryAnalysisWeeklyEditsAndDeletions(t *testing.T) {
	zipPath := writeTestZip(t, map[string]string{
		FileAgency: "agency_id,agency_name,agency_url,agency_timezone\n1,Sample Transit,https://transit.example,UTC\n",
		FileRoutes: "route_id,agency_id,route_short_name,route_long_name,route_type\n" +
			"R1,1,10,Line Ten,3\nR2,1,2,Line Two,3\nR3,1,,Express North,3\n",
		FileCalendar: "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"SVC_EXPIRED,1,1,1,1,1,0,0,20260101,20261220\n" + // 2026-12-20 is Sun; last active weekday is Fri 2026-12-18
			"SVC_EXPIRING_EDGE,1,1,1,1,1,1,1,20261201,20270114\n" + // exactly +14 days from 2026-12-31
			"SVC_EXPIRING_TODAY,0,0,0,1,0,0,0,20261201,20261231\n" + // ends today (Thu)
			"SVC_HEALTHY_EDGE,1,1,1,1,1,1,1,20261201,20270115\n" + // +15 days -> healthy
			"SVC_UNUSED_EXPIRED,1,1,1,1,1,0,0,20260101,20260630\n" + // no active trip references it
			"SVC_REMOVED_ONLY,1,1,1,1,1,0,0,20260101,20260630\n" + // only referenced by a deleted trip
			"SVC_REASSIGNED_FROM,1,1,1,1,1,0,0,20260101,20260630\n", // upstream trip moved to healthy service in draft
		FileTrips: "route_id,service_id,trip_id\n" +
			"R1,SVC_MISSING,T1\n" +
			"R2,SVC_MISSING,T2\n" +
			"R1,SVC_EXPIRED,T3\n" +
			"R3,SVC_EXPIRING_EDGE,T4\n" +
			"R1,SVC_EXPIRING_TODAY,T5\n" +
			"R1,SVC_HEALTHY_EDGE,T6\n" +
			"R1,SVC_REMOVED_ONLY,T7\n" +
			"R1,SVC_REASSIGNED_FROM,T8\n",
	})

	stored := []storedEdit{
		// Delete T7 so SVC_REMOVED_ONLY has no active trips.
		{File: repairsFile, RowID: removedTripPrefix + "T7", Values: `{}`},
		// Reassign T8 from SVC_REASSIGNED_FROM to SVC_HEALTHY_EDGE.
		{File: FileTrips, RowID: "T8", Values: `{"service_id":"SVC_HEALTHY_EDGE"}`},
		// Add a new draft route and draft trip pointing to SVC_EXPIRED.
		{File: FileRoutes, RowID: "tl-r4", Values: `{"route_id":"tl-r4","route_short_name":"3","route_type":"3"}`},
		{File: FileTrips, RowID: "tl-t9", Values: `{"trip_id":"tl-t9","route_id":"tl-r4","service_id":"SVC_EXPIRED"}`},
	}

	snap := analyzeZip(t, zipPath, feeds.SourceUpload, stored, fixedTestDay)
	got := snap.recovery.Issues
	want := []CalendarRecoveryIssue{
		{
			ServiceID: "SVC_MISSING",
			Reason:    CalendarIssueMissing,
			TripCount: 2,
			Lines:     []string{"2", "10"},
			StartDate: "",
			EndDate:   "",
			Days:      []bool{false, false, false, false, false, false, false},
		},
		{
			ServiceID: "SVC_EXPIRED",
			Reason:    CalendarIssueExpired,
			TripCount: 2,
			Lines:     []string{"3", "10"},
			StartDate: "20260101",
			EndDate:   "20261218",
			Days:      []bool{true, true, true, true, true, false, false},
		},
		{
			ServiceID: "SVC_EXPIRING_EDGE",
			Reason:    CalendarIssueExpiring,
			TripCount: 1,
			Lines:     []string{"Express North"},
			StartDate: "20261201",
			EndDate:   "20270114",
			Days:      []bool{true, true, true, true, true, true, true},
		},
		{
			ServiceID: "SVC_EXPIRING_TODAY",
			Reason:    CalendarIssueExpiring,
			TripCount: 1,
			Lines:     []string{"10"},
			StartDate: "20261203",
			EndDate:   "20261231",
			Days:      []bool{false, false, false, true, false, false, false},
		},
	}

	if len(got) != len(want) {
		t.Fatalf("issues = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].ServiceID != want[i].ServiceID ||
			got[i].Reason != want[i].Reason ||
			got[i].TripCount != want[i].TripCount ||
			!slices.Equal(got[i].Lines, want[i].Lines) ||
			got[i].StartDate != want[i].StartDate ||
			got[i].EndDate != want[i].EndDate ||
			!slices.Equal(got[i].Days, want[i].Days) {
			t.Errorf("issue[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	if snap.recovery.Revision == "" {
		t.Fatal("revision should not be empty")
	}
}

func TestCalendarRecoveryAnalysisExceptionsOnlyAndModifications(t *testing.T) {
	zipPath := writeTestZip(t, map[string]string{
		FileRoutes: "route_id,route_short_name,route_type\nR1,A,3\n",
		FileCalendar: "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"SVC_EXTENDED_HEALTHY,1,1,1,1,1,0,0,20260101,20261210\n" +
			"SVC_EXTENDED_EXPIRING,1,1,1,1,1,0,0,20260101,20261210\n" +
			"SVC_CANCELLED_TO_EXPIRED,1,1,1,1,1,0,0,20261228,20270101\n" +
			"SVC_CANCELLED_RESTORED,0,0,0,0,1,0,0,20270101,20270205\n",
		FileCalendarDates: "service_id,date,exception_type\n" +
			// Exceptions-only services (not in calendar.txt)
			"SVC_EXC_EXPIRED,20261201,1\n" +
			"SVC_EXC_EXPIRED,20261225,1\n" +
			"SVC_EXC_EXPIRING,20261210,1\n" +
			"SVC_EXC_EXPIRING,20270108,1\n" +
			"SVC_EXC_HEALTHY,20270201,1\n" +
			"SVC_EXC_REMOVED_ALL,20270201,1\n" +
			"SVC_EXC_CANCEL_ONLY,20270201,2\n" +
			// Additions extending expired weekly rows
			"SVC_EXTENDED_HEALTHY,20270120,1\n" +
			"SVC_EXTENDED_EXPIRING,20270105,1\n" +
			// Cancellations removing 2026-12-31 (Thu) and 2027-01-01 (Fri) -> last active becomes 2026-12-30 (expired)
			"SVC_CANCELLED_TO_EXPIRED,20261231,2\n" +
			"SVC_CANCELLED_TO_EXPIRED,20270101,2\n" +
			// Cancellation on 2027-02-05 (Fri) that will be removed in draft -> stays healthy
			"SVC_CANCELLED_RESTORED,20270205,2\n",
		FileTrips: "route_id,service_id,trip_id\n" +
			"R1,SVC_EXC_EXPIRED,T1\n" +
			"R1,SVC_EXC_EXPIRING,T2\n" +
			"R1,SVC_EXC_HEALTHY,T3\n" +
			"R1,SVC_EXC_REMOVED_ALL,T4\n" +
			"R1,SVC_EXC_CANCEL_ONLY,T5\n" +
			"R1,SVC_EXTENDED_HEALTHY,T6\n" +
			"R1,SVC_EXTENDED_EXPIRING,T7\n" +
			"R1,SVC_CANCELLED_TO_EXPIRED,T8\n" +
			"R1,SVC_CANCELLED_RESTORED,T9\n",
	})

	stored := []storedEdit{
		// Remove SVC_EXC_REMOVED_ALL's only active exception date -> becomes missing.
		{File: repairsFile, RowID: removedCalendarDatePrefix + CalendarDateKey("SVC_EXC_REMOVED_ALL", "20270201"), Values: `{}`},
		// Remove cancellation on 2027-02-05 for SVC_CANCELLED_RESTORED -> remains healthy.
		{File: repairsFile, RowID: removedCalendarDatePrefix + CalendarDateKey("SVC_CANCELLED_RESTORED", "20270205"), Values: `{}`},
	}

	snap := analyzeZip(t, zipPath, feeds.SourceUpload, stored, fixedTestDay)
	byID := snap.issueByID

	// Healthy services must not be flagged.
	for _, healthy := range []string{"SVC_EXC_HEALTHY", "SVC_EXTENDED_HEALTHY", "SVC_CANCELLED_RESTORED"} {
		if _, found := byID[healthy]; found {
			t.Errorf("service %s should be healthy, got %+v", healthy, byID[healthy])
		}
	}

	checks := map[string]struct {
		reason, start, end string
		days               []bool
	}{
		"SVC_EXC_REMOVED_ALL":      {CalendarIssueMissing, "", "", []bool{false, false, false, false, false, false, false}},
		"SVC_EXC_CANCEL_ONLY":      {CalendarIssueMissing, "", "", []bool{false, false, false, false, false, false, false}},
		"SVC_EXC_EXPIRED":          {CalendarIssueExpired, "20261201", "20261225", []bool{false, false, false, false, false, false, false}},
		"SVC_CANCELLED_TO_EXPIRED": {CalendarIssueExpired, "20261228", "20261230", []bool{true, true, true, true, true, false, false}},
		"SVC_EXC_EXPIRING":         {CalendarIssueExpiring, "20261210", "20270108", []bool{false, false, false, false, false, false, false}},
		"SVC_EXTENDED_EXPIRING":    {CalendarIssueExpiring, "20260101", "20270105", []bool{true, true, true, true, true, false, false}},
	}
	if len(byID) != len(checks) {
		t.Fatalf("flagged services = %+v, want %d entries", snap.recovery.Issues, len(checks))
	}
	for sid, want := range checks {
		got, ok := byID[sid]
		if !ok {
			t.Fatalf("missing expected issue for %s", sid)
		}
		if got.Reason != want.reason || got.StartDate != want.start || got.EndDate != want.end || !slices.Equal(got.Days, want.days) {
			t.Errorf("%s = %+v, want reason=%s start=%s end=%s days=%v", sid, got, want.reason, want.start, want.end, want.days)
		}
	}
}

func TestCalendarRecoveryRevisionSensitivity(t *testing.T) {
	zipA := writeTestZip(t, map[string]string{
		FileTrips: "route_id,service_id,trip_id\nR1,SVC1,T1\n",
	})
	zipB := writeTestZip(t, map[string]string{
		FileTrips: "route_id,service_id,trip_id\nR1,SVC1,T1\nR1,SVC1,T2\n",
	})

	base := analyzeZip(t, zipA, feeds.SourceUpload, nil, fixedTestDay).recovery.Revision
	same := analyzeZip(t, zipA, feeds.SourceUpload, nil, fixedTestDay).recovery.Revision
	if base != same {
		t.Fatalf("revision not deterministic: %s vs %s", base, same)
	}
	if diffZip := analyzeZip(t, zipB, feeds.SourceUpload, nil, fixedTestDay).recovery.Revision; diffZip == base {
		t.Error("changing source zip did not change revision")
	}
	if diffDraft := analyzeZip(t, zipA, feeds.SourceUpload, []storedEdit{{File: FileStops, RowID: "S1", Values: `{"stop_name":"X"}`}}, fixedTestDay).recovery.Revision; diffDraft == base {
		t.Error("changing draft edits did not change revision")
	}
	if diffDay := analyzeZip(t, zipA, feeds.SourceUpload, nil, fixedTestDay.AddDate(0, 0, 1)).recovery.Revision; diffDay == base {
		t.Error("changing current day did not change revision")
	}
}

func TestCalendarRecoveryValidationRules(t *testing.T) {
	zipPath := writeTestZip(t, map[string]string{
		FileCalendar: "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"SVC_EXPIRED,1,1,1,1,1,0,0,20260101,20261201\n" +
			"SVC_HEALTHY,1,1,1,1,1,1,1,20260101,20270601\n",
		FileCalendarDates: "service_id,date,exception_type\n" +
			"SVC_EXPIRED,20270101,2\n", // cancels Friday 2027-01-01
		FileTrips: "route_id,service_id,trip_id\nR1,SVC_EXPIRED,T1\nR1,SVC_HEALTHY,T2\n",
	})
	snap := analyzeZip(t, zipPath, feeds.SourceUpload, nil, fixedTestDay)
	weekdays := []bool{true, true, true, true, true, false, false}
	validPeriod := CalendarRecoveryPeriod{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}

	// Request-level invalid cases.
	for _, tc := range []struct {
		name      string
		confirmed bool
		ref       string
		periods   []CalendarRecoveryPeriod
	}{
		{"unconfirmed", false, "Operator memo #1", []CalendarRecoveryPeriod{validPeriod}},
		{"blank reference", true, "   ", []CalendarRecoveryPeriod{validPeriod}},
		{"control char in reference", true, "Memo\nline2", []CalendarRecoveryPeriod{validPeriod}},
		{"empty periods", true, "Operator memo #1", nil},
		{"empty service id", true, "Operator memo #1", []CalendarRecoveryPeriod{{ServiceID: "", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}}},
		{"whitespace-padded service id", true, "Operator memo #1", []CalendarRecoveryPeriod{{ServiceID: " SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}}},
		{"duplicate service id", true, "Operator memo #1", []CalendarRecoveryPeriod{validPeriod, validPeriod}},
		{"wrong days length", true, "Operator memo #1", []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: []bool{true, true}, StartDate: "20270101", EndDate: "20270630"}}},
		{"no active days", true, "Operator memo #1", []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: make([]bool, 7), StartDate: "20270101", EndDate: "20270630"}}},
		{"malformed date", true, "Operator memo #1", []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "2027-01-01", EndDate: "20270630"}}},
		{"impossible calendar date", true, "Operator memo #1", []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270229", EndDate: "20270630"}}},
		{"end before start", true, "Operator memo #1", []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270630", EndDate: "20270101"}}},
	} {
		t.Run("request/"+tc.name, func(t *testing.T) {
			if _, err := validateCalendarRecoveryRequest(tc.confirmed, tc.ref, tc.periods); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}

	// State-dependent invalid cases.
	for _, tc := range []struct {
		name   string
		period CalendarRecoveryPeriod
	}{
		{"unknown service id", CalendarRecoveryPeriod{ServiceID: "SVC_NOPE", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}},
		{"unaffected healthy service id", CalendarRecoveryPeriod{ServiceID: "SVC_HEALTHY", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}},
		{"past range only", CalendarRecoveryPeriod{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20260101", EndDate: "20261230"}},
		{"no matching weekday in range", CalendarRecoveryPeriod{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270102", EndDate: "20270103"}}, // Sat-Sun only
		{"only upcoming day cancelled by calendar_dates", CalendarRecoveryPeriod{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270103"}},
	} {
		t.Run("state/"+tc.name, func(t *testing.T) {
			if _, err := validateCalendarRecoveryPeriods([]CalendarRecoveryPeriod{tc.period}, snap, fixedTestDay); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}

	// Valid period passes and yields a full 10-column calendar row.
	rows, err := validateCalendarRecoveryPeriods([]CalendarRecoveryPeriod{validPeriod}, snap, fixedTestDay)
	if err != nil {
		t.Fatalf("valid period rejected: %v", err)
	}
	if len(rows) != 1 || rows[0]["service_id"] != "SVC_EXPIRED" || rows[0]["start_date"] != "20270101" ||
		rows[0]["end_date"] != "20270630" || rows[0]["monday"] != "1" || rows[0]["sunday"] != "0" {
		t.Fatalf("unexpected calendar row: %+v", rows)
	}
}

func TestCalendarRecoveryOutputZIPPreservesExceptionsAndUnrelatedServices(t *testing.T) {
	t.Run("feed with calendar.txt and calendar_dates.txt", func(t *testing.T) {
		in := writeTestZip(t, map[string]string{
			FileAgency: "agency_id,agency_name,agency_url,agency_timezone\n1,Sample Transit,https://transit.example,UTC\n",
			FileRoutes: "route_id,route_short_name,route_type\nR1,1,3\n",
			FileCalendar: "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
				"SVC_EXPIRED,1,1,1,1,1,0,0,20260101,20261201\n" +
				"SVC_UNRELATED,0,0,0,0,0,1,1,20260101,20271231\n",
			FileCalendarDates: "service_id,date,exception_type\n" +
				"SVC_EXPIRED,20270215,2\n" +
				"SVC_UNRELATED,20270301,1\n",
			FileTrips: "route_id,service_id,trip_id\nR1,SVC_EXPIRED,T1\nR1,SVC_MISSING,T2\nR1,SVC_UNRELATED,T3\n",
		})
		snap := analyzeZip(t, in, feeds.SourceUpload, nil, fixedTestDay)
		rows, err := validateCalendarRecoveryPeriods([]CalendarRecoveryPeriod{
			{ServiceID: "SVC_EXPIRED", Days: []bool{true, true, true, true, true, false, false}, StartDate: "20270101", EndDate: "20270630"},
			{ServiceID: "SVC_MISSING", Days: []bool{false, false, false, false, false, true, true}, StartDate: "20270102", EndDate: "20270531"},
		}, snap, fixedTestDay)
		if err != nil {
			t.Fatal(err)
		}

		calEdits := map[string]map[string]string{}
		for _, r := range rows {
			calEdits[r["service_id"]] = r
		}
		out := filepath.Join(t.TempDir(), "out.zip")
		if err := (&Module{}).writeBuilt(in, out, buildPlan{byFile: map[string]map[string]map[string]string{FileCalendar: calEdits}}); err != nil {
			t.Fatal(err)
		}

		gotCal := map[string]map[string]string{}
		for _, r := range readZipTable(t, out, FileCalendar) {
			gotCal[r["service_id"]] = r
		}
		if len(gotCal) != 3 {
			t.Fatalf("calendar.txt rows = %+v, want 3", gotCal)
		}
		if gotCal["SVC_EXPIRED"]["start_date"] != "20270101" || gotCal["SVC_EXPIRED"]["end_date"] != "20270630" || gotCal["SVC_EXPIRED"]["saturday"] != "0" {
			t.Errorf("SVC_EXPIRED = %+v", gotCal["SVC_EXPIRED"])
		}
		if gotCal["SVC_MISSING"]["start_date"] != "20270102" || gotCal["SVC_MISSING"]["end_date"] != "20270531" || gotCal["SVC_MISSING"]["saturday"] != "1" || gotCal["SVC_MISSING"]["monday"] != "0" {
			t.Errorf("SVC_MISSING = %+v", gotCal["SVC_MISSING"])
		}
		if gotCal["SVC_UNRELATED"]["start_date"] != "20260101" || gotCal["SVC_UNRELATED"]["end_date"] != "20271231" || gotCal["SVC_UNRELATED"]["saturday"] != "1" {
			t.Errorf("SVC_UNRELATED was altered: %+v", gotCal["SVC_UNRELATED"])
		}

		gotExc := readZipTable(t, out, FileCalendarDates)
		if len(gotExc) != 2 || gotExc[0]["service_id"] != "SVC_EXPIRED" || gotExc[0]["date"] != "20270215" || gotExc[0]["exception_type"] != "2" ||
			gotExc[1]["service_id"] != "SVC_UNRELATED" || gotExc[1]["date"] != "20270301" || gotExc[1]["exception_type"] != "1" {
			t.Errorf("calendar_dates.txt altered: %+v", gotExc)
		}
	})

	t.Run("exceptions-only feed creates calendar.txt and preserves calendar_dates.txt", func(t *testing.T) {
		in := writeTestZip(t, map[string]string{
			FileAgency:        "agency_id,agency_name,agency_url,agency_timezone\n1,Sample Transit,https://transit.example,UTC\n",
			FileRoutes:        "route_id,route_short_name,route_type\nR1,1,3\n",
			FileCalendarDates: "service_id,date,exception_type\nSVC_EXC,20261215,1\nSVC_EXC,20270201,2\n",
			FileTrips:         "route_id,service_id,trip_id\nR1,SVC_EXC,T1\n",
		})
		snap := analyzeZip(t, in, feeds.SourceUpload, nil, fixedTestDay)
		rows, err := validateCalendarRecoveryPeriods([]CalendarRecoveryPeriod{
			{ServiceID: "SVC_EXC", Days: []bool{true, true, true, true, true, false, false}, StartDate: "20270101", EndDate: "20270430"},
		}, snap, fixedTestDay)
		if err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "out.zip")
		if err := (&Module{}).writeBuilt(in, out, buildPlan{byFile: map[string]map[string]map[string]string{
			FileCalendar: {"SVC_EXC": rows[0]},
		}}); err != nil {
			t.Fatal(err)
		}

		gotCal := readZipTable(t, out, FileCalendar)
		if len(gotCal) != 1 || gotCal[0]["service_id"] != "SVC_EXC" || gotCal[0]["start_date"] != "20270101" ||
			gotCal[0]["end_date"] != "20270430" || gotCal[0]["friday"] != "1" || gotCal[0]["sunday"] != "0" {
			t.Fatalf("created calendar.txt = %+v", gotCal)
		}
		gotExc := readZipTable(t, out, FileCalendarDates)
		if len(gotExc) != 2 || gotExc[0]["date"] != "20261215" || gotExc[1]["date"] != "20270201" {
			t.Fatalf("calendar_dates.txt not preserved: %+v", gotExc)
		}
	})
}

func syntheticFeedZip(t *testing.T, extra map[string]string) string {
	files := map[string]string{
		FileAgency:    "agency_id,agency_name,agency_url,agency_timezone\n1,Transit Agency A,https://transit.example,UTC\n",
		FileStops:     "stop_id,stop_name,stop_lat,stop_lon\nS1,Stop 1,10.0,20.0\nS2,Stop 2,10.01,20.01\n",
		FileRoutes:    "route_id,agency_id,route_short_name,route_long_name,route_type\nR1,1,1,Line One,3\nR2,1,2,Line Two,3\n",
		FileStopTimes: "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1,08:00:00,08:00:00,S1,1\nT1,08:10:00,08:10:00,S2,2\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	return gtfsZip(t, files)
}

func newRecoveryHarness(t *testing.T, feedAZip string) *harness {
	t.Helper()
	h := newHarness(t)
	h.m.now = func() time.Time { return fixedTestDay }
	h.feeds.upstream[h.feedA] = feedAZip
	h.feeds.checked = nil
	return h
}

func TestCalendarRecoveryAccessControl(t *testing.T) {
	feedZip := syntheticFeedZip(t, map[string]string{
		FileTrips: "route_id,service_id,trip_id\nR1,SVC_MISSING,T1\n",
	})
	h := newRecoveryHarness(t, feedZip)
	endpoint := func(id string) string { return "/admin/v1/feeds/" + id + "/calendar-recovery" }

	// Unauthenticated requests must receive 401.
	mux := http.NewServeMux()
	reject := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { httpx.Unauthorized(w) })
	}
	h.m.Routes(mux, reject, PanelDeps{Feeds: h.feeds, Audit: h.audit})
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, endpoint(h.feedA), nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("unauthenticated %s: got %d, want 401", method, rec.Code)
		}
	}

	// Cross-city, unauthorized feed, unknown UUID, invalid UUID all return 404.
	for _, tc := range []struct {
		name   string
		user   *auth.User
		method string
		id     string
		want   int
	}{
		{"editor GET allowed feed", h.usr, http.MethodGet, h.feedA, http.StatusOK},
		{"editor GET disallowed feed", h.usr, http.MethodGet, h.feedB, http.StatusNotFound},
		{"editor GET other city", h.usr, http.MethodGet, h.feedX, http.StatusNotFound},
		{"admin GET city feed", h.admin, http.MethodGet, h.feedB, http.StatusOK},
		{"admin GET other city", h.admin, http.MethodGet, h.feedX, http.StatusNotFound},
		{"admin GET bad uuid", h.admin, http.MethodGet, "not-a-uuid", http.StatusNotFound},
		{"admin GET unknown uuid", h.admin, http.MethodGet, ids.New(), http.StatusNotFound},
		{"editor PUT disallowed feed", h.usr, http.MethodPut, h.feedB, http.StatusNotFound},
		{"editor PUT other city", h.usr, http.MethodPut, h.feedX, http.StatusNotFound},
		{"admin PUT other city", h.admin, http.MethodPut, h.feedX, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := h.serve(tc.user, tc.method, endpoint(tc.id), nil)
			if rec.Code != tc.want {
				t.Errorf("got %d, want %d; body %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestCalendarRecoveryMissingExpiredSaveAuditAndBuildZIP(t *testing.T) {
	feedZip := syntheticFeedZip(t, map[string]string{
		FileCalendar: "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"SVC_EXPIRED,1,1,1,1,1,0,0,20260101,20261215\n" +
			"SVC_UNRELATED,1,1,1,1,1,1,1,20260101,20270901\n",
		FileCalendarDates: "service_id,date,exception_type\n" +
			"SVC_EXPIRED,20270210,2\n" +
			"SVC_UNRELATED,20270315,2\n",
		FileTrips: "route_id,service_id,trip_id\n" +
			"R1,SVC_MISSING,T1\n" +
			"R2,SVC_EXPIRED,T2\n" +
			"R1,SVC_UNRELATED,T3\n",
	})
	h := newRecoveryHarness(t, feedZip)
	endpoint := "/admin/v1/feeds/" + h.feedA + "/calendar-recovery"

	var before CalendarRecovery
	decode(t, h.serve(h.usr, http.MethodGet, endpoint, nil), http.StatusOK, &before)
	if len(before.Issues) != 2 || before.Issues[0].ServiceID != "SVC_MISSING" || before.Issues[0].Reason != CalendarIssueMissing ||
		before.Issues[1].ServiceID != "SVC_EXPIRED" || before.Issues[1].Reason != CalendarIssueExpired {
		t.Fatalf("unexpected issues: %+v", before.Issues)
	}

	const ref = "Operator schedule memo 2026-12-31 #101"
	payload := map[string]any{
		"revision":  before.Revision,
		"confirmed": true,
		"reference": ref,
		"periods": []CalendarRecoveryPeriod{
			{ServiceID: "SVC_MISSING", Days: []bool{true, true, true, true, true, false, false}, StartDate: "20270101", EndDate: "20270630"},
			{ServiceID: "SVC_EXPIRED", Days: []bool{true, true, true, true, true, true, false}, StartDate: "20270101", EndDate: "20270630"},
		},
	}
	decode(t, h.serve(h.usr, http.MethodPut, endpoint, payload), http.StatusNoContent, nil)

	// Must be marked UNPUBLISHED and never published or checked.
	unpublished, err := h.m.UnpublishedFeeds(context.Background(), []string{h.feedA})
	if err != nil || !unpublished[h.feedA] {
		t.Fatalf("feed must be marked unpublished, got %v, %v", unpublished, err)
	}
	if len(h.feeds.checked) != 0 {
		t.Fatalf("recovery must never publish or run checks, got checks %v", h.feeds.checked)
	}

	// Audit entry must record action recover_calendar, named editor, and reference.
	if !slices.Equal(h.audit.actions, []string{"recover_calendar"}) || h.audit.actor != h.usr.Email || h.audit.subject != ref || h.audit.feedID != h.feedA {
		t.Fatalf("unexpected audit entry: %+v", h.audit)
	}
	details, ok := h.audit.details.(map[string]any)
	if !ok || details["editor"] != h.usr.Email || details["reference"] != ref {
		t.Fatalf("audit details missing editor/reference: %+v", h.audit.details)
	}

	// Subsequent GET shows no remaining issues and a new revision.
	var after CalendarRecovery
	decode(t, h.serve(h.usr, http.MethodGet, endpoint, nil), http.StatusOK, &after)
	if len(after.Issues) != 0 {
		t.Fatalf("expected no remaining issues, got %+v", after.Issues)
	}
	if after.Revision == before.Revision {
		t.Fatal("revision did not advance after saving draft")
	}

	// Built output ZIP contains exact supplied weekly rows, preserves unrelated service and all exceptions.
	builtPath, err := h.m.Build(context.Background(), h.feedA)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(builtPath)
	cal := map[string]map[string]string{}
	for _, r := range readZipTable(t, builtPath, FileCalendar) {
		cal[r["service_id"]] = r
	}
	if cal["SVC_MISSING"]["start_date"] != "20270101" || cal["SVC_MISSING"]["end_date"] != "20270630" || cal["SVC_MISSING"]["saturday"] != "0" {
		t.Errorf("built SVC_MISSING = %+v", cal["SVC_MISSING"])
	}
	if cal["SVC_EXPIRED"]["start_date"] != "20270101" || cal["SVC_EXPIRED"]["end_date"] != "20270630" || cal["SVC_EXPIRED"]["saturday"] != "1" || cal["SVC_EXPIRED"]["sunday"] != "0" {
		t.Errorf("built SVC_EXPIRED = %+v", cal["SVC_EXPIRED"])
	}
	if cal["SVC_UNRELATED"]["start_date"] != "20260101" || cal["SVC_UNRELATED"]["end_date"] != "20270901" {
		t.Errorf("built SVC_UNRELATED altered = %+v", cal["SVC_UNRELATED"])
	}
	exc := readZipTable(t, builtPath, FileCalendarDates)
	if len(exc) != 2 || exc[0]["date"] != "20270210" || exc[1]["date"] != "20270315" {
		t.Errorf("built calendar_dates altered = %+v", exc)
	}
}

func TestCalendarRecoveryExceptionsOnlyHTTPAndZIP(t *testing.T) {
	feedZip := syntheticFeedZip(t, map[string]string{
		FileCalendarDates: "service_id,date,exception_type\n" +
			"SVC_EXC_OLD,20261201,1\n" +
			"SVC_EXC_OLD,20270201,2\n" +
			"SVC_EXC_OK,20270220,1\n",
		FileTrips: "route_id,service_id,trip_id\nR1,SVC_EXC_OLD,T1\nR2,SVC_EXC_OK,T2\n",
	})
	h := newRecoveryHarness(t, feedZip)
	endpoint := "/admin/v1/feeds/" + h.feedA + "/calendar-recovery"

	var before CalendarRecovery
	decode(t, h.serve(h.usr, http.MethodGet, endpoint, nil), http.StatusOK, &before)
	if len(before.Issues) != 1 || before.Issues[0].ServiceID != "SVC_EXC_OLD" || before.Issues[0].Reason != CalendarIssueExpired ||
		before.Issues[0].StartDate != "20261201" || before.Issues[0].EndDate != "20261201" {
		t.Fatalf("unexpected exceptions-only issues: %+v", before.Issues)
	}

	payload := map[string]any{
		"revision":  before.Revision,
		"confirmed": true,
		"reference": "Operator bulletin #202",
		"periods": []CalendarRecoveryPeriod{
			{ServiceID: "SVC_EXC_OLD", Days: []bool{true, true, true, true, true, false, false}, StartDate: "20270101", EndDate: "20270531"},
		},
	}
	decode(t, h.serve(h.usr, http.MethodPut, endpoint, payload), http.StatusNoContent, nil)

	builtPath, err := h.m.Build(context.Background(), h.feedA)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(builtPath)
	cal := readZipTable(t, builtPath, FileCalendar)
	if len(cal) != 1 || cal[0]["service_id"] != "SVC_EXC_OLD" || cal[0]["start_date"] != "20270101" || cal[0]["end_date"] != "20270531" {
		t.Fatalf("created calendar.txt = %+v", cal)
	}
	exc := readZipTable(t, builtPath, FileCalendarDates)
	if len(exc) != 3 {
		t.Fatalf("calendar_dates.txt not preserved: %+v", exc)
	}
}

func TestCalendarRecoveryStaleRevisionAndInvalidPayloadsHTTP(t *testing.T) {
	feedZip := syntheticFeedZip(t, map[string]string{
		FileCalendar: "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"SVC_EXPIRED,1,1,1,1,1,0,0,20260101,20261215\n" +
			"SVC_OK,1,1,1,1,1,1,1,20260101,20270630\n",
		FileCalendarDates: "service_id,date,exception_type\nSVC_EXPIRED,20270101,2\n",
		FileTrips:         "route_id,service_id,trip_id\nR1,SVC_EXPIRED,T1\nR1,SVC_OK,T2\n",
	})
	h := newRecoveryHarness(t, feedZip)
	endpoint := "/admin/v1/feeds/" + h.feedA + "/calendar-recovery"
	weekdays := []bool{true, true, true, true, true, false, false}

	var snap CalendarRecovery
	decode(t, h.serve(h.usr, http.MethodGet, endpoint, nil), http.StatusOK, &snap)

	// Invalid payloads return 400 and leave draft untouched.
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"blank reference", map[string]any{"revision": snap.Revision, "confirmed": true, "reference": "  ", "periods": []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}}}},
		{"unconfirmed", map[string]any{"revision": snap.Revision, "confirmed": false, "reference": "Ref 1", "periods": []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}}}},
		{"duplicate id", map[string]any{"revision": snap.Revision, "confirmed": true, "reference": "Ref 1", "periods": []CalendarRecoveryPeriod{
			{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"},
			{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"},
		}}},
		{"unknown id", map[string]any{"revision": snap.Revision, "confirmed": true, "reference": "Ref 1", "periods": []CalendarRecoveryPeriod{{ServiceID: "SVC_UNKNOWN", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}}}},
		{"unaffected id", map[string]any{"revision": snap.Revision, "confirmed": true, "reference": "Ref 1", "periods": []CalendarRecoveryPeriod{{ServiceID: "SVC_OK", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}}}},
		{"atomic batch with one valid and one invalid", map[string]any{"revision": snap.Revision, "confirmed": true, "reference": "Ref 1", "periods": []CalendarRecoveryPeriod{
			{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"},
			{ServiceID: "SVC_OK", Days: weekdays, StartDate: "20270101", EndDate: "20270630"},
		}}},
		{"invalid range", map[string]any{"revision": snap.Revision, "confirmed": true, "reference": "Ref 1", "periods": []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270630", EndDate: "20270101"}}}},
		{"no upcoming service due to cancellation", map[string]any{"revision": snap.Revision, "confirmed": true, "reference": "Ref 1", "periods": []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270103"}}}},
	} {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			rec := h.serve(h.usr, http.MethodPut, endpoint, tc.body)
			decode(t, rec, http.StatusBadRequest, nil)
		})
	}
	if n, err := h.m.CountEdits(context.Background(), h.feedA); err != nil || n != 0 {
		t.Fatalf("invalid PUTs modified draft: count=%d err=%v", n, err)
	}
	if len(h.audit.actions) != 0 {
		t.Fatalf("invalid PUTs recorded audit entries: %+v", h.audit.actions)
	}

	// Stale revision after draft edit -> 409.
	if err := h.m.Save(context.Background(), h.feedA, FileStops, "S1", map[string]string{"stop_name": "Updated Stop 1"}); err != nil {
		t.Fatal(err)
	}
	validBody := map[string]any{
		"revision":  snap.Revision,
		"confirmed": true,
		"reference": "Ref 2",
		"periods":   []CalendarRecoveryPeriod{{ServiceID: "SVC_EXPIRED", Days: weekdays, StartDate: "20270101", EndDate: "20270630"}},
	}
	decode(t, h.serve(h.usr, http.MethodPut, endpoint, validBody), http.StatusConflict, nil)

	// Reload revision, then change upstream source file -> 409.
	decode(t, h.serve(h.usr, http.MethodGet, endpoint, nil), http.StatusOK, &snap)
	h.feeds.upstream[h.feedA] = syntheticFeedZip(t, map[string]string{
		FileCalendar: "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"SVC_EXPIRED,1,1,1,1,1,0,0,20260101,20261210\n",
		FileTrips: "route_id,service_id,trip_id\nR1,SVC_EXPIRED,T1\n",
	})
	validBody["revision"] = snap.Revision
	decode(t, h.serve(h.usr, http.MethodPut, endpoint, validBody), http.StatusConflict, nil)

	// Missing upstream file -> 409 on GET and PUT.
	h.feeds.upstream[h.feedA] = ""
	decode(t, h.serve(h.usr, http.MethodGet, endpoint, nil), http.StatusConflict, nil)
	decode(t, h.serve(h.usr, http.MethodPut, endpoint, validBody), http.StatusConflict, nil)
}

func TestCalendarRecoveryConcurrentEditorsCannotOverwriteEachOther(t *testing.T) {
	h := newRecoveryHarness(t, syntheticFeedZip(t, map[string]string{
		FileTrips: "route_id,service_id,trip_id\nR1,A/B,T1\n",
	}))
	endpoint := "/admin/v1/feeds/" + h.feedA + "/calendar-recovery"
	var before CalendarRecovery
	decode(t, h.serve(h.usr, http.MethodGet, endpoint, nil), http.StatusOK, &before)
	results := make(chan int, 2)
	for _, end := range []string{"20270331", "20270630"} {
		go func() {
			results <- h.serve(h.usr, http.MethodPut, endpoint, map[string]any{
				"revision": before.Revision, "confirmed": true, "reference": "Timetable " + end,
				"periods": []CalendarRecoveryPeriod{{
					ServiceID: "A/B", Days: []bool{true, true, true, true, true, false, false},
					StartDate: "20270101", EndDate: end,
				}},
			}).Code
		}()
	}
	got := []int{<-results, <-results}
	slices.Sort(got)
	if !slices.Equal(got, []int{http.StatusNoContent, http.StatusConflict}) || len(h.audit.actions) != 1 {
		t.Fatalf("concurrent saves got %v, actions %v", got, h.audit.actions)
	}
}
