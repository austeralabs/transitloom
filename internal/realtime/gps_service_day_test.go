package realtime

import (
	"path/filepath"
	"testing"
	"time"
)

// FIRST runs only on 15 June and SECOND only on 16 June, on the same route.
func adjacentDaySchedule(t *testing.T, stopTimes string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "adjacent.zip")
	writeZip(t, path, map[string]string{
		"agency.txt":         "agency_id,agency_name,agency_url,agency_timezone\nAG,Neutral Transit,https://example.com,UTC\n",
		"stops.txt":          "stop_id,stop_name,stop_lat,stop_lon\nST1,North Station,10.0000,20.0000\nST2,South Station,10.0100,20.0100\n",
		"routes.txt":         "route_id,route_short_name,route_long_name,route_type\nL1,10,North - South,3\n",
		"calendar_dates.txt": "service_id,date,exception_type\nS15,20260615,1\nS16,20260616,1\n",
		"trips.txt":          "route_id,service_id,trip_id\nL1,S15,FIRST\nL1,S16,SECOND\n",
		"stop_times.txt":     "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" + stopTimes,
	})
	return path
}

func checkAdjacentDayReport(t *testing.T, path string, now time.Time, tripID string, dispatch GPSContext, wantDay int) {
	t.Helper()
	store := NewStore(func() time.Time { return now })
	accepted, matched := store.Upsert("feed", path, []VehicleReport{{
		GPSContext: dispatch, ID: "veh-1", Latitude: 10, Longitude: 20, TripID: tripID, RecordedAt: &now,
	}})
	wantTrip, wantMatched := "", 0
	if wantDay != 0 {
		wantTrip, wantMatched = tripID, 1
	}
	if accepted != 1 || matched != wantMatched {
		t.Fatalf("accepted=%d matched=%d, want 1/%d", accepted, matched, wantMatched)
	}
	got := store.ForSchedule("feed", path)
	if len(got) != 1 {
		t.Fatalf("got %d vehicles, want 1", len(got))
	}
	v := got[0]
	if v.TripID != wantTrip || v.ServiceDay != wantDay {
		t.Fatalf("trip=%q day=%d, want %q/%d", v.TripID, v.ServiceDay, wantTrip, wantDay)
	}
	if wantDay == 0 && (v.DelaySeconds != nil || len(v.StopUpdates) != 0 || v.CurrentStopID != "") {
		t.Fatalf("unconfirmed trip leaked stop or delay data: %+v", v)
	}
}

func TestGPSAdjacentServiceDayNeedsDispatchEvidence(t *testing.T) {
	path := adjacentDaySchedule(t,
		"FIRST,24:00:00,24:00:00,ST1,1\nFIRST,24:15:00,24:15:00,ST2,2\n"+
			"SECOND,00:03:00,00:03:00,ST1,1\nSECOND,00:18:00,00:18:00,ST2,2\n")
	now := time.Date(2026, 6, 16, 0, 2, 0, 0, time.UTC)

	for _, tc := range []struct {
		name     string
		tripID   string
		dispatch GPSContext
		wantDay  int
	}{
		{"late run by ID only", "FIRST", GPSContext{}, 0},
		{"early run by ID only", "SECOND", GPSContext{}, 0},
		{"date without time", "SECOND", GPSContext{StartDate: "20260616"}, 0},
		{"time without date", "SECOND", GPSContext{StartTime: "00:03:00"}, 0},
		{"wrong service day", "SECOND", GPSContext{StartDate: "20260615", StartTime: "00:03:00"}, 0},
		{"late run confirmed", "FIRST", GPSContext{StartDate: "20260615", StartTime: "24:00:00"}, 20260615},
		{"early run confirmed", "SECOND", GPSContext{StartDate: "20260616", StartTime: "00:03:00"}, 20260616},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAdjacentDayReport(t, path, now, tc.tripID, tc.dispatch, tc.wantDay)
		})
	}
}

func TestGPSAdjacentServiceDayIgnoresFinishedRuns(t *testing.T) {
	path := adjacentDaySchedule(t,
		"FIRST,10:00:00,10:00:00,ST1,1\nFIRST,10:15:00,10:15:00,ST2,2\n"+
			"SECOND,10:00:00,10:00:00,ST1,1\nSECOND,10:15:00,10:15:00,ST2,2\n")
	now := time.Date(2026, 6, 16, 10, 2, 0, 0, time.UTC)
	checkAdjacentDayReport(t, path, now, "SECOND", GPSContext{}, 20260616)
}

func TestGPSRetryCannotResolveConflictAcrossScheduleChanges(t *testing.T) {
	first, now := neutralConflictSchedule(t)
	second, _ := neutralConflictSchedule(t)
	for _, offDuty := range []bool{true, false} {
		s := NewStore(func() time.Time { return now })
		r := neutralReport("TRIP_A", now)
		rival := neutralReport("TRIP_B", now)
		if offDuty {
			rival.ServiceStatus = OutOfService
		}
		if _, n := s.Upsert("feed", first, []VehicleReport{r, rival}); n != 0 {
			t.Fatal("expected a disputed observation")
		}
		for _, path := range []string{second, second, first} {
			if _, n := s.Upsert("feed", path, []VehicleReport{r}); n != 0 {
				t.Fatal("retry resolved a disputed observation across releases")
			}
			assertPositionOnlyVehicle(t, s.ForSchedule("feed", path)[0], now)
		}
		now = now.Add(time.Second)
		if _, n := s.Upsert("feed", second, []VehicleReport{neutralReport("TRIP_A", now)}); n != 1 {
			t.Fatal("new measurement did not recover")
		}
	}
}
