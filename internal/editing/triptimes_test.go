package editing

import (
	"slices"
	"testing"
)

func TestParseAndFormatTripTime(t *testing.T) {
	if got := ParseTripTime("08:30:15"); got != 30615 {
		t.Errorf("ParseTripTime = %d, want 30615", got)
	}
	if got := ParseTripTime("8:30:15"); got != 30615 {
		t.Errorf("single-digit hour = %d, want 30615", got)
	}
	if got := ParseTripTime(""); got != TripTimeEmpty {
		t.Errorf("empty = %d, want TripTimeEmpty", got)
	}
	if got := ParseTripTime("08:60:00"); got != TripTimeInvalid {
		t.Errorf("minutes 60 = %d, want TripTimeInvalid", got)
	}
	if got := FormatTripTime(30615); got != "08:30:15" {
		t.Errorf("FormatTripTime = %q", got)
	}
	if got := FormatTripTime(TripTimeEmpty); got != "" {
		t.Errorf("FormatTripTime(empty) = %q, want empty", got)
	}
}

func TestRepairTripTimes(t *testing.T) {
	rows := []TimePair{
		{Arrival: 36000, Departure: 36000},
		{Arrival: 35000, Departure: TripTimeEmpty},
		{Arrival: TripTimeEmpty, Departure: 37000},
	}
	if got := TripTimeProblems(rows); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("problems = %v, want [1 2]", got)
	}
	want := []TimePair{{36000, 36000}, {36000, 36000}, {37000, 37000}}
	if got := RepairTripTimes(rows); !slices.Equal(got, want) {
		t.Errorf("repaired = %v, want %v", got, want)
	}
}
