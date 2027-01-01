//go:build field

package realtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Replay a static schedule.zip and pairs of GTFS-RT JSON snapshots named
// 01-v.json (VehiclePositions), 01-t.json (TripUpdates), etc. No network IO.
type fieldTrip struct {
	ID        string `json:"trip_id"`
	Route     string `json:"route_id"`
	Day       string `json:"start_date"`
	Start     string `json:"start_time"`
	Direction *int   `json:"direction_id"`
	Relation  string `json:"schedule_relationship"`
}
type fieldObservation struct {
	Timestamp int64
	Trip      fieldTrip
	Vehicle   struct{ ID string }
	Position  struct{ Latitude, Longitude float64 }
	Sequence  *int   `json:"current_stop_sequence"`
	Stop      string `json:"stop_id"`
	Status    string `json:"current_status"`
	Updates   []struct {
		Sequence           *int   `json:"stop_sequence"`
		Stop               string `json:"stop_id"`
		Arrival, Departure struct{ Time int64 }
	} `json:"stop_time_update"`
}
type fieldFrame struct {
	Header struct{ Timestamp int64 }
	Entity []struct {
		Vehicle fieldObservation
		Update  fieldObservation `json:"trip_update"`
	}
}

func fieldRead(t *testing.T, path string) fieldFrame {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f fieldFrame
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if f.Header.Timestamp == 0 || len(f.Entity) == 0 {
		t.Fatal("empty snapshot", path)
	}
	return f
}

// Select a reference without using the GPS trip ID, route or service date.
// A vehicle can carry updates for several FUTURE blocks at the same stop.
// Require an imminent stop event, a recent observation and one candidate.
func fieldReference(v fieldObservation, updates []fieldObservation) (fieldTrip, bool) {
	var ref fieldTrip
	for _, u := range updates {
		if len(u.Updates) == 0 || u.Trip.ID == "" || u.Trip.Day == "" || u.Trip.Route == "" || u.Trip.Relation != "" && u.Trip.Relation != "SCHEDULED" {
			continue
		}
		first := u.Updates[0]
		if dt := u.Timestamp - v.Timestamp; dt < -60 || dt > 60 || v.Stop == "" || first.Stop != v.Stop || v.Sequence == nil || first.Sequence == nil || *first.Sequence != *v.Sequence {
			continue
		}
		event := first.Arrival.Time
		if event == 0 {
			event = first.Departure.Time
		}
		if dt := event - v.Timestamp; dt < -300 || dt > 300 {
			continue
		}
		if ref.ID != "" {
			return fieldTrip{}, false
		}
		ref = u.Trip
	}
	return ref, ref.ID != ""
}

func TestGPSFieldReplay(t *testing.T) {
	dir := os.Getenv("TRANSITLOOM_GPS_FIELD")
	if dir == "" {
		t.Fatal("set TRANSITLOOM_GPS_FIELD to the local replay directory")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*-v.json"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no field data", err)
	}
	schedule := filepath.Join(dir, "schedule.zip")
	var now time.Time
	store := NewStore(func() time.Time { return now })
	stats := map[string]int{}
	vehicles := map[string]bool{}
	measurements, verified := map[obsKey]bool{}, map[obsKey]bool{}
	var first time.Time
	for _, path := range paths {
		frame := fieldRead(t, path)
		updates := fieldRead(t, strings.TrimSuffix(path, "-v.json")+"-t.json")
		byVehicle := map[string][]fieldObservation{}
		for _, e := range updates.Entity {
			u := e.Update
			byVehicle[u.Vehicle.ID] = append(byVehicle[u.Vehicle.ID], u)
		}
		now = time.Unix(frame.Header.Timestamp, 0).UTC()
		if first.IsZero() {
			first = now
		}
		observations := map[string]fieldObservation{}
		var reports, swapped []VehicleReport
		for _, e := range frame.Entity {
			v := e.Vehicle
			if v.Vehicle.ID == "" || v.Timestamp == 0 || v.Trip.ID == "" {
				t.Fatal("incomplete position")
			}
			vehicles[v.Vehicle.ID] = true
			observations[v.Vehicle.ID] = v
			recorded := time.Unix(v.Timestamp, 0).UTC()
			measurements[obsKey{v.Vehicle.ID, recorded}] = true
			r := VehicleReport{ID: v.Vehicle.ID, Latitude: v.Position.Latitude, Longitude: v.Position.Longitude, Line: v.Trip.Route, TripID: v.Trip.ID, RecordedAt: &recorded}
			r.GPSContext = GPSContext{StartDate: v.Trip.Day, StartTime: v.Trip.Start, DirectionID: v.Trip.Direction, ScheduleRelationship: v.Trip.Relation, CurrentStatus: v.Status, StopID: v.Stop, CurrentStopSequence: v.Sequence}
			reports = append(reports, r)
			// Negative control: another observed departure on the same route.
			// Change only the ID, keeping this vehicle's actual start time.
			if v.Trip.Start != "" && v.Trip.Relation == "SCHEDULED" {
				for _, other := range frame.Entity {
					alt := other.Vehicle.Trip
					if alt.Route == v.Trip.Route && alt.ID != v.Trip.ID && alt.Start != "" && alt.Start != v.Trip.Start && alt.Relation == "SCHEDULED" {
						r.TripID = alt.ID
						swapped = append(swapped, r)
						break
					}
				}
			}
		}
		for len(swapped) > 0 {
			n := min(MaxBatch, len(swapped))
			a, m := store.Upsert(filepath.Base(path), schedule, swapped[:n])
			stats["swapped"] += a
			stats["wrongSwaps"] += m
			for i := range swapped[:n] {
				swapped[i].GPSContext = GPSContext{}
			}
			_, legacy := store.Upsert("id-only-"+filepath.Base(path), schedule, swapped[:n])
			stats["wrongIdOnly"] += legacy
			swapped = swapped[n:]
		}
		stats["input"] += len(reports)
		for len(reports) > 0 {
			n := min(MaxBatch, len(reports))
			accepted, _ := store.Upsert("field", schedule, reports[:n])
			stats["accepted"] += accepted
			reports = reports[n:]
		}
		published := store.ForSchedule("field", schedule)
		checkPassengerFeed(t, now, published)
		for _, v := range published {
			raw, ok := observations[v.ID]
			if !ok || raw.Timestamp != v.Timestamp.Unix() {
				continue
			}
			ref, known := fieldReference(raw, byVehicle[v.ID])
			if known {
				stats["references"]++
			}
			if v.TripID == "" {
				stats["unassigned"]++
				continue
			}
			stats["assigned"]++
			if raw.Trip.ID != v.TripID || raw.Trip.Route != v.RouteID || raw.Trip.Day != strconv.Itoa(v.ServiceDay) {
				stats["badInput"]++
			}
			if known {
				stats["crossChecked"]++
				verified[obsKey{v.ID, v.Timestamp.UTC()}] = true
				if ref.ID != v.TripID || ref.Route != v.RouteID || ref.Day != strconv.Itoa(v.ServiceDay) {
					stats["wrongTrip"]++
				}
			}
			if raw.Sequence == nil || v.CurrentStopSequence != *raw.Sequence || v.CurrentStopID != raw.Stop {
				stats["stopMismatch"]++
				stats[raw.Status]++
			}
		}
	}
	stats["measurements"] = len(measurements)
	stats["distinctChecks"] = len(verified)
	t.Logf("frames=%d vehicles=%d first=%s last=%s stats=%v", len(paths), len(vehicles), first, now, stats)
	// Do not let a bridge that simply suppresses every assignment pass.
	if stats["swapped"] == 0 || stats["crossChecked"] == 0 || stats["crossChecked"]*5 < stats["references"]*4 ||
		stats["accepted"] != stats["assigned"]+stats["unassigned"] || stats["wrongIdOnly"]+stats["wrongSwaps"]+stats["wrongTrip"]+stats["badInput"]+stats["stopMismatch"] > 0 {
		t.Fail()
	}
}

// Verify the passenger-facing protobuf as well as the in-memory decisions.
func checkPassengerFeed(t *testing.T, at time.Time, vehicles []Vehicle) {
	t.Helper()
	entities := findAll(decode(t, WriteFeedMessage(at, nil, vehicles)), 2)
	read := func(id string, kind int) []field {
		t.Helper()
		if len(entities) == 0 {
			t.Fatal("missing entity")
		}
		entity := decode(t, entities[0].b)
		entities = entities[1:]
		if text(t, entity, 1) != id {
			t.Fatal("wrong entity order or vehicle ID")
		}
		return decode(t, find(t, entity, kind).b)
	}
	for _, v := range vehicles {
		pos := read("tl-vp-"+v.ID, 4)
		if v.TripID == "" {
			for _, desc := range findAll(pos, 1) {
				if len(findAll(decode(t, desc.b), 1)) != 0 {
					t.Fatal("unassigned vehicle leaked a trip")
				}
			}
			if len(findAll(pos, 3))+len(findAll(pos, 4))+len(findAll(pos, 7)) != 0 {
				t.Fatal("unassigned vehicle leaked a stop")
			}
			continue
		}
		update := read("tl-tu-"+v.ID, 3)
		for _, body := range [][]field{pos, update} {
			desc := decode(t, find(t, body, 1).b)
			if text(t, desc, 1) != v.TripID || text(t, desc, 3) != strconv.Itoa(v.ServiceDay) || text(t, desc, 5) != v.RouteID {
				t.Fatal("incorrect published departure")
			}
		}
		current := decode(t, find(t, update, 2).b)
		if text(t, pos, 7) != v.CurrentStopID || text(t, current, 4) != v.CurrentStopID || int(find(t, pos, 3).v) != v.CurrentStopSequence || int(find(t, current, 1).v) != v.CurrentStopSequence {
			t.Fatal("incorrect stop in public feed")
		}
		if v.CurrentStatus != "" && find(t, pos, 4).v != map[string]uint64{"INCOMING_AT": 0, "STOPPED_AT": 1, "IN_TRANSIT_TO": 2}[v.CurrentStatus] {
			t.Fatal("incorrect stop status")
		}
	}
	if len(entities) != 0 {
		t.Fatal("extra entities")
	}
}
