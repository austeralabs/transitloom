package cities

import "strings"

// Mode is a transit mode a city serves. The names are the ones the API and panel use.
type Mode string

const (
	Bus        Mode = "Bus"
	Subway     Mode = "Subway"
	Tram       Mode = "Tram"
	Rail       Mode = "Rail"
	Ferry      Mode = "Ferry"
	Funicular  Mode = "Funicular"
	AerialLift Mode = "AerialLift"
	Other      Mode = "Other"
)

// AllModes in the order they are listed.
var AllModes = []Mode{Bus, Subway, Tram, Rail, Ferry, Funicular, AerialLift, Other}

// Lower is the form JSON answers use ("aeriallift").
func (m Mode) Lower() string { return strings.ToLower(string(m)) }

// ParseMode accepts a mode name in any case; numbers are not names.
func ParseMode(s string) (Mode, bool) {
	for _, m := range AllModes {
		if strings.EqualFold(string(m), strings.TrimSpace(s)) {
			return m, true
		}
	}
	return "", false
}

// ParseModes reads a comma-separated list, dropping repeats. It fails on an unknown or empty list.
func ParseModes(list string) ([]Mode, bool) {
	var out []Mode
	for _, part := range strings.Split(list, ",") {
		m, ok := ParseMode(part)
		if !ok {
			return nil, false
		}
		if !containsMode(out, m) {
			out = append(out, m)
		}
	}
	return out, len(out) > 0
}

// ModeNames is "Bus, Subway, ..." for error messages.
func ModeNames() string {
	names := make([]string, len(AllModes))
	for i, m := range AllModes {
		names[i] = string(m)
	}
	return strings.Join(names, ", ")
}

// FromMOTIS recognizes public transport legs. Only MOTIS's explicit OTHER
// class is transit. Walking, private vehicles and unknown values are not.
func FromMOTIS(mode string) (Mode, bool) {
	switch mode {
	case "BUS", "COACH":
		return Bus, true
	case "SUBWAY", "METRO":
		return Subway, true
	case "TRAM":
		return Tram, true
	case "FERRY":
		return Ferry, true
	case "RAIL", "HIGHSPEED_RAIL", "LONG_DISTANCE", "NIGHT_RAIL", "REGIONAL_RAIL", "REGIONAL_FAST_RAIL", "SUBURBAN":
		return Rail, true
	case "FUNICULAR", "CABLE_CAR":
		return Funicular, true
	case "AERIAL_LIFT", "AREAL_LIFT":
		return AerialLift, true
	case "OTHER":
		return Other, true
	}
	return "", false
}

// FromRouteType is the mode a GTFS route type ends up in, matching how MOTIS 2.11 classes it (measured with a
// trial feed of each type: a monorail is "other", a cable tram a funicular). ok is false for types no mode
// covers, such as air and demand-responsive services.
func FromRouteType(t int) (Mode, bool) {
	switch {
	case t == 0 || (t >= 900 && t < 1000):
		return Tram, true
	case t == 1 || (t >= 400 && t < 405):
		return Subway, true
	case t == 2 || (t >= 100 && t < 200):
		return Rail, true
	case t == 3 || t == 11 || (t >= 200 && t < 300) || (t >= 700 && t < 715) || (t >= 716 && t < 900):
		return Bus, true
	case t == 4 || t == 1000 || t == 1200:
		return Ferry, true
	case t == 5 || t == 7 || (t >= 1400 && t < 1500):
		return Funicular, true
	case t == 6 || (t >= 1300 && t < 1400):
		return AerialLift, true
	case t == 12 || t == 405:
		return Other, true
	}
	return "", false
}

func containsMode(list []Mode, m Mode) bool {
	for _, x := range list {
		if x == m {
			return true
		}
	}
	return false
}
