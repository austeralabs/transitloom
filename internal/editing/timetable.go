package editing

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// TimetableRun is a stretch of departures: from one to another, every EveryMinutes minutes. EveryMinutes is nil
// for a single departure.
type TimetableRun struct {
	From         int
	To           int
	EveryMinutes *int
	Count        int
}

// TimetableBand is a band the panel asks for, from one clock time to another, every Every minutes. A nil Every
// is a single departure at From.
type TimetableBand struct {
	From  string
	To    string
	Every *int
}

const (
	// A lap longer than this at its end, with a rider's wait, counts as a new service for the vehicle.
	maxLayoverSeconds = 30 * 60
	// Hand-made timetables alternate gaps such as 7 and 8 minutes, which riders see as one frequency.
	gapToleranceSeconds = 60
	minTripsInRun       = 3
)

// SummarizeDepartures turns departures into runs of even gaps, and leftover single departures.
func SummarizeDepartures(departures []int) []TimetableRun {
	sorted := slices.Sorted(maps.Keys(setOf(departures)))
	var runs []TimetableRun
	for i := 0; i < len(sorted); {
		last := i
		if i+1 < len(sorted) {
			gap := sorted[i+1] - sorted[i]
			for last+1 < len(sorted) && abs(sorted[last+1]-sorted[last]-gap) <= gapToleranceSeconds {
				last++
			}
		}

		count := last - i + 1
		if count >= minTripsInRun {
			average := float64(sorted[last]-sorted[i]) / float64(count-1) / 60
			every := max(1, int(math.RoundToEven(average)))
			runs = append(runs, TimetableRun{From: sorted[i], To: sorted[last], EveryMinutes: &every, Count: count})
			i = last + 1
		} else {
			runs = append(runs, TimetableRun{From: sorted[i], To: sorted[i], Count: 1})
			i++
		}
	}
	return runs
}

func setOf(values []int) map[int]bool {
	set := make(map[int]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// ApplyBands returns the departures the bands ask for. A band the panel left as summarized keeps the exact
// departures behind it, as the summary rounds them. ok is false when a band cannot be read.
func ApplyBands(current []int, bands []TimetableBand) (departures []int, ok bool) {
	runs := SummarizeDepartures(current)
	result := map[int]bool{}
	for _, band := range bands {
		start, okStart := ParseClock(band.From)
		end, okEnd := ParseClock(band.To)
		if !okStart || !okEnd {
			return nil, false
		}

		if same := sameRun(runs, band); same != nil {
			for _, departure := range current {
				if departure >= same.From && departure <= same.To {
					result[departure] = true
				}
			}
			continue
		}

		if band.Every == nil {
			if start != end {
				return nil, false
			}
			result[start] = true
			continue
		}
		if *band.Every < 1 || *band.Every > 720 {
			return nil, false
		}

		// A band ending earlier than it starts runs past midnight, like 23:00 to 01:00.
		last := end
		if end < start {
			last = end + 86_400
		}
		for departure := start; departure <= last; departure += *band.Every * 60 {
			result[departure] = true
		}
	}
	return slices.Sorted(maps.Keys(result)), true
}

// sameRun finds the summarized run a band repeats exactly, or nil.
func sameRun(runs []TimetableRun, band TimetableBand) *TimetableRun {
	for i := range runs {
		run := &runs[i]
		if FormatClock(run.From) == band.From && FormatClock(run.To) == band.To && equalEvery(run.EveryMinutes, band.Every) {
			return run
		}
	}
	return nil
}

func equalEvery(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// VehiclesForLaps says which vehicle runs each departure of a ring line, so that a rider can stay on past the end
// of a lap. Each lap goes to the vehicle that has waited longest, or to a new one. The departures must be sorted.
func VehiclesForLaps(departures []int, lapSeconds int) []int {
	type waiting struct{ freeAt, vehicle int }
	var queue []waiting
	vehicles := make([]int, 0, len(departures))
	next := 0
	for _, departure := range departures {
		// Vehicles finish in the order they left, as every lap takes the same time.
		for len(queue) > 0 && departure-queue[0].freeAt > maxLayoverSeconds {
			queue = queue[1:]
		}
		var vehicle int
		if len(queue) > 0 && queue[0].freeAt <= departure {
			vehicle = queue[0].vehicle
			queue = queue[1:]
		} else {
			vehicle = next
			next++
		}
		vehicles = append(vehicles, vehicle)
		queue = append(queue, waiting{freeAt: departure + lapSeconds, vehicle: vehicle})
	}
	return vehicles
}

// FormatClock writes seconds as "HH:MM"; hours may pass 24.
func FormatClock(seconds int) string {
	return fmt.Sprintf("%02d:%02d", seconds/3600, seconds/60%60)
}

// ParseClock reads "HH:MM" and returns seconds; hours may pass 24 for trips after midnight, up to 47.
func ParseClock(text string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(text), ":")
	if len(parts) != 2 || len(parts[1]) != 2 {
		return 0, false
	}
	hours, okHours := parseDigits(parts[0])
	minutes, okMinutes := parseDigits(parts[1])
	if !okHours || !okMinutes || hours >= 48 || minutes >= 60 {
		return 0, false
	}
	return hours*3600 + minutes*60, true
}

// StopOffsets says how long after the first stop each stop is reached, in whole minutes, as seconds. The duration
// is shared by distance, since nobody knows every stop's time when planning a line.
func StopOffsets(stops []LatLon, totalSeconds int) []int {
	if len(stops) == 0 {
		return nil
	}
	distances := make([]float64, len(stops))
	for i := 1; i < len(stops); i++ {
		distances[i] = distances[i-1] + distance(stops[i-1], stops[i])
	}

	total := distances[len(distances)-1]
	offsets := make([]int, len(stops))
	for i := range stops {
		var share float64
		switch {
		case total > 0:
			share = distances[i] / total
		case len(stops) > 1:
			share = float64(i) / float64(len(stops)-1)
		}
		offsets[i] = int(math.RoundToEven(share*float64(totalSeconds)/60)) * 60
	}
	offsets[len(offsets)-1] = totalSeconds
	return offsets
}

func distance(a, b LatLon) float64 {
	// Close enough for sharing time between stops of one city.
	x := (b.Longitude - a.Longitude) * math.Cos((a.Latitude+b.Latitude)/2*math.Pi/180)
	y := b.Latitude - a.Latitude
	return math.Sqrt(x*x + y*y)
}
