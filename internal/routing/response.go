package routing

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
)

// Our own response format. Customers build on it, so it exposes none of the engine's identifiers.

type infoResponse struct {
	Name              string   `json:"name"`
	Modes             []string `json:"modes"`
	AvailableModes    []string `json:"availableModes"`
	RequestsPerMinute int      `json:"requestsPerMinute"`
	Map               infoMap  `json:"map"`
}

type infoMap struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Zoom      float64 `json:"zoom"`
}

type placesResponse struct {
	Places []placeMatch `json:"places"`
}

type placeMatch struct {
	Type      string   `json:"type"`
	Name      string   `json:"name"`
	Area      *string  `json:"area"`
	Modes     []string `json:"modes"`
	Latitude  float64  `json:"latitude"`
	Longitude float64  `json:"longitude"`
	Code      string   `json:"code,omitempty"`
	Sign      string   `json:"sign,omitempty"`
}

type planResponse struct {
	Itineraries []planItinerary `json:"itineraries"`
	Direct      []planItinerary `json:"direct"`
}

type planItinerary struct {
	Departure       time.Time `json:"departure"`
	Arrival         time.Time `json:"arrival"`
	DurationSeconds int       `json:"durationSeconds"`
	Transfers       int       `json:"transfers"`
	Legs            []planLeg `json:"legs"`
}

type planLeg struct {
	Mode               string       `json:"mode"`
	Departure          time.Time    `json:"departure"`
	Arrival            time.Time    `json:"arrival"`
	DurationSeconds    int          `json:"durationSeconds"`
	DistanceMeters     *int         `json:"distanceMeters"`
	From               planPlace    `json:"from"`
	To                 planPlace    `json:"to"`
	Line               *planLine    `json:"line"`
	IntermediateStops  []planStop   `json:"intermediateStops"`
	Geometry           planGeometry `json:"geometry"`
	Realtime           bool         `json:"realtime"`
	ScheduledDeparture time.Time    `json:"scheduledDeparture"`
	ScheduledArrival   time.Time    `json:"scheduledArrival"`
	Cancelled          bool         `json:"cancelled"`
	Alerts             []planAlert  `json:"alerts"`
}

type planPlace struct {
	Name      *string `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type planStop struct {
	Name      string     `json:"name"`
	Latitude  float64    `json:"latitude"`
	Longitude float64    `json:"longitude"`
	Arrival   *time.Time `json:"arrival"`
	Departure *time.Time `json:"departure"`
}

type planLine struct {
	Name        *string `json:"name"`
	LongName    *string `json:"longName"`
	Headsign    *string `json:"headsign"`
	Agency      *string `json:"agency"`
	CarriesCars bool    `json:"carriesCars"`
	Approximate bool    `json:"approximate"`
}

type planGeometry struct {
	Polyline  string `json:"polyline"`
	Precision int    `json:"precision"`
}

type planAlert struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
}

func placeType(engineType string) string {
	switch engineType {
	case "STOP":
		return "stop"
	case "ADDRESS":
		return "address"
	}
	return "place"
}

// publicMode turns an engine mode into the name the API uses; anything unknown is "other".
func publicMode(mode string) string {
	switch mode {
	case "WALK":
		return "walk"
	case "BUS", "COACH":
		return "bus"
	case "SUBWAY", "METRO":
		return "subway"
	case "TRAM":
		return "tram"
	case "FERRY":
		return "ferry"
	case "RAIL", "HIGHSPEED_RAIL", "LONG_DISTANCE", "NIGHT_RAIL", "REGIONAL_RAIL", "REGIONAL_FAST_RAIL", "SUBURBAN":
		return "rail"
	case "FUNICULAR", "CABLE_CAR":
		return "funicular"
	case "AERIAL_LIFT", "AREAL_LIFT":
		return "aeriallift"
	}
	return "other"
}

// round6 keeps six decimals (about 10 cm); the engine's values carry floating point noise beyond that.
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// text is nil for empty or blank text, which clients should not have to tell apart from missing.
func text(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func equalText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func sameAlert(a, b planAlert) bool {
	return equalText(a.Title, b.Title) && equalText(a.Description, b.Description)
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func orTime(t *time.Time, fallback time.Time) time.Time {
	if t == nil {
		return fallback
	}
	return *t
}

// placeFrom is the public form of a geocoder match; its modes are not yet limited to the package.
func placeFrom(m motisMatch) placeMatch {
	name := m.Name
	if strings.TrimSpace(m.HouseNumber) != "" {
		name += " " + m.HouseNumber
	}
	var area *string
	for _, a := range m.Areas {
		if a.Default {
			n := a.Name
			area = &n
			break
		}
	}
	modes := []string{}
	for _, mode := range m.Modes {
		if pm := publicMode(mode); !slices.Contains(modes, pm) {
			modes = append(modes, pm)
		}
	}
	return placeMatch{Type: placeType(m.Type), Name: name, Area: area, Modes: modes, Latitude: round6(m.Lat), Longitude: round6(m.Lon)}
}

// filterPlaces keeps what the city's package may show: a stop only when one of its modes is in the package,
// those modes only, no repeats of a name in one area, and at most maxPlaces.
func filterPlaces(c *cities.City, places []placeMatch) []placeMatch {
	type key struct {
		name, area string
		hasArea    bool
		kind       string
	}
	allowed := map[string]bool{}
	for _, mode := range c.AllowedModes {
		allowed[mode.Lower()] = true
	}
	seen := map[key]bool{}
	out := []placeMatch{}
	for _, p := range places {
		modes := []string{}
		for _, mode := range p.Modes {
			if allowed[mode] {
				modes = append(modes, mode)
			}
		}
		if p.Type == "stop" && len(modes) == 0 {
			continue
		}
		p.Modes = modes
		k := key{name: p.Name, hasArea: p.Area != nil, kind: p.Type}
		if p.Area != nil {
			k.area = *p.Area
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
		if len(out) == maxPlaces {
			break
		}
	}
	return out
}

func planFrom(p motisPlan, c *cities.City, alerts []EngineBoundAlert) planResponse {
	return planResponse{Itineraries: itinerariesFrom(p.Itineraries, c, alerts), Direct: itinerariesFrom(p.Direct, c, alerts)}
}

func itinerariesFrom(list []motisItinerary, c *cities.City, alerts []EngineBoundAlert) []planItinerary {
	out := []planItinerary{}
	for _, it := range list {
		legs := []planLeg{}
		for _, leg := range it.Legs {
			legs = append(legs, legFrom(leg, c, alerts))
		}
		out = append(out, planItinerary{
			Departure:       it.StartTime.UTC(),
			Arrival:         it.EndTime.UTC(),
			DurationSeconds: it.Duration,
			Transfers:       it.Transfers,
			Legs:            legs,
		})
	}
	return out
}

func legFrom(l motisLeg, c *cities.City, alerts []EngineBoundAlert) planLeg {
	mode := publicMode(l.Mode)
	list := []planAlert{}
	for _, a := range l.Alerts {
		list = append(list, planAlert{Title: text(a.HeaderText), Description: text(a.DescriptionText)})
	}
	if mode != "walk" {
		for _, item := range alerts {
			if !matchesLeg(l, item) {
				continue
			}
			local := planAlert{Title: text(item.Title), Description: text(item.Description)}
			if !slices.ContainsFunc(list, func(x planAlert) bool { return sameAlert(x, local) }) {
				list = append(list, local)
			}
		}
	}

	var distance *int
	if l.Distance != nil {
		d := int(math.RoundToEven(*l.Distance))
		distance = &d
	}
	var line *planLine
	if mode != "walk" {
		line = &planLine{
			Name:        text(l.RouteShortName),
			LongName:    text(l.RouteLongName),
			Headsign:    text(l.Headsign),
			Agency:      text(l.AgencyName),
			CarriesCars: slices.Contains(c.CarRoutes, l.RouteID),
			Approximate: slices.Contains(c.ApproximateRoutes, l.RouteID),
		}
	}
	stops := []planStop{}
	for _, s := range l.IntermediateStops {
		stops = append(stops, planStop{Name: s.Name, Latitude: round6(s.Lat), Longitude: round6(s.Lon), Arrival: utcPtr(s.Arrival), Departure: utcPtr(s.Departure)})
	}
	return planLeg{
		Mode:               mode,
		Departure:          l.StartTime.UTC(),
		Arrival:            l.EndTime.UTC(),
		DurationSeconds:    l.Duration,
		DistanceMeters:     distance,
		From:               legPlace(l.From),
		To:                 legPlace(l.To),
		Line:               line,
		IntermediateStops:  stops,
		Geometry:           planGeometry{Polyline: l.LegGeometry.Points, Precision: l.LegGeometry.Precision},
		Realtime:           l.RealTime,
		ScheduledDeparture: orTime(l.ScheduledStartTime, l.StartTime).UTC(),
		ScheduledArrival:   orTime(l.ScheduledEndTime, l.EndTime).UTC(),
		Cancelled:          l.Cancelled,
		Alerts:             list,
	}
}

// legPlace is the public form of a point on a leg. MOTIS names non-stop points START and END, so only a
// point with a stop id gets a name.
func legPlace(p motisPlace) planPlace {
	out := planPlace{Latitude: round6(p.Lat), Longitude: round6(p.Lon)}
	if p.StopID != "" {
		name := p.Name
		out.Name = &name
	}
	return out
}

// matchesLeg reports whether a service alert applies to a leg: its route, and its stop when it names one.
func matchesLeg(l motisLeg, item EngineBoundAlert) bool {
	routeOK := l.RouteID == item.RouteID
	if item.RouteID == "" {
		routeOK = strings.HasPrefix(l.RouteID, item.FeedPrefix)
	}
	if !routeOK {
		return false
	}
	if item.StopID == "" {
		return true
	}
	if l.From.StopID == item.StopID || l.To.StopID == item.StopID {
		return true
	}
	for _, s := range l.IntermediateStops {
		if s.StopID == item.StopID {
			return true
		}
	}
	return false
}
