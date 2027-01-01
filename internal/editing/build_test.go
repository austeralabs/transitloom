package editing

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/austeralabs/transitloom/internal/platform/gtfs"
)

func writeTestZip(t *testing.T, files map[string]string) string {
	t.Helper()
	var entries [][2]string
	for name, body := range files {
		entries = append(entries, [2]string{name, body})
	}
	return writeTestZipInOrder(t, entries)
}

func writeTestZipInOrder(t *testing.T, entries [][2]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, e[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRemoveBrokenTripsCleansSingleStopAndForeignKeys(t *testing.T) {
	in := writeTestZip(t, map[string]string{
		"stops.txt":          "stop_id,stop_name,stop_lat,stop_lon\nS1,A,38.4,27.1\nS2,B,38.5,27.2\n",
		"routes.txt":         "route_id,route_short_name,route_type\nR1,10,3\n",
		"calendar_dates.txt": "service_id,date,exception_type\nSVC1,20261215,1\n",
		"trips.txt": "route_id,service_id,trip_id\n" +
			"R1,SVC1,GOOD\n" +
			"R1,SVC1,SINGLE_STOP\n" +
			"R1,SVC1,BAD_STOP\n" +
			"MISSING_R,SVC1,BAD_ROUTE\n" +
			"R1,MISSING_S,BAD_SERVICE\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"GOOD,08:00:00,08:00:00,S1,1\n" +
			"GOOD,08:10:00,08:10:00,S2,2\n" +
			"GOOD,08:15:00,08:15:00,MISSING_STOP,3\n" +
			"SINGLE_STOP,09:00:00,09:00:00,S1,1\n" +
			"BAD_STOP,10:00:00,10:00:00,S1,1\n" +
			"BAD_STOP,10:10:00,10:10:00,MISSING_STOP,2\n" +
			"BAD_ROUTE,11:00:00,11:00:00,S1,1\n" +
			"BAD_ROUTE,11:10:00,11:10:00,S2,2\n" +
			"BAD_SERVICE,12:00:00,12:00:00,S1,1\n" +
			"BAD_SERVICE,12:10:00,12:10:00,S2,2\n" +
			"ORPHAN,13:00:00,13:00:00,S1,1\n",
	})
	out := filepath.Join(t.TempDir(), "out.zip")
	m := &Module{}
	if err := m.writeBuilt(in, out, buildPlan{removeBroken: true}); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	var tripIDs []string
	if err := gtfs.Rows(&zr.Reader, FileTrips, func(r map[string]string) error {
		tripIDs = append(tripIDs, r["trip_id"])
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(tripIDs) != 1 || tripIDs[0] != "GOOD" {
		t.Fatalf("kept trips = %v, want [GOOD]", tripIDs)
	}

	var stopTimes []string
	if err := gtfs.Rows(&zr.Reader, FileStopTimes, func(r map[string]string) error {
		stopTimes = append(stopTimes, r["trip_id"]+":"+r["stop_id"])
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(stopTimes) != 2 || stopTimes[0] != "GOOD:S1" || stopTimes[1] != "GOOD:S2" {
		t.Fatalf("kept stop_times = %v, want [GOOD:S1 GOOD:S2]", stopTimes)
	}
}

func TestWriteBuiltFlattensNestedZipEntries(t *testing.T) {
	in := writeTestZip(t, map[string]string{
		"__MACOSX/._stops.txt": "ignored",
		"subdir/stops.txt":     "stop_id,stop_name\nS1,Old\n",
	})
	out := filepath.Join(t.TempDir(), "out.zip")
	m := &Module{}
	plan := buildPlan{byFile: map[string]map[string]map[string]string{
		FileStops: {"S1": {"stop_name": "New"}},
	}}
	if err := m.writeBuilt(in, out, plan); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	if len(zr.File) != 1 || zr.File[0].Name != "stops.txt" {
		t.Fatalf("entries = %d (%v), want single root stops.txt", len(zr.File), zr.File)
	}
	var got string
	_ = gtfs.Rows(&zr.Reader, FileStops, func(r map[string]string) error { got = r["stop_name"]; return nil })
	if got != "New" {
		t.Fatalf("stop_name = %q, want New", got)
	}
}

func TestWriteBuiltAppliesCalendarDateEditsAndRemovals(t *testing.T) {
	in := writeTestZip(t, map[string]string{
		"calendar_dates.txt": "service_id,date,exception_type\nW,20260101,2\nW,20260423,2\n",
	})
	out := filepath.Join(t.TempDir(), "out.zip")
	m := &Module{}
	plan := buildPlan{
		removedCalDates: map[string]bool{CalendarDateKey("W", "20260101"): true},
		byFile: map[string]map[string]map[string]string{
			FileCalendarDates: {
				CalendarDateKey("W", "20260519"): {"service_id": "W", "date": "20260519", "exception_type": "1"},
			},
		},
	}
	if err := m.writeBuilt(in, out, plan); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	var rows []string
	if err := gtfs.Rows(&zr.Reader, FileCalendarDates, func(r map[string]string) error {
		rows = append(rows, r["service_id"]+":"+r["date"]+":"+r["exception_type"])
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0] != "W:20260423:2" || rows[1] != "W:20260519:1" {
		t.Fatalf("calendar_dates = %v, want [W:20260423:2 W:20260519:1]", rows)
	}
}

// builtRows builds in with plan and returns one column of a file of the result.
func builtRows(t *testing.T, in string, plan buildPlan, file, column string) []string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out.zip")
	if err := (&Module{}).writeBuilt(in, out, plan); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var got []string
	if err := gtfs.Rows(&zr.Reader, file, func(r map[string]string) error { got = append(got, r[column]); return nil }); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestWriteBuiltPrefersTheRootFileOverANestedOneOfTheSameName(t *testing.T) {
	in := writeTestZipInOrder(t, [][2]string{
		{"old/stops.txt", "stop_id,stop_name\nX,Old\n"},
		{"stops.txt", "stop_id,stop_name\nS1,Root\n"},
	})
	if got := builtRows(t, in, buildPlan{}, FileStops, "stop_name"); len(got) != 1 || got[0] != "Root" {
		t.Fatalf("stops = %v, want [Root]", got)
	}
}

func TestRemoveBrokenTripsKeepsFlexTrips(t *testing.T) {
	in := writeTestZip(t, map[string]string{
		"stops.txt":    "stop_id,stop_name\nS1,A\n",
		"routes.txt":   "route_id\nR1\n",
		"calendar.txt": "service_id\nWK\n",
		"trips.txt":    "route_id,service_id,trip_id\nR1,WK,FLEX\nR1,WK,EMPTY\n",
		"stop_times.txt": "trip_id,stop_id,location_id,location_group_id,stop_sequence\n" +
			"FLEX,,zone,,1\nFLEX,,,group,2\nEMPTY,,,,1\nEMPTY,,,,2\n",
	})
	plan := buildPlan{removeBroken: true}
	if got := builtRows(t, in, plan, FileTrips, "trip_id"); len(got) != 1 || got[0] != "FLEX" {
		t.Fatalf("trips = %v, want [FLEX]", got)
	}
	if got := builtRows(t, in, plan, FileStopTimes, "trip_id"); len(got) != 2 {
		t.Fatalf("stop times = %v, want both of FLEX", got)
	}
}

func TestBuildRestoresAnEmptyCalendarFile(t *testing.T) {
	plan := buildPlan{byFile: map[string]map[string]map[string]string{
		FileCalendar: {"W": {"service_id": "W", "monday": "1", "tuesday": "0", "wednesday": "0",
			"thursday": "0", "friday": "0", "saturday": "0", "sunday": "0", "start_date": "20300101", "end_date": "20301231"}},
	}}
	for _, content := range []string{"", "\r\n", "service_id,monday\n"} {
		in := writeTestZip(t, map[string]string{FileCalendar: content})
		if got := builtRows(t, in, plan, FileCalendar, "service_id"); len(got) != 1 || got[0] != "W" {
			t.Errorf("calendar %q lost restored service: %v", content, got)
		}
	}
}
