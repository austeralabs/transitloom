//go:build pilot

package vehiclepull_test

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/realtime"
	"github.com/austeralabs/transitloom/internal/vehiclepull"
)

func TestPilotReplayCases(t *testing.T) {
	anchor := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	path := timetable(t, anchor)
	cases := replayCases(anchor)
	byName := make(map[string]replayCase)
	for _, c := range cases {
		byName[c.name] = c
	}
	late, early := byName["late"], byName["early"]
	if len(late.frames) == 0 || !reflect.DeepEqual(late.frames, early.frames) {
		t.Fatal("the late and early assignments must have identical observations")
	}
	for id, want := range late.assignments {
		if other, ok := early.assignments[id]; !ok || want.trip == other.trip {
			t.Fatalf("%s: identical input needs two distinct assignments", id)
		}
	}

	// These are measurements of the original stateless matcher, not acceptance targets.
	for _, tc := range []struct {
		name                              string
		samples, hints, badHints, correct int
	}{
		{"onTime", 6510, 0, 0, 90},
		{"late", 6510, 0, 0, 0},
		{"early", 6510, 0, 0, 90},
		{"initialCode", 6510, 30, 0, 30},
		{"growingDelay", 6750, 0, 0, 30},
		{"wrongCode", 6510, 6510, 3, 87},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := byName[tc.name]
			hints, badHints := checkReplayInputs(t, c)
			if hints != tc.hints || badHints != tc.badHints {
				t.Fatalf("got %d hints (%d incorrect), want %d (%d incorrect)", hints, badHints, tc.hints, tc.badHints)
			}
			result := replay(t, path, c, original)
			t.Logf("frames=%d samples=%d wrong=%d changes=%d correctCheckpoints=%d/90 hints=%d badHints=%d",
				len(c.frames), result.samples, result.wrong, result.changes, result.checks.right, hints, badHints)
			if result.samples != tc.samples || result.right+result.wrong != result.samples || result.checks.total() != 90 || result.checks.right != tc.correct {
				t.Errorf("want %d samples and %d/90 correct checkpoints", tc.samples, tc.correct)
			}
			// Even on time, each leg has one false assignment halfway between stops, then a return.
			if tc.name == "onTime" && (result.wrong != 540 || result.changes != 1080) {
				t.Errorf("on-time reference: want 540 wrong assignments and 1080 changes")
			}
		})
	}
}

func checkReplayInputs(t *testing.T, c replayCase) (hints, badHints int) {
	t.Helper()
	if len(c.assignments) != 30 {
		t.Fatalf("got %d assignments, want 30", len(c.assignments))
	}
	last := make(map[string]realtime.VehicleReport)
	for i, frame := range c.frames {
		if i > 0 && frame.at.Sub(c.frames[i-1].at) != 15*time.Second {
			t.Fatalf("unexpected snapshot time %v", frame.at)
		}
		for _, r := range frame.reports {
			want, ok := c.assignments[r.ID]
			if !ok || r.Line != want.route || r.RecordedAt == nil || !r.RecordedAt.Equal(frame.at) {
				t.Fatalf("unexpected observation %+v at %v", r, frame.at)
			}
			start, middle := want.checkpoints[0], want.checkpoints[1]
			if prev, seen := last[r.ID]; seen {
				if frame.at.Sub(*prev.RecordedAt) != 15*time.Second || r.Longitude < prev.Longitude || r.Longitude-prev.Longitude > .0011 {
					t.Fatalf("%s: discontinuous trajectory at %v", r.ID, frame.at)
				}
			} else if frame.at != start || !want.inService || want.serviceDay != 20261218 || want.direction != 0 {
				t.Fatalf("%s: unexpected dispatch record %+v", r.ID, want)
			}
			last[r.ID] = r
			if k := slices.Index(want.checkpoints[:], frame.at); k >= 0 {
				if math.Abs(r.Longitude-[]float64{27.01, 27.10, 27.19}[k]) > 1e-8 {
					t.Fatalf("%s: wrong stop at %v", r.ID, frame.at)
				}
			}
			if r.TripID == "" {
				continue
			}
			hints++
			if c.name == "initialCode" && frame.at != start {
				t.Fatalf("%s: hint after first observation", r.ID)
			}
			if r.TripID != want.trip {
				badHints++
				if frame.at != middle {
					t.Fatalf("%s: incorrect hint outside middle checkpoint", r.ID)
				}
			}
		}
	}
	for id, want := range c.assignments {
		if at := last[id].RecordedAt; at == nil || *at != want.checkpoints[2] {
			t.Fatalf("%s: incomplete trajectory", id)
		}
	}
	return hints, badHints
}

// tally counts one method's answers. The evaluator knows the trip behind each of them.
type tally struct{ right, wrong, unassigned, lost int }

func (n *tally) add(m tally) {
	n.right += m.right
	n.wrong += m.wrong
	n.unassigned += m.unassigned
	n.lost += m.lost
}

func (n tally) total() int { return n.right + n.wrong + n.unassigned + n.lost }

func (n tally) String() string {
	share := func(of int) string {
		if of == 0 {
			return "insufficient evidence"
		}
		return fmt.Sprintf("%.2f%%", 100*float64(n.right)/float64(of))
	}
	return fmt.Sprintf("right=%d wrong=%d unassigned=%d lost=%d ofAll=%s ofAssigned=%s", n.right, n.wrong, n.unassigned, n.lost, share(n.total()), share(n.right+n.wrong))
}

type replayResult struct {
	tally
	samples, changes, stable      int
	uncertain, unmatched, offDuty int
	checks                        tally
}

type matching func(t *testing.T, store *realtime.Store, path schedulePath, body []byte, at time.Time, last map[string]realtime.Vehicle) []realtime.Vehicle

func original(t *testing.T, store *realtime.Store, path schedulePath, body []byte, at time.Time, _ map[string]realtime.Vehicle) []realtime.Vehicle {
	positions, _, err := vehiclepull.PrepareSnapshot(t.Context(), store, string(path), body, at)
	must(t, err)
	return positions
}

func current(t *testing.T, store *realtime.Store, path schedulePath, body []byte, at time.Time, last map[string]realtime.Vehicle) []realtime.Vehicle {
	positions, _, err := vehiclepull.PrepareFleetSnapshot(t.Context(), store, string(path), body, at, last)
	must(t, err)
	return positions
}

// The report type leaves the status to the decoder, so an agency list needs its own field.
type agencyReport struct {
	realtime.VehicleReport
	Status string `json:"serviceStatus,omitempty"`
}

func replay(t *testing.T, path schedulePath, c replayCase, match matching) (result replayResult) {
	t.Helper()
	store := realtime.NewStore(time.Now)
	last := make(map[string]realtime.Vehicle)
	trips := make(map[string]string)
	good := make(map[string]int)
	for _, frame := range c.frames {
		var list []agencyReport
		for _, r := range frame.reports {
			list = append(list, agencyReport{r, r.ServiceStatus})
		}
		body, err := json.Marshal(map[string]any{"vehicles": list})
		must(t, err)
		answers := make(map[string]realtime.Vehicle)
		for _, v := range match(t, store, path, body, frame.at.Add(5*time.Second), last) {
			answers[v.ID] = v
		}
		last = answers
		for _, r := range frame.reports {
			want := c.assignments[r.ID]
			v, ok := answers[r.ID]
			if ok && v.Timestamp != frame.at {
				t.Fatalf("wrong time at %v: %+v", frame.at, v)
			}
			var one tally
			switch {
			case !ok:
				one.lost = 1
			case v.TripID == "":
				one.unassigned = 1
				switch v.MatchStatus {
				case realtime.Uncertain:
					result.uncertain++
				case realtime.OffDuty:
					result.offDuty++
				default:
					result.unmatched++
				}
			// The original method reports no service day. A trip ID implies its direction.
			case want.inService && v.TripID == want.trip && v.RouteID == want.route && (v.MatchStatus == "" || v.ServiceDay == want.serviceDay):
				one.right = 1
			default:
				one.wrong = 1
			}
			if v.TripID != "" {
				if before := trips[r.ID]; before != "" && before != v.TripID {
					result.changes++
				}
				trips[r.ID] = v.TripID
			}
			result.samples++
			result.add(one)
			if slices.Contains(want.checkpoints[:], frame.at) {
				result.checks.add(one)
				good[r.ID] += one.right
				if good[r.ID] == len(want.checkpoints) {
					result.stable++
				}
			}
		}
	}
	return result
}

func TestPilotFleetMetrics(t *testing.T) {
	for want, n := range map[string]tally{
		"right=83 wrong=2 unassigned=3 lost=2 ofAll=92.22% ofAssigned=97.65%":                              {83, 2, 3, 2},
		"right=0 wrong=0 unassigned=90 lost=0 ofAll=0.00% ofAssigned=insufficient evidence":                {unassigned: 90},
		"right=0 wrong=0 unassigned=0 lost=0 ofAll=insufficient evidence ofAssigned=insufficient evidence": {},
	} {
		if got := n.String(); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func compare(t *testing.T, path schedulePath, c replayCase) (before, after replayResult) {
	t.Helper()
	before, after = replay(t, path, c, original), replay(t, path, c, current)
	for i, r := range []replayResult{before, after} {
		t.Logf("%s %s samples=%d %v uncertain=%d unmatched=%d offDuty=%d changes=%d checks: %v stable=%d/%d", c.name, [...]string{"old", "new"}[i],
			r.samples, r.tally, r.uncertain, r.unmatched, r.offDuty, r.changes, r.checks, r.stable, len(c.assignments))
	}
	if before.samples != after.samples || after.lost != 0 {
		t.Errorf("%s: both methods must answer every observation", c.name)
	}
	return before, after
}

func TestPilotFleetComparison(t *testing.T) {
	anchor := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	path := timetable(t, anchor)
	cases := replayCases(anchor)
	// Nobody drives these vehicles in service. The declared ones even carry a plausible trip ID.
	declared := replayCase{name: "declaredOffDuty", assignments: make(map[string]assignment)}
	undeclared := replayCase{name: "undeclaredOffDuty", assignments: make(map[string]assignment), frames: cases[0].frames}
	for _, frame := range cases[0].frames {
		reports := slices.Clone(frame.reports)
		for i, r := range reports {
			reports[i].ServiceStatus, reports[i].TripID = realtime.OutOfService, cases[0].assignments[r.ID].trip
			declared.assignments[r.ID], undeclared.assignments[r.ID] = assignment{}, assignment{}
		}
		declared.frames = append(declared.frames, replayFrame{frame.at, reports})
	}
	cases = append(cases, declared, undeclared, singleChecks(anchor, "firstLook", -30, 30, 60), singleChecks(anchor, "firstLookLate", 120, 120, 120))
	for _, c := range cases {
		before, after := compare(t, path, c)
		ok := true
		switch c.name {
		case "onTime", "firstLook":
			ok = after.wrong == 0
		case "late", "early", "firstLookLate":
			ok = after.right+after.wrong == 0 // The same input stands for two trips. Naming one would be a guess.
		case "initialCode":
			ok = after.wrong == 0 && after.changes == 0 && after.stable == len(c.assignments)
		case "wrongCode":
			ok = after.wrong <= before.wrong && after.changes <= before.changes
		case "declaredOffDuty":
			ok = after.offDuty == after.samples
		}
		if !ok {
			t.Errorf("%s does not meet its target", c.name)
		}
	}
}

// singleChecks shows each bus once, at the start, middle and end of a trip, so nothing can be remembered.
func singleChecks(anchor time.Time, name string, delays ...int) replayCase {
	c := replayCase{name: name, assignments: make(map[string]assignment)}
	snapshots := make(map[time.Time][]realtime.VehicleReport)
	for n := range 30 {
		line, slot := n/15, 1+n%15
		trip := line*20 + slot
		for k, stop := range []int{1, 10, 19} {
			at := anchor.Add(time.Duration(180*(stop-slot)+delays[k]) * time.Second)
			r := observation(1, trip, stop, at)
			r.ID = fmt.Sprintf("%d-%d", trip, k)
			c.assignments[r.ID] = assignment{route: r.Line, trip: fmt.Sprintf("T%d", trip), serviceDay: 20261218, inService: true, checkpoints: [3]time.Time{at}}
			snapshots[at] = append(snapshots[at], r)
		}
	}
	c.collect(snapshots)
	return c
}

// The first-observation rule was chosen on three-minute headways. This shows where it stops being reliable elsewhere.
func TestPilotFleetSweep(t *testing.T) {
	anchor := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for _, headway := range []int{120, 240, 420, 600} {
		path := timetableEvery(t, anchor, headway)
		for _, code := range []string{"line", "initialCode"} {
			for _, delay := range []int{-90, -45, 0, 45, 100, 150, 220, 330} {
				c := replayCase{name: fmt.Sprintf("%s/%ds/%+ds", code, headway, delay), assignments: make(map[string]assignment)}
				snapshots := make(map[time.Time][]realtime.VehicleReport)
				for slot := 3; slot <= 17; slot++ {
					start := anchor.Add(time.Duration(180-headway*slot+delay) * time.Second)
					id := fmt.Sprintf("bus-%02d", slot)
					c.assignments[id] = assignment{route: "R0", trip: fmt.Sprintf("T%d", slot), serviceDay: 20261218, inService: true,
						checkpoints: [3]time.Time{start, start.Add(27 * time.Minute), start.Add(54 * time.Minute)}}
					addTrajectory(snapshots, code, id, slot, start, false)
				}
				c.collect(snapshots)
				_, after := compare(t, path, c)
				if code == "initialCode" && (after.wrong != 0 || after.changes != 0 || after.stable != len(c.assignments)) {
					t.Errorf("%s: lost a verified start", c.name)
				}
				// Within half a headway, less a minute, the right trip is the closest one by the required two minutes.
				if 2*max(delay, -delay) <= headway-120 && after.wrong != 0 {
					t.Errorf("%s: %d wrong assignments near schedule", c.name, after.wrong)
				}
			}
		}
	}
}

// Only reports are sent to the matcher. Dispatch records stay with the evaluator.
type replayCase struct {
	name        string
	frames      []replayFrame
	assignments map[string]assignment
}

type replayFrame struct {
	at      time.Time
	reports []realtime.VehicleReport
}

type assignment struct {
	route, trip string
	serviceDay  int
	direction   int
	inService   bool
	checkpoints [3]time.Time
}

// The same bus can be two minutes late or one minute early on the next departure.
func replayCases(anchor time.Time) []replayCase {
	day := anchor.UTC().Add(-time.Hour)
	serviceDay := day.Year()*10000 + int(day.Month())*100 + day.Day()
	var cases []replayCase
	for _, name := range []string{"onTime", "late", "early", "initialCode", "growingDelay", "wrongCode"} {
		c := replayCase{name: name, assignments: make(map[string]assignment)}
		snapshots := make(map[time.Time][]realtime.VehicleReport)
		for n := range 30 {
			route, slot := n/15, 1+n%15
			var delay, extra time.Duration
			switch name {
			case "late", "initialCode":
				delay = 2 * time.Minute
			case "early":
				slot-- // Lower slot numbers depart later in timetable.
				delay = -time.Minute
			case "growingDelay":
				extra = 2 * time.Minute
			}
			// Fix the dispatch record before generating the observations or corrupting any hints.
			id := fmt.Sprintf("bus-%02d", (n*7+13)%30)
			trip := route*20 + slot
			start := anchor.Add(time.Duration(1-slot)*3*time.Minute + delay)
			c.assignments[id] = assignment{
				route: fmt.Sprintf("R%d", route), trip: fmt.Sprintf("T%d", trip),
				serviceDay: serviceDay, direction: 0, inService: true,
				checkpoints: [3]time.Time{start, start.Add(27*time.Minute + extra), start.Add(54*time.Minute + extra)},
			}
			addTrajectory(snapshots, name, id, trip, start, n%10 == 0)
		}
		c.collect(snapshots)
		cases = append(cases, c)
	}
	return cases
}

func (c *replayCase) collect(snapshots map[time.Time][]realtime.VehicleReport) {
	for at, reports := range snapshots {
		c.frames = append(c.frames, replayFrame{at, reports})
	}
	slices.SortFunc(c.frames, func(a, b replayFrame) int { return a.at.Compare(b.at) })
}

func addTrajectory(snapshots map[time.Time][]realtime.VehicleReport, name, id string, trip int, at time.Time, stress bool) {
	for stop := 1; stop <= 19; stop++ {
		// One 15-second dwell per stop. Eight slower legs add two minutes by stop 9.
		ticks := 12
		if name == "growingDelay" && stop <= 8 {
			ticks++
		}
		if stop == 19 {
			ticks = 1 // Finish on arrival.
		}
		for tick := range ticks {
			r := observation(1, trip, stop, at)
			r.ID = id
			if tick > 0 {
				r.Longitude += .01 * float64(tick-1) / float64(ticks-1)
			}
			switch {
			case name == "wrongCode" && stress && stop == 10 && tick == 0:
				r.TripID = fmt.Sprintf("T%d", trip-1)
			case name == "wrongCode", name == "initialCode" && stop == 1 && tick == 0:
				r.TripID = fmt.Sprintf("T%d", trip)
			}
			snapshots[at] = append(snapshots[at], r)
			at = at.Add(15 * time.Second)
		}
	}
}

// Push each report through the public GPS store. PrepareSnapshot is the legacy
// comparison baseline and does not exercise the publication policy.
func TestPilotGPSBridge(t *testing.T) {
	anchor := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	path := string(timetable(t, anchor))
	for _, c := range replayCases(anchor) {
		t.Run(c.name, func(t *testing.T) {
			var now time.Time
			store := realtime.NewStore(func() time.Time { return now })
			var result tally
			for _, frame := range c.frames {
				now = frame.at.Add(5 * time.Second)
				// The dispatch time is independent of the deliberately corrupted ID.
				for i := range frame.reports {
					r := &frame.reports[i]
					if r.TripID == "" {
						continue
					}
					dispatch := c.assignments[r.ID].checkpoints[0].Add(-3 * time.Minute)
					if c.name == "initialCode" {
						dispatch = dispatch.Add(-2 * time.Minute)
					}
					r.StartDate, r.StartTime = dispatch.Format("20060102"), dispatch.Format("15:04:05")
				}
				accepted, matched := store.Upsert("bus", path, frame.reports)
				if accepted != len(frame.reports) {
					t.Fatalf("accepted %d/%d", accepted, len(frame.reports))
				}
				before := result.right + result.wrong
				for _, v := range store.ForSchedule("bus", path) {
					if !v.Timestamp.Equal(frame.at) {
						continue
					}
					want := c.assignments[v.ID]
					switch {
					case v.TripID == "":
						result.unassigned++
						if v.DelaySeconds != nil || len(v.StopUpdates) != 0 || v.CurrentStopID != "" || v.CurrentStopSequence != 0 {
							t.Fatalf("orphaned trip data: %+v", v)
						}
					case v.TripID == want.trip && v.RouteID == want.route:
						result.right++
					default:
						result.wrong++
					}
				}
				if matched != result.right+result.wrong-before {
					t.Fatalf("matchedTrips=%d disagrees with published positions", matched)
				}
			}
			t.Logf("positions=%d correct=%d wrong=%d position-only=%d", result.total(), result.right, result.wrong, result.unassigned)
			wantMatched := 0
			switch c.name {
			case "initialCode":
				wantMatched = 30
			case "wrongCode":
				wantMatched = 6507
			}
			wantPositions := 6510
			if c.name == "growingDelay" {
				wantPositions = 6750
			}
			if result.total() != wantPositions || result.wrong != 0 || result.right != wantMatched {
				t.Errorf("want %d positions with %d correct assignments and zero wrong", wantPositions, wantMatched)
			}
		})
	}
}
