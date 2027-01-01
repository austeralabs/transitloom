package realtime

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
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

func writeZip(t testing.TB, path string, files map[string]string) {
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

func tripReport(id, tripID string, lat, lon float64) VehicleReport {
	r := report(id, lat, lon)
	r.TripID = tripID
	return r
}

func assertUnmatchedPublic(t *testing.T, v Vehicle) {
	t.Helper()
	if v.TripID != "" || v.CurrentStopID != "" || v.CurrentStopName != "" || v.CurrentStopSequence != 0 ||
		v.DelaySeconds != nil || len(v.StopUpdates) != 0 ||
		v.MatchStatus != "" || v.MatchMethod != "" || v.MatchReason != "" || v.ServiceDay != 0 {
		t.Fatalf("unexpected trip, stop or private match fields: %+v", v)
	}
}

func TestPrepareDoesNotPublish(t *testing.T) {
	s, now, path := newTestStore(t)
	s.Upsert("feed", path, []VehicleReport{tripReport("bus", "T1", 38.4350, 27.1686)})
	before := s.Active("feed")
	cached := s.schedules[path]
	reports := []VehicleReport{report("bus", 38.4189, 27.1287), report("private", 0, 0)}
	got, err := s.Prepare(t.Context(), path, reports, *now)
	if err != nil || len(got) != 2 || got[0].TripID != "T1" || got[0].DelaySeconds == nil || *got[0].DelaySeconds != 120 || got[1].TripID != "" {
		t.Fatalf("prepared %+v, err %v", got, err)
	}
	if !reflect.DeepEqual(s.Active("feed"), before) || len(s.feeds) != 1 || s.schedules[path] != cached {
		t.Fatal("preparation changed a public feed or replaced its schedule")
	}
	if active, matched := s.Counts("feed"); active != 1 || matched != 1 {
		t.Fatalf("public counts %d, %d", active, matched)
	}
}

func TestFleetDecisionsStayPrivate(t *testing.T) {
	s, now, path := newTestStore(t)
	var gps VehicleReport
	if err := json.Unmarshal([]byte(`{"id":"bus","line":"M1","tripId":"T1","latitude":38.4189,"longitude":27.1287,"serviceStatus":"outOfService"}`), &gps); err != nil {
		t.Fatal(err)
	}
	if gps.ServiceStatus != "" {
		t.Fatal("GPS accepted an agency-only field")
	}
	if _, matched := s.Upsert("feed", path, []VehicleReport{gps}); matched != 1 {
		t.Fatal("lost the GPS assignment")
	}
	before := s.Active("feed")
	off := gps
	off.ServiceStatus = "outOfService"
	old := gps
	stale := now.Add(-StaleAfter - time.Second)
	old.RecordedAt = &stale
	in := report("next", 38.4189, 27.1287)
	got, err := s.PrepareFleet(t.Context(), path, []VehicleReport{off, old, in}, *now, nil)
	if err != nil || len(got) != 2 || got[0].MatchStatus != "offDuty" || got[0].TripID != "" || got[1].TripID != "T1" {
		t.Fatalf("private batch: %+v, %v", got, err)
	}
	if !reflect.DeepEqual(s.Active("feed"), before) {
		t.Fatal("private decisions changed published GPS positions")
	}
}

func TestPrepareCancellation(t *testing.T) {
	s, now, path := newTestStore(t)
	reports := []VehicleReport{report("bus", 38.4189, 27.1287)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.schedules[path] = &cachedSchedule{used: *now, load: func() (*schedule, error) {
		cancel()
		return nil, nil
	}}
	if got, err := s.Prepare(ctx, path, reports, *now); err != context.Canceled || got != nil || len(s.matching) != 0 {
		t.Fatalf("canceled during load: %+v, %v, slots %d", got, err, len(s.matching))
	}
	for range cap(s.matching) {
		s.matching <- struct{}{}
	}
	waiting, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := s.Prepare(waiting, "", reports, *now)
		done <- err
	}()
	select {
	case err := <-done:
		if err != context.DeadlineExceeded {
			t.Fatalf("did not wait for a matching slot: %v", err)
		}
	case <-time.After(2 * time.Second):
		<-s.matching
		t.Fatal("preparation blocked after cancellation")
	}
}

func TestVehicleMatchesTripOnSchedule(t *testing.T) {
	store, _, path := newTestStore(t)
	speed := float32(36)
	r := tripReport("35-104", "T1", 38.4189, 27.1287)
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

func TestSnapshotKeepsNamesFromEachPublishedSchedule(t *testing.T) {
	store, _, path := newTestStore(t)
	store.Upsert("feed", path, []VehicleReport{tripReport("a", "T1", 38.4189, 27.1287)})

	next := maps.Clone(sampleGTFS)
	next["routes.txt"] = "route_id,route_short_name,route_long_name,route_type\nR1,,New Line,1\nR2,,,1\n"
	next["stops.txt"] = strings.ReplaceAll(next["stops.txt"], "Konak", "New Stop")
	newPath := filepath.Join(t.TempDir(), "next.zip")
	writeZip(t, newPath, next)
	store.Upsert("feed", newPath, []VehicleReport{
		{ID: "c", Line: "R2", Latitude: 41, Longitude: 29},
		{ID: "b", TripID: "T1", Latitude: 38.4189, Longitude: 27.1287},
	})

	asOf, positions := store.Snapshot("feed")
	if !asOf.Equal(t0) || len(positions) != 3 {
		t.Fatalf("snapshot at %v with %d vehicles", asOf, len(positions))
	}
	for i, want := range []struct{ id, label, stop string }{
		{"a", "M1", "Konak"},
		{"b", "New Line", "New Stop"},
		{"c", "R2", ""},
	} {
		v := positions[i]
		if v.ID != want.id || v.RouteLabel != want.label || v.CurrentStopName != want.stop {
			t.Errorf("got %q, %q, %q, want %+v", v.ID, v.RouteLabel, v.CurrentStopName, want)
		}
	}
}

func TestVehicleOutsideTripWindowIsNotMatched(t *testing.T) {
	store, now, path := newTestStore(t)
	*now = time.Date(2026, 11, 25, 5, 0, 0, 0, time.UTC) // 08:00 local, an hour before T1
	if _, matched := store.Upsert("feed", path, []VehicleReport{tripReport("bus", "T1", 38.4189, 27.1287)}); matched != 0 {
		t.Fatal("matched before the trip window")
	}
	v := store.Active("feed")[0]
	assertUnmatchedPublic(t, v)
	if v.RouteID != "R1" {
		t.Fatalf("unmatched route should still come from the line: %+v", v)
	}
}

func TestPositionsWithoutScheduleAreStoredUnmatched(t *testing.T) {
	store, _, _ := newTestStore(t)
	if accepted, matched := store.Upsert("feed", "", []VehicleReport{tripReport("a", "T1", 38.4, 27.1)}); accepted != 1 || matched != 0 {
		t.Fatalf("no zip: accepted %d matched %d", accepted, matched)
	}
	assertUnmatchedPublic(t, store.Active("feed")[0])
	missing := filepath.Join(t.TempDir(), "gone.zip")
	if accepted, matched := store.Upsert("feed", missing, []VehicleReport{tripReport("a", "T1", 38.4, 27.1)}); accepted != 1 || matched != 0 {
		t.Fatalf("missing zip: accepted %d matched %d", accepted, matched)
	}
	assertUnmatchedPublic(t, store.Active("feed")[0])
}

func TestScheduleIsReadOncePerPath(t *testing.T) {
	store, _, path := newTestStore(t)
	store.Upsert("feed", path, []VehicleReport{tripReport("a", "T1", 38.4189, 27.1287)})
	if err := os.WriteFile(path, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, matched := store.Upsert("feed", path, []VehicleReport{tripReport("a", "T1", 38.4189, 27.1287)}); matched != 1 {
		t.Fatal("second push reread the zip instead of using the cached schedule")
	}
}

func TestPositionsExpireAfterFiveMinutes(t *testing.T) {
	store, now, path := newTestStore(t)
	store.Upsert("feed", path, []VehicleReport{tripReport("a", "T1", 38.4189, 27.1287)})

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
	a, b := tripReport("a", "T1", 38.4189, 27.1287), tripReport("b", "T1", 38.4189, 27.1287)
	a.RecordedAt, b.RecordedAt = &old, &future
	accepted, matched := store.Upsert("feed", path, []VehicleReport{a, b, tripReport("c", "T1", 38.4189, 27.1287)})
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

func TestExplicitTripAcrossMidnight(t *testing.T) {
	// 00:12 on November 26 in Istanbul is 24:12 on the previous service day.
	night := time.Date(2026, 11, 25, 21, 12, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, first, last, exceptions string
		now                           time.Time
		wantDelay                     bool
	}{
		{"overnight", "24:10:00", "24:20:00", "", night, true},
		{"today cancelled", "24:10:00", "24:20:00", "W,20261126,2", night, true},
		{"yesterday cancelled", "24:10:00", "24:20:00", "W,20261125,2", night, false},
		{"daytime", "09:10:00", "09:20:00", "", t0, true},
		{"untimed stop", "", "24:20:00", "", night, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := maps.Clone(sampleGTFS)
			files["stop_times.txt"] = strings.NewReplacer("09:10:00", tc.first, "09:20:00", tc.last).Replace(files["stop_times.txt"])
			files["calendar_dates.txt"] = "service_id,date,exception_type\n" + tc.exceptions + "\n"
			path := filepath.Join(t.TempDir(), "gtfs.zip")
			writeZip(t, path, files)
			s := NewStore(func() time.Time { return tc.now })
			for _, id := range []string{"T1", ""} {
				r := report("bus", 38.4189, 27.1287)
				r.TripID = id
				accepted, matched := s.Upsert("feed", path, []VehicleReport{r})
				if accepted != 1 {
					t.Fatalf("explicit %q: report rejected", id)
				}
				v := s.Active("feed")[0]
				if id == "" || !tc.wantDelay {
					if matched != 0 {
						t.Errorf("explicit %q: matched %d, want 0", id, matched)
					}
					assertUnmatchedPublic(t, v)
					continue
				}
				if matched != 1 || v.TripID != "T1" || v.DelaySeconds == nil || *v.DelaySeconds != 120 || len(v.StopUpdates) != 2 {
					t.Errorf("explicit %q: want 120s delay, got %+v", id, v)
				}
				// The 24:10 departure belongs to November 25 even after midnight.
				msg := WriteFeedMessage(tc.now, nil, s.ForSchedule("feed", path))
				entities := findAll(decode(t, msg), 2)
				if len(entities) != 2 {
					t.Fatalf("expected a position and a trip update, got %d entities", len(entities))
				}
				for _, e := range entities {
					entity := decode(t, e.b)
					kind := 4 // VehiclePosition
					if len(findAll(entity, 3)) != 0 {
						kind = 3 // TripUpdate
					}
					payload := decode(t, find(t, entity, kind).b)
					desc := decode(t, find(t, payload, 1).b)
					if date := text(t, desc, 3); date != "20261125" {
						t.Fatalf("wrong trip start_date %q", date)
					}
				}
				for _, update := range v.StopUpdates {
					if update.DelaySeconds != 120 {
						t.Errorf("stop %s: delay %ds, want 120s", update.StopID, update.DelaySeconds)
					}
				}
			}
			// Prepare keeps the legacy behavior for pilot comparisons.
			r := report("bus", 38.4189, 27.1287)
			prepared, err := s.Prepare(t.Context(), path, []VehicleReport{r}, tc.now)
			if err != nil || len(prepared) != 1 || (tc.wantDelay && (prepared[0].TripID != "T1" || prepared[0].DelaySeconds == nil || *prepared[0].DelaySeconds != 120)) {
				t.Fatalf("legacy Prepare: %+v, err %v", prepared, err)
			}
		})
	}
}

func TestEarlyVehicleBeforeMidnight(t *testing.T) {
	// At 23:59 the first trip of tomorrow (00:01) is two minutes early.
	files := maps.Clone(sampleGTFS)
	files["stop_times.txt"] = strings.NewReplacer("09:10:00", "00:01:00", "09:20:00", "00:11:00").Replace(files["stop_times.txt"])
	files["calendar_dates.txt"] = "service_id,date,exception_type\nW,20261125,2\n"
	path := filepath.Join(t.TempDir(), "gtfs.zip")
	writeZip(t, path, files)
	s := NewStore(func() time.Time { return time.Date(2026, 11, 25, 20, 59, 0, 0, time.UTC) })
	r := tripReport("bus", "T1", 38.4189, 27.1287)
	if accepted, matched := s.Upsert("feed", path, []VehicleReport{r}); accepted != 1 || matched != 1 {
		t.Fatalf("explicit T1: accepted %d matched %d", accepted, matched)
	}
	v := s.Active("feed")[0]
	if v.TripID != "T1" || v.DelaySeconds == nil || *v.DelaySeconds != -120 || len(v.StopUpdates) != 2 || v.StopUpdates[0].DelaySeconds != -120 {
		t.Errorf("explicit T1: want -120s, got %+v", v)
	}
	r.TripID = ""
	if accepted, matched := s.Upsert("feed", path, []VehicleReport{r}); accepted != 1 || matched != 0 {
		t.Fatalf("without tripId: accepted %d matched %d", accepted, matched)
	}
	assertUnmatchedPublic(t, s.Active("feed")[0])
}

func TestConcurrentReportsKeepNewest(t *testing.T) {
	_, _, path := newTestStore(t)
	started, resume := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	s := NewStore(func() time.Time {
		if first.CompareAndSwap(false, true) {
			close(started)
			<-resume
			return t0.Add(-time.Minute)
		}
		return t0
	})
	done := make(chan int, 1)
	go func() {
		accepted, _ := s.Upsert("feed", path, []VehicleReport{
			tripReport("bus", "T1", 38.4189, 27.1287), tripReport("second", "T1", 38.4189, 27.1287),
		})
		done <- accepted
	}()
	<-started
	s.Upsert("feed", path, []VehicleReport{tripReport("bus", "T1", 38.4350, 27.1686)})
	s.Upsert("other", "", []VehicleReport{report("bus", 40, 29)})
	close(resume)
	if accepted := <-done; accepted != 1 {
		t.Fatalf("accepted %d late reports, want only second", accepted)
	}
	got := s.Active("feed")
	if len(got) != 2 || got[0].ID != "bus" || got[0].CurrentStopID != "S2" || !got[1].Timestamp.Equal(t0.Add(-time.Minute)) {
		t.Fatalf("unexpected positions: %+v", got)
	}
	if other := s.Active("other"); len(other) != 1 || other[0].Latitude != 40 {
		t.Fatalf("other feed changed: %+v", other)
	}
}

func TestReportExpiresBeforeCommit(t *testing.T) {
	now := t0
	s := NewStore(func() time.Time {
		current := now
		now = t0.Add(2 * time.Second)
		return current
	})
	old := t0.Add(-StaleAfter + time.Second)
	r := report("bus", 38.4189, 27.1287)
	r.RecordedAt = &old
	if accepted, _ := s.Upsert("feed", "", []VehicleReport{r}); accepted != 0 {
		t.Fatal("stored a position that expired during the push")
	}
}

func TestPublicMatchWindowWithinBatch(t *testing.T) {
	s, now, path := newTestStore(t)
	atLimit := t0.Add(38 * time.Minute) // 09:50, thirty minutes after the final stop
	reports := []VehicleReport{tripReport("before", "T1", 38.4350, 27.1686), tripReport("after", "T1", 38.4350, 27.1686)}
	*now = atLimit
	after := atLimit.Add(time.Second)
	reports[0].RecordedAt, reports[1].RecordedAt = &atLimit, &after
	if accepted, matched := s.Upsert("feed", path, reports); accepted != 2 || matched != 1 {
		t.Fatalf("accepted %d matched %d, want 2 and 1", accepted, matched)
	}
	got := s.Active("feed")
	assertUnmatchedPublic(t, got[0])
	if got[1].TripID != "T1" {
		t.Fatalf("wrong time window: %+v", got)
	}
}

func TestConcurrentFleetCapacity(t *testing.T) {
	s, _, path := newTestStore(t)
	var wg sync.WaitGroup
	var total atomic.Int32
	for batch := range 6 {
		wg.Go(func() {
			reports := make([]VehicleReport, MaxBatch)
			for i := range reports {
				reports[i] = tripReport(fmt.Sprintf("%d-%d", batch, i), "T1", 38.4189, 27.1287)
			}
			accepted, matched := s.Upsert("feed", path, reports)
			total.Add(int32(accepted))
			if accepted != matched {
				t.Errorf("accepted %d matched %d", accepted, matched)
			}
			if active, matched := s.Counts("feed"); active != matched || active > MaxVehiclesPerFeed {
				t.Errorf("active %d matched %d", active, matched)
			}
			positions := s.Active("feed")
			for i := 1; i < len(positions); i++ {
				if positions[i-1].ID >= positions[i].ID {
					t.Error("unordered or duplicate vehicle")
					break
				}
			}
		})
	}
	wg.Wait()
	if total.Load() != MaxVehiclesPerFeed || len(s.Active("feed")) != MaxVehiclesPerFeed {
		t.Fatalf("accepted %d vehicles, want %d", total.Load(), MaxVehiclesPerFeed)
	}
	v := s.Active("feed")[0]
	if accepted, _ := s.Upsert("feed", path, []VehicleReport{tripReport(v.ID, "T1", 38.4350, 27.1686)}); accepted != 1 {
		t.Fatal("rejected update to existing vehicle at capacity")
	}
}

func TestPublicUpsertNeverGuessesDelayedHeadwayTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "headway.zip")
	writeZip(t, path, lineGTFS)
	// T1 leaves A at 09:00 and T2 leaves A at 09:03; each leg is 2 minutes.
	// A bus running 2 minutes late on T1 is 1 minute early on T2 at every stop.
	now := time.Date(2026, 11, 25, 6, 2, 0, 0, time.UTC) // 09:02 local
	s := NewStore(func() time.Time { return now })
	for i, lon := range []float64{27, 27.0114, 27.0228, 27.0342} {
		r := VehicleReport{ID: "bus", Line: "M1", Latitude: 38, Longitude: lon}
		legacy, err := s.Prepare(t.Context(), path, []VehicleReport{r}, now)
		if err != nil || len(legacy) != 1 || legacy[0].TripID != "T2" {
			t.Fatalf("stop %d legacy Prepare: %+v, err %v", i, legacy, err)
		}
		if i == 1 {
			r.StartDate, r.StartTime = "20261125", "09:00:00"
			r.TripID = "T1"
		}
		accepted, matched := s.Upsert("feed", path, []VehicleReport{r})
		got := s.Active("feed")
		if accepted != 1 || len(got) != 1 || got[0].Longitude != lon || got[0].RouteID != "R1" {
			t.Fatalf("stop %d: accepted %d, positions %+v", i, accepted, got)
		}
		v := got[0]
		if r.TripID != "" {
			if matched != 1 || v.TripID != "T1" || v.CurrentStopID != "B" || v.DelaySeconds == nil || *v.DelaySeconds != 120 {
				t.Fatalf("explicit T1 match: %+v", v)
			}
		} else {
			if matched != 0 {
				t.Fatalf("stop %d: matched without a trip ID", i)
			}
			assertUnmatchedPublic(t, v)
		}
		now = now.Add(2 * time.Minute)
	}
}

func TestPublicUpsertExplicitTripValidation(t *testing.T) {
	files := maps.Clone(sampleGTFS)
	files["routes.txt"] += "R2,M2,Other,3\nR3,SH,Shared A,3\nR4,SH,Shared B,3\n"
	files["calendar_dates.txt"] = "service_id,date,exception_type\nW,20261126,2\n"
	files["trips.txt"] += "R3,W,T3\nR4,W,T4\nR1,W,TLOOP_AMB\nR1,W,TLOOP_OK\nR1,W,TUNTIMED\n"
	files["stop_times.txt"] += "" +
		"T3,09:10:00,09:10:00,S1,1\nT3,09:20:00,09:20:00,S2,2\n" +
		"T4,09:10:00,09:10:00,S1,1\nT4,09:20:00,09:20:00,S2,2\n" +
		"TLOOP_AMB,09:11:00,09:11:00,S1,1\nTLOOP_AMB,09:13:00,09:13:00,S1,3\n" +
		"TLOOP_OK,08:10:00,08:10:00,S1,1\nTLOOP_OK,09:12:00,09:12:00,S1,3\n" +
		"TUNTIMED,,,S1,1\nTUNTIMED,09:20:00,09:20:00,S2,2\n"
	path := filepath.Join(t.TempDir(), "gtfs.zip")
	writeZip(t, path, files)

	for _, tc := range []struct {
		name, line, tripID string
		lat, lon           float64
		at                 time.Time
		wantTrip           string
		wantRoute          string
		wantSeq            int
	}{
		{"valid explicit", "M1", "T1", 38.4189, 27.1287, t0, "T1", "R1", 1},
		{"valid lowercase line and trimmed trip", "m1", " T1 ", 38.4189, 27.1287, t0, "T1", "R1", 1},
		{"valid route id", "R1", "T1", 38.4189, 27.1287, t0, "T1", "R1", 1},
		{"valid trip without line", "", "T1", 38.4189, 27.1287, t0, "T1", "R1", 1},
		{"valid shared short name", "SH", "T4", 38.4189, 27.1287, t0, "T4", "R4", 1},
		{"missing tripId", "M1", "", 38.4189, 27.1287, t0, "", "R1", 0},
		{"shared short name without tripId", "SH", "", 38.4189, 27.1287, t0, "", "", 0},
		{"invalid tripId does not fall back", "M1", "unknown", 38.4189, 27.1287, t0, "", "R1", 0},
		{"invalid tripId without line", "", "unknown", 38.4189, 27.1287, t0, "", "", 0},
		{"unknown line with valid tripId", "bad", "T1", 38.4189, 27.1287, t0, "", "", 0},
		{"wrong route for explicit tripId", "M2", "T1", 38.4189, 27.1287, t0, "", "R2", 0},
		{"cancelled service day", "M1", "T1", 38.4189, 27.1287, t0.AddDate(0, 0, 1), "", "R1", 0},
		{"too early", "M1", "T1", 38.4189, 27.1287, t0.Add(-17*time.Minute - time.Second), "", "R1", 0},
		{"too late", "M1", "T1", 38.4189, 27.1287, t0.Add(38*time.Minute + time.Second), "", "R1", 0},
		{"far from stops", "M1", "T1", 39.0, 27.0, t0, "", "R1", 0},
		{"ambiguous loop visit", "M1", "TLOOP_AMB", 38.4189, 27.1287, t0, "", "R1", 0},
		{"unambiguous second visit", "M1", "TLOOP_OK", 38.4189, 27.1287, t0, "TLOOP_OK", "R1", 3},
		{"untimed nearest stop", "M1", "TUNTIMED", 38.4189, 27.1287, t0, "", "R1", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewStore(func() time.Time { return tc.at })
			r := VehicleReport{ID: "bus", Line: tc.line, TripID: tc.tripID, Latitude: tc.lat, Longitude: tc.lon}
			r.StartDate, r.StartTime = "20261125", "09:10:00"
			switch tc.tripID {
			case "TLOOP_OK":
				r.StartTime = "08:10:00"
			case "TLOOP_AMB":
				r.StartTime = "09:11:00"
			case "TUNTIMED":
				r.StartTime = "09:20:00"
			}
			accepted, matched := s.Upsert("feed", path, []VehicleReport{r})
			if accepted != 1 {
				t.Fatalf("accepted %d, want 1", accepted)
			}
			v := s.Active("feed")[0]
			if v.Latitude != tc.lat || v.Longitude != tc.lon {
				t.Fatalf("position lost: %+v", v)
			}
			if tc.wantTrip == "" {
				if matched != 0 {
					t.Fatalf("matched %d, want 0 (%+v)", matched, v)
				}
				assertUnmatchedPublic(t, v)
				if v.RouteID != tc.wantRoute {
					t.Fatalf("route %q, want %q", v.RouteID, tc.wantRoute)
				}
				return
			}
			if matched != 1 || v.TripID != tc.wantTrip || v.RouteID != tc.wantRoute || v.CurrentStopSequence != tc.wantSeq || v.DelaySeconds == nil || len(v.StopUpdates) == 0 {
				t.Fatalf("got %+v, want trip %q route %q seq %d", v, tc.wantTrip, tc.wantRoute, tc.wantSeq)
			}
		})
	}
}

func TestScheduleLoadFailureCanRetry(t *testing.T) {
	s, _, path := newTestStore(t)
	if err := os.WriteFile(path, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s.schedule(path, t0) != nil {
		t.Fatal("loaded a broken schedule")
	}
	writeZip(t, path, sampleGTFS)
	if s.schedule(path, t0) == nil {
		t.Fatal("cached a failed load")
	}
}

func fleetFixture(b *testing.B) (*Store, string, []VehicleReport) {
	b.Helper()
	files := maps.Clone(sampleGTFS)
	var trips, times strings.Builder
	trips.WriteString("route_id,service_id,trip_id\n")
	times.WriteString("trip_id,arrival_time,departure_time,stop_id,stop_sequence\n")
	for i := range 10000 {
		fmt.Fprintf(&trips, "R1,W,T%d\n", i)
		hour, offset := i%25, i/25
		start := fmt.Sprintf("%02d:%02d:%02d", hour, 10+offset/60, offset%60)
		fmt.Fprintf(&times, "T%d,%s,%s,S1,1\nT%d,%02d:20:00,%02d:20:00,S2,2\n", i, start, start, i, hour, hour)
	}
	files["trips.txt"], files["stop_times.txt"] = trips.String(), times.String()
	path := filepath.Join(b.TempDir(), "fleet.zip")
	writeZip(b, path, files)
	s := NewStore(func() time.Time { return t0 })
	batch := make([]VehicleReport, MaxBatch)
	for i := range batch {
		offset := i % 400
		batch[i] = VehicleReport{ID: fmt.Sprint(i), TripID: fmt.Sprintf("T%d", 9+25*offset), Latitude: 38.4189, Longitude: 27.1287,
			GPSContext: GPSContext{StartDate: "20261125", StartTime: fmt.Sprintf("09:%02d:%02d", 10+offset/60, offset%60)}}
	}
	if _, matched := s.Upsert("busy", path, batch); matched != len(batch) {
		b.Fatalf("matched %d of %d", matched, len(batch))
	}
	s.Upsert("other", "", batch)
	return s, path, batch
}

func BenchmarkFleetPush(b *testing.B) {
	s, path, batch := fleetFixture(b)
	for b.Loop() {
		s.Upsert("busy", path, batch)
	}
}

func BenchmarkFleetReadDuringPush(b *testing.B) {
	s, path, batch := fleetFixture(b)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				s.Upsert("busy", path, batch)
			}
		}
	}()
	defer func() { close(stop); <-done }()
	for b.Loop() {
		s.Counts("other")
	}
}
