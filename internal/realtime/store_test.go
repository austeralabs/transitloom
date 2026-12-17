package realtime

import (
	"archive/zip"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// sampleGTFS is the schedule the endpoint tests publish: stops S1 (Konak) and S2, trip T1 at 09:10 to 09:20 local, every day.
var sampleGTFS = map[string]string{
	"agency.txt":     "agency_id,agency_name,agency_url,agency_timezone\n1,Metro,https://example.org,Europe/Istanbul\n",
	"stops.txt":      "stop_id,stop_name,stop_lat,stop_lon\nS1,Konak,38.4189,27.1287\nS2,Halkapinar,38.4350,27.1686\n",
	"routes.txt":     "route_id,route_short_name,route_long_name,route_type\nR1,M1,Konak - Halkapinar,1\n",
	"calendar.txt":   "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nW,1,1,1,1,1,1,1,20200101,20301231\n",
	"trips.txt":      "route_id,service_id,trip_id\nR1,W,T1\n",
	"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1,09:10:00,09:10:00,S1,1\nT1,09:20:00,09:20:00,S2,2\n",
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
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
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// Istanbul is UTC+3 all year, so 06:12 UTC is 09:12 local.
var t0 = time.Date(2026, 11, 25, 6, 12, 0, 0, time.UTC)

func newTestStore(t *testing.T) (*Store, *time.Time, string) {
	t.Helper()
	now := t0
	path := filepath.Join(t.TempDir(), "gtfs.zip")
	writeZip(t, path, sampleGTFS)
	return NewStore(func() time.Time { return now }), &now, path
}

func report(id string, lat, lon float64) VehicleReport {
	return VehicleReport{ID: id, Latitude: lat, Longitude: lon, Line: "M1"}
}

func TestVehicleMatchesTripOnSchedule(t *testing.T) {
	store, _, path := newTestStore(t)
	speed := float32(36)
	r := report("35-104", 38.4189, 27.1287)
	r.SpeedKmh = &speed

	accepted, matched := store.Upsert("feed", path, []VehicleReport{r})
	if accepted != 1 || matched != 1 {
		t.Fatalf("accepted %d matched %d", accepted, matched)
	}

	active := store.Active("feed")
	if len(active) != 1 {
		t.Fatalf("active %d", len(active))
	}
	v := active[0]
	if v.TripID != "T1" || v.RouteID != "R1" || v.CurrentStopID != "S1" || v.CurrentStopSequence != 1 {
		t.Fatalf("matched to %+v", v)
	}
	if v.DelaySeconds == nil || *v.DelaySeconds != 120 {
		t.Fatalf("delay %v, want 120 (09:12 against 09:10)", v.DelaySeconds)
	}
	if len(v.StopUpdates) != 2 || v.StopUpdates[1].StopID != "S2" || v.StopUpdates[1].StopSequence != 2 {
		t.Fatalf("stop updates %+v", v.StopUpdates)
	}
	if v.SpeedMetersPerSecond == nil || math.Abs(float64(*v.SpeedMetersPerSecond)-10) > 1e-4 {
		t.Fatalf("speed %v", v.SpeedMetersPerSecond)
	}
	if active, matched := store.Counts("feed"); active != 1 || matched != 1 {
		t.Fatalf("counts %d %d", active, matched)
	}
}

func TestVehicleOutsideTripWindowIsNotMatched(t *testing.T) {
	store, now, path := newTestStore(t)
	*now = time.Date(2026, 11, 25, 5, 0, 0, 0, time.UTC) // 08:00 local, an hour before T1
	if _, matched := store.Upsert("feed", path, []VehicleReport{report("bus", 38.4189, 27.1287)}); matched != 0 {
		t.Fatal("matched before the trip window")
	}
	if v := store.Active("feed")[0]; v.TripID != "" || v.RouteID != "R1" {
		t.Fatalf("unmatched route should still come from the line: %+v", v)
	}
}

func TestPositionsWithoutScheduleAreStoredUnmatched(t *testing.T) {
	store, _, _ := newTestStore(t)
	if accepted, matched := store.Upsert("feed", "", []VehicleReport{report("a", 38.4, 27.1)}); accepted != 1 || matched != 0 {
		t.Fatalf("no zip: accepted %d matched %d", accepted, matched)
	}
	missing := filepath.Join(t.TempDir(), "gone.zip")
	if accepted, matched := store.Upsert("feed", missing, []VehicleReport{report("a", 38.4, 27.1)}); accepted != 1 || matched != 0 {
		t.Fatalf("missing zip: accepted %d matched %d", accepted, matched)
	}
}

func TestScheduleIsReadOncePerPath(t *testing.T) {
	store, _, path := newTestStore(t)
	store.Upsert("feed", path, []VehicleReport{report("a", 38.4189, 27.1287)})
	if err := os.WriteFile(path, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, matched := store.Upsert("feed", path, []VehicleReport{report("a", 38.4189, 27.1287)}); matched != 1 {
		t.Fatal("second push reread the zip instead of using the cached schedule")
	}
}

func TestPositionsExpireAfterFiveMinutes(t *testing.T) {
	store, now, path := newTestStore(t)
	store.Upsert("feed", path, []VehicleReport{report("a", 38.4189, 27.1287)})

	*now = t0.Add(StaleAfter)
	if active, matched := store.Counts("feed"); active != 1 || matched != 1 {
		t.Fatalf("at five minutes: %d %d", active, matched)
	}
	*now = t0.Add(StaleAfter + time.Second)
	if active, matched := store.Counts("feed"); active != 0 || matched != 0 {
		t.Fatalf("after five minutes: %d %d", active, matched)
	}
	if len(store.Active("nobody")) != 0 {
		t.Fatal("unknown feed should have no vehicles")
	}
}

func TestBadReportsAreRejected(t *testing.T) {
	store, _, path := newTestStore(t)
	long := make([]byte, 101)
	for i := range long {
		long[i] = 'x'
	}
	bad := map[string]VehicleReport{
		"empty id":     report("  ", 38.4, 27.1),
		"long id":      report(string(long), 38.4, 27.1),
		"latitude":     report("a", 91, 27.1),
		"longitude":    report("a", 38.4, 181),
		"nan latitude": report("a", math.NaN(), 27.1),
	}
	for name, r := range bad {
		if accepted, _ := store.Upsert("feed", path, []VehicleReport{r}); accepted != 0 {
			t.Fatalf("%s accepted", name)
		}
	}
	if len(store.Active("feed")) != 0 {
		t.Fatal("rejected reports were stored")
	}
}

func TestInvalidRecordingTimesAreNotPublishedAsCurrent(t *testing.T) {
	store, _, path := newTestStore(t)
	old, future := t0.Add(-10*time.Minute), t0.Add(3*time.Minute)
	a, b := report("a", 38.4189, 27.1287), report("b", 38.4189, 27.1287)
	a.RecordedAt, b.RecordedAt = &old, &future
	accepted, matched := store.Upsert("feed", path, []VehicleReport{a, b, report("c", 38.4189, 27.1287)})
	if accepted != 1 || matched != 1 {
		t.Fatalf("accepted %d, matched %d, want only the report without a timestamp", accepted, matched)
	}
	active := store.Active("feed")
	if len(active) != 1 || active[0].ID != "c" || !active[0].Timestamp.Equal(t0) {
		t.Fatalf("unexpected active positions: %+v", active)
	}
}

func TestLateReportCannotReplaceANewerPosition(t *testing.T) {
	store, _, path := newTestStore(t)
	store.Upsert("feed", path, []VehicleReport{report("a", 38.4350, 27.1686)})
	earlier := t0.Add(-time.Minute)
	r := report("a", 38.4189, 27.1287)
	r.RecordedAt = &earlier
	if accepted, _ := store.Upsert("feed", path, []VehicleReport{r}); accepted != 0 {
		t.Fatal("accepted an out-of-order report")
	}
	if v := store.Active("feed")[0]; v.Latitude != 38.4350 || !v.Timestamp.Equal(t0) {
		t.Fatalf("newer position was lost: %+v", v)
	}
}

func TestExplicitTripIDIsUsed(t *testing.T) {
	store, _, path := newTestStore(t)
	r := VehicleReport{ID: "a", Latitude: 38.4189, Longitude: 27.1287, TripID: " T1 "}
	if _, matched := store.Upsert("feed", path, []VehicleReport{r}); matched != 1 {
		t.Fatal("explicit trip not matched")
	}
	if v := store.Active("feed")[0]; v.TripID != "T1" {
		t.Fatalf("trip %q", v.TripID)
	}
}
