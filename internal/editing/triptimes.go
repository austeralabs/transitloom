package editing

import (
	"fmt"
	"slices"
)

// Times of a trip's stops in GTFS format, which goes past 24:00:00 for trips after midnight, as seconds since the
// start of the service day. TripTimeEmpty and TripTimeInvalid are the two values that are not times.
const (
	TripTimeEmpty   = -1
	TripTimeInvalid = -2
)

// TimePair is the arrival and departure of one stop, in seconds.
type TimePair struct {
	Arrival   int
	Departure int
}

// SequencedTime is a stop's times as GTFS text, with its stop_sequence.
type SequencedTime struct {
	Sequence  string
	Arrival   string
	Departure string
}

// ParseTripTime reads "HH:MM:SS" (hours may pass 23). It returns TripTimeEmpty for an empty text and
// TripTimeInvalid for anything else that is not a time.
func ParseTripTime(text string) int {
	if text == "" {
		return TripTimeEmpty
	}
	first := -1
	for i := 0; i < len(text); i++ {
		if text[i] == ':' {
			first = i
			break
		}
	}
	if first <= 0 || len(text) != first+6 || text[first+3] != ':' {
		return TripTimeInvalid
	}
	hours, okHours := parseDigits(text[:first])
	minutes, okMinutes := parseDigits(text[first+1 : first+3])
	seconds, okSeconds := parseDigits(text[first+4 : first+6])
	if !okHours || !okMinutes || !okSeconds || hours > 999 || minutes > 59 || seconds > 59 {
		return TripTimeInvalid
	}
	return hours*3600 + minutes*60 + seconds
}

// parseDigits reads a run of ASCII digits; a sign, a space or an empty text is not a number here.
func parseDigits(s string) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// FormatTripTime writes a time as "HH:MM:SS", or "" for TripTimeEmpty and any other negative value.
func FormatTripTime(seconds int) string {
	if seconds < 0 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

// TripTimeProblems returns the positions of rows with a problem, given rows in stop order: a bad time, only one
// of the two times, leaving before arriving, or arriving before the previous stop's departure.
func TripTimeProblems(rows []TimePair) []int {
	var problems []int
	previous := TripTimeEmpty
	for i, row := range rows {
		arrival, departure := row.Arrival, row.Departure
		if arrival == TripTimeInvalid || departure == TripTimeInvalid || (arrival == TripTimeEmpty) != (departure == TripTimeEmpty) {
			problems = append(problems, i)
			continue
		}
		if arrival == TripTimeEmpty {
			// Allowed: GTFS lets stops between timed ones leave their times out.
			continue
		}
		if departure < arrival || (previous != TripTimeEmpty && arrival < previous) {
			problems = append(problems, i)
		}
		previous = departure
	}
	return problems
}

// RepairTripTimes repairs a trip's stop times given in stop order: fills a missing arrival or departure from the
// other, and moves backward times forward so times never decrease. Unparseable or untimed stops stay as they are.
func RepairTripTimes(rows []TimePair) []TimePair {
	repaired := make([]TimePair, 0, len(rows))
	previous := TripTimeEmpty
	for _, row := range rows {
		arrival, departure := row.Arrival, row.Departure
		if arrival == TripTimeInvalid || departure == TripTimeInvalid || (arrival == TripTimeEmpty && departure == TripTimeEmpty) {
			repaired = append(repaired, row)
			continue
		}
		nextArrival := arrival
		if arrival == TripTimeEmpty {
			nextArrival = departure
		}
		nextDeparture := departure
		if departure == TripTimeEmpty {
			nextDeparture = nextArrival
		}
		if previous != TripTimeEmpty && nextArrival < previous {
			nextArrival = previous
		}
		if nextDeparture < nextArrival {
			nextDeparture = nextArrival
		}
		repaired = append(repaired, TimePair{Arrival: nextArrival, Departure: nextDeparture})
		previous = nextDeparture
	}
	return repaired
}

// RepairTripTimeOrder repairs stop times given in any order and returns the changed ones keyed by stop_sequence.
func RepairTripTimeOrder(stopTimes []SequencedTime) map[string]RepairedTime {
	ordered := slices.Clone(stopTimes)
	slices.SortStableFunc(ordered, func(a, b SequencedTime) int { return atoiOr0(a.Sequence) - atoiOr0(b.Sequence) })
	parsed := make([]TimePair, len(ordered))
	for i, t := range ordered {
		parsed[i] = TimePair{Arrival: ParseTripTime(t.Arrival), Departure: ParseTripTime(t.Departure)}
	}
	fixed := RepairTripTimes(parsed)
	changes := map[string]RepairedTime{}
	for i := range ordered {
		if fixed[i] != parsed[i] {
			changes[ordered[i].Sequence] = RepairedTime{Arrival: FormatTripTime(fixed[i].Arrival), Departure: FormatTripTime(fixed[i].Departure)}
		}
	}
	return changes
}

// RepairedTime is a repaired stop's times as GTFS text.
type RepairedTime struct {
	Arrival   string
	Departure string
}
