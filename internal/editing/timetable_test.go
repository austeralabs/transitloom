package editing

import (
	"slices"
	"testing"
)

func TestSummarizeDepartures(t *testing.T) {
	runs := SummarizeDepartures([]int{32400, 33000, 33600, 34200, 40000})
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want 2", runs)
	}
	if runs[0].From != 32400 || runs[0].To != 34200 || runs[0].Count != 4 || runs[0].EveryMinutes == nil || *runs[0].EveryMinutes != 10 {
		t.Errorf("first run = %+v, want 09:00 to 09:30 every 10 with 4 trips", runs[0])
	}
	if runs[1].From != 40000 || runs[1].EveryMinutes != nil || runs[1].Count != 1 {
		t.Errorf("second run = %+v, want a single departure at 40000", runs[1])
	}
}

func TestApplyBandsKeepsSummarizedRuns(t *testing.T) {
	current := []int{32400, 33000, 33600, 34200}
	every := 10
	got, ok := ApplyBands(current, []TimetableBand{{From: "09:00", To: "09:30", Every: &every}})
	if !ok || !slices.Equal(got, current) {
		t.Fatalf("ApplyBands = %v, %v; want the exact departures %v", got, ok, current)
	}
}

func TestApplyBandsAcrossMidnight(t *testing.T) {
	every := 30
	got, ok := ApplyBands(nil, []TimetableBand{{From: "23:00", To: "01:00", Every: &every}})
	want := []int{82800, 84600, 86400, 88200, 90000}
	if !ok || !slices.Equal(got, want) {
		t.Fatalf("ApplyBands = %v, %v; want %v", got, ok, want)
	}
}

func TestApplyBandsRejectsBadInput(t *testing.T) {
	zero := 0
	if _, ok := ApplyBands(nil, []TimetableBand{{From: "25:xx", To: "09:00"}}); ok {
		t.Error("unreadable clock was accepted")
	}
	if _, ok := ApplyBands(nil, []TimetableBand{{From: "09:00", To: "10:00", Every: &zero}}); ok {
		t.Error("zero minutes between trips was accepted")
	}
}

func TestVehiclesForLaps(t *testing.T) {
	if got := VehiclesForLaps([]int{0, 300, 600}, 1200); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("three overlapping laps = %v, want [0 1 2]", got)
	}
	if got := VehiclesForLaps([]int{0, 1300}, 1200); !slices.Equal(got, []int{0, 0}) {
		t.Errorf("a lap after the first ends = %v, want the same vehicle [0 0]", got)
	}
}

func TestStopOffsets(t *testing.T) {
	stops := []LatLon{{Latitude: 0, Longitude: 0}, {Latitude: 0, Longitude: 0.01}, {Latitude: 0, Longitude: 0.02}}
	if got := StopOffsets(stops, 600); !slices.Equal(got, []int{0, 300, 600}) {
		t.Errorf("offsets = %v, want [0 300 600]", got)
	}
	if got := StopOffsets(nil, 600); got != nil {
		t.Errorf("offsets for no stops = %v, want nil", got)
	}
}

func TestClockRoundTrip(t *testing.T) {
	if got, ok := ParseClock("09:30"); !ok || got != 34200 {
		t.Errorf("ParseClock(09:30) = %d, %v", got, ok)
	}
	if got, ok := ParseClock("25:00"); !ok || got != 90000 || FormatClock(got) != "25:00" {
		t.Errorf("ParseClock(25:00) = %d, %v", got, ok)
	}
	for _, bad := range []string{"48:00", "09:60", "09:3", "x"} {
		if _, ok := ParseClock(bad); ok {
			t.Errorf("ParseClock(%q) accepted", bad)
		}
	}
}
