//go:build field

package realtime

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Dispatch is a scoring reference only. Never repair a device report from it.
type dispatchRecord struct {
	VehicleID                             string
	From, Until                           time.Time
	OffDuty                               bool
	TripID, RouteID, StartDate, StartTime string
	DelaySeconds                          *int
}

type dispatchStats struct {
	Reports, Ignored, PositionOnly, Correct, Wrong, Unverified int
	WithDispatchFields, TripChanges, DayChanges, Delayed       int
}

func (s dispatchStats) sufficient() bool {
	return s.Wrong == 0 && s.Unverified == 0 && s.WithDispatchFields > 0 &&
		s.TripChanges > 0 && s.DayChanges > 0 && s.Delayed > 0
}

// Select by vehicle and measurement time only. Multiple matches are
// unverified even when one reference agrees with the published trip.
func dispatchAt(records []dispatchRecord, at time.Time) (dispatchRecord, bool) {
	var found dispatchRecord
	for _, r := range records {
		if at.Before(r.From) || !at.Before(r.Until) {
			continue
		}
		if found.VehicleID != "" {
			return dispatchRecord{}, false
		}
		found = r
	}
	return found, found.VehicleID != ""
}

func readDispatchStream[T any](t *testing.T, input io.Reader, visit func(T)) {
	t.Helper()
	dec := json.NewDecoder(input)
	dec.DisallowUnknownFields()
	for n := 1; ; n++ {
		var row T
		if err := dec.Decode(&row); err == io.EOF {
			if n == 1 {
				t.Fatal("empty replay stream")
			}
			return
		} else if err != nil {
			t.Fatalf("invalid replay record %d", n)
		}
		visit(row)
	}
}

func replayDispatch(t *testing.T, schedule string, records, pushes io.Reader) dispatchStats {
	t.Helper()
	index := map[string][]dispatchRecord{}
	readDispatchStream(t, records, func(r dispatchRecord) {
		_, dayOK := parseDay(r.StartDate)
		if r.VehicleID == "" || r.From.IsZero() || !r.Until.After(r.From) ||
			(!r.OffDuty && (!dayOK || parseClock(r.StartTime) < 0 || r.TripID == "" || r.RouteID == "")) ||
			(r.OffDuty && (r.TripID != "" || r.RouteID != "" || r.StartDate != "" || r.StartTime != "")) {
			t.Fatal("incomplete or inconsistent dispatch interval")
		}
		index[r.VehicleID] = append(index[r.VehicleID], r)
	})
	var now, first time.Time
	store := NewStore(func() time.Time { return now })
	var stats dispatchStats
	last := map[string]dispatchRecord{}
	type push struct {
		ReceivedAt time.Time
		Vehicles   []struct {
			VehicleReport
			Latitude      *float64 `json:"latitude"`
			Longitude     *float64 `json:"longitude"`
			ServiceStatus string
		}
	}
	readDispatchStream(t, pushes, func(batch push) {
		if batch.ReceivedAt.IsZero() || batch.ReceivedAt.Before(now) || len(batch.Vehicles) == 0 || len(batch.Vehicles) > MaxBatch {
			t.Fatal("invalid or unordered GPS batch")
		}
		now = batch.ReceivedAt
		if first.IsZero() {
			first = now
		}
		var reports []VehicleReport
		latest := map[string]VehicleReport{}
		for _, v := range batch.Vehicles {
			r := v.VehicleReport
			if r.ID == "" || strings.TrimSpace(r.ID) != r.ID || r.RecordedAt == nil || v.Latitude == nil || v.Longitude == nil ||
				!ValidPosition(r.ID, *v.Latitude, *v.Longitude) {
				t.Fatal("invalid GPS observation")
			}
			r.Latitude, r.Longitude, r.ServiceStatus = *v.Latitude, *v.Longitude, v.ServiceStatus
			reports = append(reports, r)
			// A future outlier must not mask a valid earlier observation
			// that was actually published at the end of this batch.
			if now.Sub(*r.RecordedAt) > StaleAfter || r.RecordedAt.Sub(now) > MaxFutureSkew {
				continue
			}
			if prev := latest[r.ID]; prev.RecordedAt == nil || !r.RecordedAt.Before(*prev.RecordedAt) {
				latest[r.ID] = r
			}
		}
		stats.Reports += len(reports)
		store.Upsert("dispatch", schedule, reports)
		vehicles := store.ForSchedule("dispatch", schedule)
		checkPassengerFeed(t, now, vehicles)
		for _, v := range vehicles {
			report, ok := latest[v.ID]
			if !ok || !report.RecordedAt.Equal(v.Timestamp) {
				continue
			}
			if v.TripID == "" {
				stats.PositionOnly++
				continue
			}
			ref, ok := dispatchAt(index[v.ID], v.Timestamp)
			if !ok {
				stats.Unverified++
				continue
			}
			if ref.OffDuty || v.TripID != ref.TripID || v.RouteID != ref.RouteID || strconv.Itoa(v.ServiceDay) != ref.StartDate ||
				(report.StartTime != "" && parseClock(report.StartTime) != parseClock(ref.StartTime)) {
				stats.Wrong++
				continue
			}
			stats.Correct++
			if report.StartDate != ref.StartDate || parseClock(report.StartTime) != parseClock(ref.StartTime) {
				continue
			}
			stats.WithDispatchFields++
			if ref.DelaySeconds != nil && *ref.DelaySeconds > 0 {
				stats.Delayed++
			}
			if prev, ok := last[v.ID]; ok {
				if prev.TripID != ref.TripID {
					stats.TripChanges++
				}
				if prev.StartDate != ref.StartDate {
					stats.DayChanges++
				}
			}
			last[v.ID] = ref
		}
	})
	t.Logf("replay duration %s", now.Sub(first))
	stats.Ignored = stats.Reports - stats.PositionOnly - stats.Correct - stats.Wrong - stats.Unverified
	return stats
}

func TestGPSDispatchReplay(t *testing.T) {
	dir := os.Getenv("TRANSITLOOM_GPS_DISPATCH")
	if dir == "" {
		t.Fatal("set TRANSITLOOM_GPS_DISPATCH to the private replay directory")
	}
	open := func(name string) *os.File {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("cannot open %s", name)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	s := replayDispatch(t, filepath.Join(dir, "schedule.zip"), open("assignments.jsonl"), open("pushes.jsonl"))
	t.Logf("dispatch comparison %+v", s)
	if !s.sufficient() {
		t.Fatal("unresolved assignments or missing field coverage")
	}
}

// These fixtures test the scorer, never the provenance of an agency export.
func TestDispatchScoring(t *testing.T) {
	path := adjacentDaySchedule(t,
		"FIRST,24:00:00,24:00:00,ST1,1\nFIRST,24:15:00,24:15:00,ST2,2\n"+
			"SECOND,00:03:00,00:03:00,ST1,1\nSECOND,00:18:00,00:18:00,ST2,2\n")
	first := `{"vehicleId":"v","from":"2026-06-15T23:55:00Z","until":"2026-06-16T00:03:00Z","tripId":"FIRST","routeId":"L1","startDate":"20260615","startTime":"24:00:00","delaySeconds":80}`
	second := `{"vehicleId":"v","from":"2026-06-16T00:03:00Z","until":"2026-06-16T00:15:00Z","tripId":"SECOND","routeId":"L1","startDate":"20260616","startTime":"00:03:00"}`
	off := `{"vehicleId":"v","from":"2026-06-15T23:55:00Z","until":"2026-06-16T00:03:00Z","offDuty":true}`
	push := func(at, fields string) string {
		ts := "2026-06-16T00:" + at + "Z"
		return `{"receivedAt":"` + ts + `","vehicles":[{"recordedAt":"` + ts + `","id":"v","latitude":10,"longitude":20,` + fields + `}]}` + "\n"
	}
	a := `"tripId":"FIRST","startDate":"20260615","startTime":"24:00:00"`
	b := `"tripId":"SECOND","startDate":"20260616","startTime":"00:03:00"`
	intervals := first + "\n" + second
	for _, tc := range []struct {
		name, records, events string
		want                  dispatchStats
		enough                bool
	}{
		{"switch with a delayed overnight trip", intervals, push("02:00", a) + push("03:00", b) + push("03:15", b),
			dispatchStats{Reports: 3, Correct: 2, WithDispatchFields: 2, PositionOnly: 1, TripChanges: 1, DayChanges: 1, Delayed: 1}, true},
		{"internally plausible wrong assignment", intervals, push("02:00", b), dispatchStats{Reports: 1, Wrong: 1}, false},
		{"wrong planned departure", strings.Replace(first, "24:00:00", "24:01:00", 1), push("02:00", a), dispatchStats{Reports: 1, Wrong: 1}, false},
		{"outlier cannot hide a wrong assignment", first, strings.Replace(push("02:00", b), `}]}`, `},{"recordedAt":"2026-06-17T00:02:00Z","id":"v","latitude":10,"longitude":20,`+a+`}]}`, 1), dispatchStats{Reports: 2, Ignored: 1, Wrong: 1}, false},
		{"off duty", off, push("02:00", a), dispatchStats{Reports: 1, Wrong: 1}, false},
		{"no reference at exclusive end", first, push("03:00", a), dispatchStats{Reports: 1, Unverified: 1}, false},
		{"overlapping references", first + "\n" + off, push("02:00", a), dispatchStats{Reports: 1, Unverified: 1}, false},
		{"reference cannot fill missing fields", first, push("02:00", `"tripId":"FIRST"`), dispatchStats{Reports: 1, PositionOnly: 1}, false},
		{"device off duty", off, push("02:00", a+`,"serviceStatus":"outOfService"`), dispatchStats{Reports: 1, PositionOnly: 1}, false},
		{"conflicting readings in one batch", first, strings.Replace(push("02:00", a), `}]}`, `},{"recordedAt":"2026-06-16T00:02:00Z","id":"v","latitude":10,"longitude":20,`+b+`}]}`, 1), dispatchStats{Reports: 2, Ignored: 1, PositionOnly: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := replayDispatch(t, path, strings.NewReader(tc.records), strings.NewReader(tc.events))
			if got != tc.want || got.sufficient() != tc.enough {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
		})
	}
}
