package publishing

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestSampleCorridorsTakesEachTripsFirstAndLastOtherStop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feed.zip")
	writeZipFiles(t, path, map[string]string{
		"stops.txt": "stop_id,stop_lat,stop_lon\ns1,38.4,27.1\ns2,38.41,27.11\ns3,38.42,27.12\nbad,x,y\n",
		"stop_times.txt": "trip_id,stop_id,stop_sequence\n" +
			// First and last other stop, in file order.
			"t1,s1,1\nt1,s2,2\nt1,s3,3\n" +
			// Only one stop, and a loop that returns to its first stop: no corridor.
			"t2,s1,1\n" +
			"t3,s1,1\nt3,s1,2\n" +
			// A stop without coordinates: no corridor.
			"t4,s1,1\nt4,bad,2\n",
	})

	got, err := sampleCorridors(path, 5)
	if err != nil {
		t.Fatal(err)
	}

	want := []corridor{{from: "38.4,27.1", to: "38.42,27.12"}}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("corridors %v, want %v", got, want)
	}
}

func TestPlanTimeIsTheDayAfterTodayAtFiveUTC(t *testing.T) {
	if got := planTime(today); got != "2026-11-03T05:00:00Z" {
		t.Fatalf("plan time %s", got)
	}
}

func TestFeedTransitEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, legs string
		want       bool
	}{
		{"walk to transfer", `{"mode":"WALK"},{"mode":"BUS","routeId":"feed0_a"},{"mode":"SUBWAY","routeId":"feed1_b"}`, true},
		{"MOTIS dated trip", `{"mode":"SUBWAY","tripId":"20270101_14:02_feed1_121369H0"}`, true},
		{"walking only", `{"mode":"WALK","to":{"stopId":"feed1_a"}}`, false},
		{"car plus transit", `{"mode":"CAR"},{"mode":"BUS","routeId":"feed1_b"}`, false},
		{"cancelled transfer", `{"mode":"BUS","routeId":"feed1_a"},{"mode":"TRAM","routeId":"feed0_b","cancelled":true}`, false},
		{"wrong feed", `{"mode":"RAIL","routeId":"feed10_m1"}`, false},
		{"conflicting trip", `{"mode":"BUS","routeId":"feed1_r","tripId":"20270101_14:02_feed0_t"}`, false},
		{"conflicting stops", `{"mode":"TRAM","from":{"stopId":"feed1_a"},"to":{"stopId":"feed0_b"}}`, false},
		{"no feed", `{"mode":"BUS"}`, false},
		{"no legs", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var it planItinerary
			if err := json.Unmarshal([]byte(`{"duration":900,"legs":[`+tc.legs+`]}`), &it); err != nil {
				t.Fatal(err)
			}
			if got := validTransitItinerary(it, "feed1_"); got != tc.want {
				t.Fatalf("got %t, want %t", got, tc.want)
			}
		})
	}
}

func TestCompareImpactIgnoresShorterWalksAndInvalidPlans(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bus.zip")
	writeZip(t, path, "")
	const walk = `{"duration":300,"legs":[{"mode":"WALK"}]}`
	before, after := newFakeEngine(t), newFakeEngine(t)
	compare := func() (*RoutingImpact, error) {
		return compareImpact(t.Context(), before.srv.Client(), before.srv.URL, after.srv.URL, []string{path}, today)
	}
	answer := func(e *fakeEngine, body string) {
		e.set(func(e *fakeEngine) { e.planFn = func(url.Values) (int, string) { return 200, body } })
	}
	answer(before, `{"itineraries":[`+walk+","+transitItineraryJSON(1200, "BUS", "feed0_")+`]}`)
	answer(after, `{"itineraries":[`+walk+","+transitItineraryJSON(2100, "TRAM", "feed1_")+`]}`)
	want := RoutingImpact{SampledCorridors: 1, SlowerCorridors: 1, MaxAddedMinutes: 15}
	if impact, err := compare(); err != nil || impact == nil || *impact != want {
		t.Fatalf("slowdown: %+v %v", impact, err)
	}
	for _, body := range []string{walkOnlyPlanJSON(100), transitPlanJSON(0, "BUS", "feed0_"), `{"direct":[` + walk + `],"itineraries":[]}`} {
		answer(after, body)
		if impact, err := compare(); err != nil || impact == nil || impact.LostCorridors != 1 {
			t.Fatalf("lost connection: %+v %v", impact, err)
		}
	}
	answer(after, transitPlanJSON(1200, "BUS", "feed0_"))
	answer(before, walkOnlyPlanJSON(100))
	if impact, err := compare(); err != nil || impact != nil {
		t.Fatalf("previous walk counted as transit: %+v %v", impact, err)
	}
	for _, engine := range []*fakeEngine{before, after} {
		for _, body := range []string{"null", "{}", "{bad", `{"itineraries":[]}{}`} {
			answer(engine, body)
			if _, err := compare(); err == nil {
				t.Fatalf("accepted broken plan %q", body)
			}
		}
		answer(engine, transitPlanJSON(1200, "BUS", "feed0_"))
	}
}

// Concentrating all samples on the first agency hides the loss of a smaller agency.
func TestCompareImpactRepresentsEveryPreviousAgency(t *testing.T) {
	for _, n := range []int{2, maxImpactCorridors + 2} {
		dir := t.TempDir()
		var paths []string
		for i := range n {
			path := filepath.Join(dir, fmt.Sprintf("%d.zip", i))
			paths = append(paths, path)
			var stops, times strings.Builder
			stops.WriteString("stop_id,stop_lat,stop_lon\nend,37,27\n")
			times.WriteString("trip_id,stop_id,stop_sequence\n")
			for j := range maxImpactCorridors {
				fmt.Fprintf(&stops, "s%d,%d,%d\n", j, 38+i, 27+j)
				fmt.Fprintf(&times, "t%d,s%d,1\nt%d,end,2\n", j, j, j)
			}
			writeZipFiles(t, path, map[string]string{"stops.txt": stops.String(), "stop_times.txt": times.String()})
		}
		before, after := newFakeEngine(t), newFakeEngine(t)
		after.set(func(e *fakeEngine) {
			e.planFn = func(q url.Values) (int, string) {
				if q.Get("fromPlace") == fmt.Sprintf("%d,27", 38+n-1) {
					return 200, walkOnlyPlanJSON(900)
				}
				return 200, transitPlanJSON(600, "BUS", "feed0_")
			}
		})
		impact, err := compareImpact(t.Context(), before.srv.Client(), before.srv.URL, after.srv.URL, paths, today)
		if err != nil || impact == nil || impact.SampledCorridors != max(n, maxImpactCorridors) || impact.LostCorridors != 1 {
			t.Fatalf("%d agencies: %+v %v", n, impact, err)
		}
	}
}
