// Package lines is the panel's view of a feed's lines: the lines people recognize, instead of the file's separate
// tables. Every route sits behind sign-in and the feed's access rule.
package lines

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/editing"
	"github.com/transitloom/transitloom/internal/feeds"
	"github.com/transitloom/transitloom/internal/platform/auth"
	"github.com/transitloom/transitloom/internal/platform/gtfs"
	"github.com/transitloom/transitloom/internal/platform/httpx"
	"github.com/transitloom/transitloom/internal/platform/ids"
)

// Feeds is what the module needs from the feeds module.
type Feeds interface {
	ByID(ctx context.Context, id string) (*feeds.Feed, error)
	UpstreamFile(ctx context.Context, feedID string) (path, source string, err error)
}

// Cities is what the module needs from the cities module: the signed-in user's city, for its name and engine.
type Cities interface {
	ByID(ctx context.Context, id string) (*cities.City, error)
}

// Audit is what the module needs from the accounts module, to record a change in the feed's history.
type Audit interface {
	Record(ctx context.Context, cityID, actor string, feedID *string, action, subject string, details any) error
}

const (
	maxNameLength = 200
	maxMinutes    = 600
	// Each trip is stored row by row until the file is built, so a slip like "every minute" must not fill the database.
	maxNewTrips = 3000
	ringSign    = "Ring"

	msgDuration  = "Enter the end-to-end duration in minutes."
	msgRing      = "A circular line has at least three different stops."
	msgBadBands  = "Write times as HH:MM; the frequency must be in minutes. For a single trip, the start and end must match."
	msgTooMany   = "That is too many trips to create at once. Lower the frequency or narrow the time range."
	msgTwiceADay = "A day cannot have two timetables for the same dates. Change that day's times on its own row."
	msgStops     = "Choose at least two different stops; stops must have a position on the map."
	msgNoFile    = "This data has no file yet. Start it from scratch first."
	msgHasFile   = "This data already has a file."
)

var (
	dayColumns = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
	// turkishLower folds the two Turkish capitals before lower-casing, so that sorting follows the city's language.
	turkishLower = strings.NewReplacer("İ", "i", "I", "ı")
)

// Module serves the line routes.
type Module struct {
	editor    *editing.Module
	catalog   Feeds
	cityStore Cities
	audit     Audit
	client    *http.Client
	searchURL string
}

func New(editor *editing.Module, catalog Feeds, cityStore Cities, audit Audit) *Module {
	return &Module{
		editor:    editor,
		catalog:   catalog,
		cityStore: cityStore,
		audit:     audit,
		client:    &http.Client{Timeout: 30 * time.Second},
		searchURL: nominatimURL,
	}
}

// Routes registers the line routes; requireUser is the accounts module's sign-in check.
func (m *Module) Routes(mux *http.ServeMux, requireUser httpx.Middleware) {
	route := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, requireUser(m.feedAccess(h))) }
	route("GET /admin/v1/feeds/{feedID}/lines", m.list)
	route("POST /admin/v1/feeds/{feedID}/lines", m.create)
	route("POST /admin/v1/feeds/{feedID}/lines/import", m.importTimetable)
	route("GET /admin/v1/feeds/{feedID}/lines/{routeID}", m.get)
	route("PUT /admin/v1/feeds/{feedID}/lines/{routeID}/schedule", m.changeSchedule)
	route("PUT /admin/v1/feeds/{feedID}/lines/{routeID}/stops", m.changeStops)
	route("PUT /admin/v1/feeds/{feedID}/lines/{routeID}/cars", m.changeCars)
	route("PUT /admin/v1/feeds/{feedID}/lines/{routeID}/approximate", m.changeApproximate)
	route("DELETE /admin/v1/feeds/{feedID}/lines/{routeID}", m.remove)
	route("POST /admin/v1/feeds/{feedID}/lines/{routeID}/shape", m.drawShape)
	route("POST /admin/v1/feeds/{feedID}/start", m.start)
	route("GET /admin/v1/feeds/{feedID}/place-suggestion", m.suggestPlace)
}

// feedAccess answers 404 unless the feed is in the signed-in user's city and the user may edit it.
func (m *Module) feedAccess(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFrom(r.Context())
		feed, err := m.catalog.ByID(r.Context(), feedOf(r))
		if errors.Is(err, feeds.ErrNotFound) {
			httpx.NotFound(w)
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if u == nil || feed == nil || feed.CityID != u.CityID || !u.CanEditFeed(feed.ID) {
			httpx.NotFound(w)
			return
		}
		next(w, r)
	})
}

func feedOf(r *http.Request) string { return ids.Normal(r.PathValue("feedID")) }

// JSON shapes, as the panel reads them.

type adminLine struct {
	ID          string  `json:"id"`
	ShortName   *string `json:"shortName"`
	LongName    *string `json:"longName"`
	Type        string  `json:"type"`
	TripCount   int     `json:"tripCount"`
	Edited      bool    `json:"edited"`
	CarriesCars bool    `json:"carriesCars"`
	Approximate bool    `json:"approximate"`
}

type adminLineStop struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Code      *string  `json:"code"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type adminRun struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Every *int   `json:"every"`
	Count int    `json:"count"`
}

type adminSchedule struct {
	ServiceID      string     `json:"serviceId"`
	Days           []bool     `json:"days"`
	StartDate      *string    `json:"startDate"`
	EndDate        *string    `json:"endDate"`
	TemplateTripID string     `json:"templateTripId"`
	TripCount      int        `json:"tripCount"`
	Minutes        int        `json:"minutes"`
	Runs           []adminRun `json:"runs"`
}

type adminDirection struct {
	TemplateTripID string          `json:"templateTripId"`
	Headsign       *string         `json:"headsign"`
	Ring           bool            `json:"ring"`
	Stops          []adminLineStop `json:"stops"`
	Schedules      []adminSchedule `json:"schedules"`
}

type adminLineDetail struct {
	Line       adminLine        `json:"line"`
	Directions []adminDirection `json:"directions"`
}

type newLine struct {
	ShortName      string        `json:"shortName"`
	LongName       string        `json:"longName"`
	Type           int           `json:"type"`
	StopIDs        []string      `json:"stopIds"`
	Minutes        int           `json:"minutes"`
	BothDirections bool          `json:"bothDirections"`
	Ring           bool          `json:"ring"`
	CarriesCars    bool          `json:"carriesCars"`
	Approximate    bool          `json:"approximate"`
	Schedules      []newSchedule `json:"schedules"`
}

type newSchedule struct {
	Days      []bool     `json:"days"`
	StartDate string     `json:"startDate"`
	EndDate   string     `json:"endDate"`
	Bands     []timeBand `json:"bands"`
}

type timeBand struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Every *int   `json:"every"`
}

type scheduleChange struct {
	TemplateTripID string       `json:"templateTripId"`
	ServiceID      *string      `json:"serviceId"`
	NewService     *newSchedule `json:"newService"`
	Bands          []timeBand   `json:"bands"`
}

type stopsChange struct {
	TemplateTripID string   `json:"templateTripId"`
	StopIDs        []string `json:"stopIds"`
	Minutes        int      `json:"minutes"`
}

// stopPoint is a stop of a line with its position.
type stopPoint struct {
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	ctx, feedID := r.Context(), feedOf(r)
	trips, err := m.editor.TripSummaries(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	counts := map[string]int{}
	for _, t := range trips {
		if !t.Removed {
			counts[t.RouteID]++
		}
	}
	routes, err := m.editor.Rows(ctx, feedID, editing.FileRoutes)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	cars, err := m.editor.CarRoutes(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	out := make([]adminLine, 0, len(routes))
	for _, route := range routes {
		out = append(out, toLine(route, counts[route.Values["route_id"]], cars))
	}
	slices.SortStableFunc(out, compareLines)
	httpx.OK(w, out)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, routeID := r.Context(), feedOf(r), r.PathValue("routeID")
	route, found, err := m.findRoute(ctx, feedID, routeID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !found {
		httpx.NotFound(w)
		return
	}
	trips, err := m.editor.TripSummaries(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var mine []editing.TripSummary
	for _, t := range trips {
		if t.RouteID == routeID && !t.Removed && len(t.Pattern) > 0 && t.FirstDeparture >= 0 {
			mine = append(mine, t)
		}
	}
	stops, err := m.indexed(ctx, feedID, editing.FileStops, "stop_id")
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	services, err := m.indexed(ctx, feedID, editing.FileCalendar, "service_id")
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	cars, err := m.editor.CarRoutes(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// Ordered by stops rather than by trip count, so that changing a timetable does not swap the directions on screen.
	slices.SortStableFunc(mine, func(a, b editing.TripSummary) int {
		return strings.Compare(strings.Join(a.Pattern, "\n"), strings.Join(b.Pattern, "\n"))
	})
	_, groups := groupBy(mine, func(t editing.TripSummary) string { return strings.Join(t.Pattern, "\n") })
	directions := make([]adminDirection, 0, len(groups))
	for _, group := range groups {
		first := group[0]
		direction := adminDirection{
			TemplateTripID: first.ID,
			Headsign:       first.Headsign,
			Ring:           isRing(first.Pattern),
			Stops:          make([]adminLineStop, 0, len(first.Pattern)),
			Schedules:      schedulesOf(group, services),
		}
		for _, id := range first.Pattern {
			direction.Stops = append(direction.Stops, toStop(id, stops))
		}
		directions = append(directions, direction)
	}
	httpx.OK(w, adminLineDetail{Line: toLine(route, len(mine), cars), Directions: directions})
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	ctx, feedID := r.Context(), feedOf(r)
	var line newLine
	if !httpx.Decode(w, r, &line) {
		return
	}
	shortName, longName := strings.TrimSpace(line.ShortName), strings.TrimSpace(line.LongName)
	if (shortName == "" && longName == "") || utf8.RuneCountInString(shortName) > maxNameLength || utf8.RuneCountInString(longName) > maxNameLength {
		httpx.BadRequest(w, "Enter the line’s number or name.")
		return
	}
	if !validType(line.Type) {
		httpx.BadRequest(w, "Choose a valid transit mode.")
		return
	}
	if !m.requireFile(w, r, feedID) {
		return
	}
	if line.Minutes < 1 || line.Minutes > maxMinutes {
		httpx.BadRequest(w, msgDuration)
		return
	}
	if line.Ring && distinctCount(line.StopIDs) < 3 {
		httpx.BadRequest(w, msgRing)
		return
	}
	stopIDs := line.StopIDs
	if line.Ring {
		stopIDs = closedLap(stopIDs)
	}
	points, err := m.points(ctx, feedID, stopIDs)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if points == nil {
		httpx.BadRequest(w, msgStops)
		return
	}
	if len(line.Schedules) == 0 {
		httpx.BadRequest(w, "Enter at least one day and time range.")
		return
	}
	if overlapping(line.Schedules) {
		httpx.BadRequest(w, msgTwiceADay)
		return
	}

	routeID := editing.NewID()
	route := map[string]string{
		"route_id":         routeID,
		"route_short_name": shortName,
		"route_long_name":  longName,
		"route_type":       strconv.Itoa(line.Type),
	}
	agency, err := m.editor.FirstAgencyID(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if agency != "" {
		route["agency_id"] = agency
	}
	rows := []editing.FileRow{{File: editing.FileRoutes, Values: route}}
	var created []editing.GeneratedTrip
	directions := []bool{false}
	if line.BothDirections && !line.Ring {
		directions = []bool{false, true}
	}
	lap := line.Minutes * 60
	for _, s := range line.Schedules {
		calendar := calendarFor(s.Days, s.StartDate, s.EndDate)
		if calendar == nil {
			httpx.BadRequest(w, "Each row needs at least one day and valid dates.")
			return
		}
		departures, ok := editing.ApplyBands(nil, toBands(s.Bands))
		if !ok || len(departures) == 0 {
			httpx.BadRequest(w, msgBadBands)
			return
		}
		rows = append(rows, editing.FileRow{File: editing.FileCalendar, Values: calendar})
		for _, reversed := range directions {
			ordered := slices.Clone(points)
			if reversed {
				slices.Reverse(ordered)
			}
			offsets := editing.StopOffsets(latLons(ordered), lap)
			stops := func(departure int) []editing.GeneratedStop { return stopTimes(ordered, offsets, departure) }
			if line.Ring {
				columns := map[string]string{"route_id": routeID, "service_id": calendar["service_id"], "direction_id": "0"}
				created = append(created, laps(departures, lap, columns, stops)...)
				continue
			}
			direction := "0"
			if reversed {
				direction = "1"
			}
			for _, departure := range departures {
				created = append(created, editing.GeneratedTrip{
					Columns: map[string]string{
						"route_id":      routeID,
						"service_id":    calendar["service_id"],
						"direction_id":  direction,
						"trip_headsign": ordered[len(ordered)-1].Name,
					},
					Stops: stops(departure),
				})
			}
		}
		if len(created) > maxNewTrips {
			httpx.BadRequest(w, msgTooMany)
			return
		}
	}

	if err := m.editor.ReplaceTrips(ctx, feedID, nil, created, rows); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if line.CarriesCars {
		if err := m.editor.SetCarriesCars(ctx, feedID, routeID, true); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	if line.Approximate {
		if err := m.editor.Save(ctx, feedID, editing.FileRoutes, routeID, map[string]string{gtfs.ApproximateColumn: "1"}); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	subject := shortName
	if subject == "" {
		subject = longName
	}
	if !m.record(w, r, feedID, "line_created", subject, map[string]int{"trips": len(created)}) {
		return
	}
	httpx.OK(w, map[string]string{"id": routeID})
}

func (m *Module) changeSchedule(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, routeID := r.Context(), feedOf(r), r.PathValue("routeID")
	var change scheduleChange
	if !httpx.Decode(w, r, &change) {
		return
	}
	trips, err := m.editor.TripSummaries(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	template := findTemplate(trips, change.TemplateTripID, routeID)
	if template == nil {
		httpx.NotFound(w)
		return
	}

	var rows []editing.FileRow
	var serviceID string
	switch {
	case change.NewService != nil:
		s := change.NewService
		calendar := calendarFor(s.Days, s.StartDate, s.EndDate)
		if calendar == nil {
			httpx.BadRequest(w, "Choose at least one day and valid dates.")
			return
		}
		running := map[string]bool{}
		for _, t := range trips {
			if t.RouteID == routeID && !t.Removed && slices.Equal(t.Pattern, template.Pattern) {
				running[t.ServiceID] = true
			}
		}
		calendars, err := m.editor.Rows(ctx, feedID, editing.FileCalendar)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		for _, c := range calendars {
			if running[c.Values["service_id"]] && sameDays(s.Days, s.StartDate, s.EndDate, daysOf(c.Values), c.Values["start_date"], c.Values["end_date"]) {
				httpx.BadRequest(w, msgTwiceADay)
				return
			}
		}
		rows = append(rows, editing.FileRow{File: editing.FileCalendar, Values: calendar})
		serviceID = calendar["service_id"]
	case change.ServiceID != nil:
		serviceID = *change.ServiceID
	default:
		httpx.BadRequest(w, "Choose the days.")
		return
	}

	var group []editing.TripSummary
	for _, t := range trips {
		if t.RouteID == routeID && !t.Removed && t.ServiceID == serviceID && slices.Equal(t.Pattern, template.Pattern) && t.FirstDeparture >= 0 {
			group = append(group, t)
		}
	}
	bands := change.Bands
	if change.NewService != nil {
		bands = change.NewService.Bands
	}
	departures, ok := editing.ApplyBands(firstDepartures(group), toBands(bands))
	if !ok || (change.NewService != nil && len(departures) == 0) {
		httpx.BadRequest(w, msgBadBands)
		return
	}
	wanted, had := toSet(departures), toSet(firstDepartures(group))
	var added []int
	for _, d := range departures {
		if !had[d] {
			added = append(added, d)
		}
	}
	if len(added) > maxNewTrips {
		httpx.BadRequest(w, msgTooMany)
		return
	}

	columns, err := m.editor.TripColumns(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var created []editing.GeneratedTrip
	removed := group
	// A ring made here chains its laps anew, as another timetable means other vehicles. A ring from a file keeps its own blocks.
	if isRing(template.Pattern) && strings.HasPrefix(columns[template.ID]["block_id"], editing.AddedPrefix) {
		created, err = m.ringCopies(ctx, feedID, template.ID, serviceID, columns[template.ID], departures)
	} else {
		created, err = m.editor.Copies(ctx, feedID, template.ID, added, serviceID)
		removed = nil
		for _, t := range group {
			if !wanted[t.FirstDeparture] {
				removed = append(removed, t)
			}
		}
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := m.editor.ReplaceTrips(ctx, feedID, removed, created, rows); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !m.record(w, r, feedID, "line_schedule_changed", routeID, map[string]any{"service": serviceID, "removed": len(removed), "added": len(added)}) {
		return
	}
	httpx.NoContent(w)
}

// ringCopies makes a ring's laps for the given departures, with the template's stops and lap time.
func (m *Module) ringCopies(ctx context.Context, feedID, templateID, serviceID string, columns map[string]string, departures []int) ([]editing.GeneratedTrip, error) {
	detail, err := m.editor.Trip(ctx, feedID, templateID)
	if err != nil {
		return nil, err
	}
	if detail == nil || len(detail.StopTimes) == 0 {
		return nil, errors.New("the ring to copy has no stop times")
	}
	type timed struct {
		stop            string
		arrival, depart int
	}
	times := make([]timed, len(detail.StopTimes))
	for i, t := range detail.StopTimes {
		times[i] = timed{stop: t.StopID, arrival: editing.ParseTripTime(t.Arrival), depart: editing.ParseTripTime(t.Departure)}
	}
	start := times[0].depart
	lapSeconds := times[len(times)-1].arrival - start
	cols := maps.Clone(columns)
	cols["service_id"] = serviceID
	return laps(departures, lapSeconds, cols, func(departure int) []editing.GeneratedStop {
		out := make([]editing.GeneratedStop, len(times))
		for i, t := range times {
			out[i] = editing.GeneratedStop{StopID: t.stop, Arrival: t.arrival - start + departure, Departure: t.depart - start + departure}
		}
		return out
	}), nil
}

func (m *Module) changeStops(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, routeID := r.Context(), feedOf(r), r.PathValue("routeID")
	var change stopsChange
	if !httpx.Decode(w, r, &change) {
		return
	}
	trips, err := m.editor.TripSummaries(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	template := findTemplate(trips, change.TemplateTripID, routeID)
	if template == nil {
		httpx.NotFound(w)
		return
	}
	if change.Minutes < 1 || change.Minutes > maxMinutes {
		httpx.BadRequest(w, msgDuration)
		return
	}
	ring := isRing(template.Pattern)
	if ring && distinctCount(change.StopIDs) < 3 {
		httpx.BadRequest(w, msgRing)
		return
	}
	stopIDs := change.StopIDs
	if ring {
		stopIDs = closedLap(stopIDs)
	}
	points, err := m.points(ctx, feedID, stopIDs)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if points == nil {
		httpx.BadRequest(w, msgStops)
		return
	}

	var group []editing.TripSummary
	for _, t := range trips {
		if t.RouteID == routeID && !t.Removed && slices.Equal(t.Pattern, template.Pattern) && t.FirstDeparture >= 0 {
			group = append(group, t)
		}
	}
	columns, err := m.editor.TripColumns(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	lap := change.Minutes * 60
	offsets := editing.StopOffsets(latLons(points), lap)
	var created []editing.GeneratedTrip
	_, byService := groupBy(group, func(t editing.TripSummary) string { return t.ServiceID })
	for _, days := range byService {
		// The drawn path followed the old stops, and a change of duration means other vehicles.
		values := map[string]string{}
		maps.Copy(values, columns[days[0].ID])
		delete(values, "shape_id")
		delete(values, "block_id")
		stops := func(departure int) []editing.GeneratedStop { return stopTimes(points, offsets, departure) }
		if ring {
			created = append(created, laps(firstDepartures(days), lap, values, stops)...)
			continue
		}
		values["trip_headsign"] = points[len(points)-1].Name
		for _, t := range days {
			created = append(created, editing.GeneratedTrip{Columns: values, Stops: stops(t.FirstDeparture)})
		}
	}

	if err := m.editor.ReplaceTrips(ctx, feedID, group, created, nil); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !m.record(w, r, feedID, "line_stops_changed", routeID, map[string]any{"stops": change.StopIDs, "trips": len(group)}) {
		return
	}
	httpx.NoContent(w)
}

func (m *Module) changeCars(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, routeID := r.Context(), feedOf(r), r.PathValue("routeID")
	var change struct {
		CarriesCars bool `json:"carriesCars"`
	}
	if !httpx.Decode(w, r, &change) {
		return
	}
	_, found, err := m.findRoute(ctx, feedID, routeID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !found {
		httpx.NotFound(w)
		return
	}
	if err := m.editor.SetCarriesCars(ctx, feedID, routeID, change.CarriesCars); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !m.record(w, r, feedID, "line_cars_changed", routeID, map[string]bool{"carries": change.CarriesCars}) {
		return
	}
	httpx.NoContent(w)
}

func (m *Module) changeApproximate(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, routeID := r.Context(), feedOf(r), r.PathValue("routeID")
	var change struct {
		Approximate bool `json:"approximate"`
	}
	if !httpx.Decode(w, r, &change) {
		return
	}
	_, found, err := m.findRoute(ctx, feedID, routeID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !found {
		httpx.NotFound(w)
		return
	}
	value := "0"
	if change.Approximate {
		value = "1"
	}
	if err := m.editor.Save(ctx, feedID, editing.FileRoutes, routeID, map[string]string{gtfs.ApproximateColumn: value}); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !m.record(w, r, feedID, "line_approximate_changed", routeID, map[string]bool{"approximate": change.Approximate}) {
		return
	}
	httpx.NoContent(w)
}

func (m *Module) remove(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, routeID := r.Context(), feedOf(r), r.PathValue("routeID")
	_, found, err := m.findRoute(ctx, feedID, routeID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !found {
		httpx.NotFound(w)
		return
	}
	trips, err := m.editor.TripSummaries(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var group []editing.TripSummary
	for _, t := range trips {
		if t.RouteID == routeID && !t.Removed {
			group = append(group, t)
		}
	}
	if err := m.editor.ReplaceTrips(ctx, feedID, group, nil, nil); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := m.editor.RemoveAddedRow(ctx, feedID, editing.FileRoutes, routeID); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !m.record(w, r, feedID, "line_removed", routeID, map[string]int{"trips": len(group)}) {
		return
	}
	httpx.NoContent(w)
}

// start gives a feed that has no usable file an empty one, so that its lines can be entered by hand.
func (m *Module) start(w http.ResponseWriter, r *http.Request) {
	ctx, feedID := r.Context(), feedOf(r)
	if err := m.editor.StartBlank(ctx, feedID); err != nil {
		if errors.Is(err, editing.ErrHasFile) {
			httpx.Error(w, http.StatusConflict, msgHasFile)
			return
		}
		httpx.Internal(w, r, err)
		return
	}
	if !m.record(w, r, feedID, "feed_started", "", nil) {
		return
	}
	httpx.NoContent(w)
}

// requireFile answers 409 when the feed has no file yet; it reports whether the handler may go on.
func (m *Module) requireFile(w http.ResponseWriter, r *http.Request, feedID string) bool {
	path, _, err := m.catalog.UpstreamFile(r.Context(), feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return false
	}
	if path == "" {
		httpx.Error(w, http.StatusConflict, msgNoFile)
		return false
	}
	return true
}

// record writes the change to the feed's history and reports whether that worked.
func (m *Module) record(w http.ResponseWriter, r *http.Request, feedID, action, subject string, details any) bool {
	u := auth.UserFrom(r.Context())
	if err := m.audit.Record(r.Context(), u.CityID, u.Email, &feedID, action, subject, details); err != nil {
		httpx.Internal(w, r, err)
		return false
	}
	return true
}

func (m *Module) findRoute(ctx context.Context, feedID, routeID string) (editing.Row, bool, error) {
	routes, err := m.editor.Rows(ctx, feedID, editing.FileRoutes)
	if err != nil {
		return editing.Row{}, false, err
	}
	for _, route := range routes {
		if route.Values["route_id"] == routeID {
			return route, true, nil
		}
	}
	return editing.Row{}, false, nil
}

// indexed returns a file's corrected rows by one of their columns.
func (m *Module) indexed(ctx context.Context, feedID, file, column string) (map[string]map[string]string, error) {
	rows, err := m.editor.Rows(ctx, feedID, file)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]string, len(rows))
	for _, row := range rows {
		out[row.Values[column]] = row.Values
	}
	return out, nil
}

// points returns the stops in order with their positions, or nil when fewer than two different stops can be placed.
func (m *Module) points(ctx context.Context, feedID string, stopIDs []string) ([]stopPoint, error) {
	if len(stopIDs) < 2 || distinctCount(stopIDs) < 2 {
		return nil, nil
	}
	stops, err := m.indexed(ctx, feedID, editing.FileStops, "stop_id")
	if err != nil {
		return nil, err
	}
	out := make([]stopPoint, 0, len(stopIDs))
	for _, id := range stopIDs {
		row := stops[id]
		lat, okLat := coordinate(row, "stop_lat")
		lon, okLon := coordinate(row, "stop_lon")
		if !okLat || !okLon {
			return nil, nil
		}
		out = append(out, stopPoint{ID: id, Name: row["stop_name"], Latitude: lat, Longitude: lon})
	}
	return out, nil
}

func toLine(route editing.Row, tripCount int, cars map[string]bool) adminLine {
	return adminLine{
		ID:          route.Values["route_id"],
		ShortName:   optional(route.Values, "route_short_name"),
		LongName:    optional(route.Values, "route_long_name"),
		Type:        route.Values["route_type"],
		TripCount:   tripCount,
		Edited:      route.Edited,
		CarriesCars: cars[route.Values["route_id"]],
		Approximate: route.Values[gtfs.ApproximateColumn] == "1",
	}
}

func toStop(id string, stops map[string]map[string]string) adminLineStop {
	row := stops[id]
	name, ok := row["stop_name"]
	if !ok {
		name = id
	}
	var code *string
	if c := row["stop_code"]; c != "" {
		code = &c
	}
	return adminLineStop{
		ID:        id,
		Name:      name,
		Code:      code,
		Latitude:  optionalCoordinate(row, "stop_lat"),
		Longitude: optionalCoordinate(row, "stop_lon"),
	}
}

// schedulesOf groups a direction's trips by their service, in calendar order: weekdays first.
func schedulesOf(group []editing.TripSummary, services map[string]map[string]string) []adminSchedule {
	ids, byService := groupBy(group, func(t editing.TripSummary) string { return t.ServiceID })
	out := make([]adminSchedule, 0, len(ids))
	for i, id := range ids {
		trips := byService[i]
		first := trips[0]
		for _, t := range trips[1:] {
			if t.FirstDeparture < first.FirstDeparture {
				first = t
			}
		}
		departures := make([]int, len(trips))
		for j, t := range trips {
			departures[j] = t.FirstDeparture
		}
		s := adminSchedule{
			ServiceID:      id,
			TemplateTripID: first.ID,
			TripCount:      len(trips),
			Minutes:        max(0, first.LastArrival-first.FirstDeparture) / 60,
			Runs:           make([]adminRun, 0),
		}
		for _, run := range editing.SummarizeDepartures(departures) {
			s.Runs = append(s.Runs, adminRun{From: editing.FormatClock(run.From), To: editing.FormatClock(run.To), Every: run.EveryMinutes, Count: run.Count})
		}
		if cal, ok := services[id]; ok {
			s.Days = daysOf(cal)
			s.StartDate = optional(cal, "start_date")
			s.EndDate = optional(cal, "end_date")
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b adminSchedule) int { return dayOrder(a.Days) - dayOrder(b.Days) })
	return out
}

// dayOrder puts a schedule by the first day it runs on; one without a calendar goes last.
func dayOrder(days []bool) int {
	if days == nil {
		return 7
	}
	return max(0, slices.Index(days, true))
}

// isRing: a ring ends where it starts. A line with a single stop is not going anywhere, ring or not.
func isRing(stops []string) bool { return len(stops) > 2 && stops[0] == stops[len(stops)-1] }

// closedLap ends a lap back at its first stop, however the stops were given.
func closedLap(ids []string) []string {
	if len(ids) > 0 && ids[0] != ids[len(ids)-1] {
		return append(slices.Clone(ids), ids[0])
	}
	return slices.Clone(ids)
}

// laps makes a ring's trips of one set of days. Each lap is named after its vehicle, so the engine can chain the
// laps and a rider can stay on past the end of a lap.
func laps(departures []int, lapSeconds int, columns map[string]string, stops func(departure int) []editing.GeneratedStop) []editing.GeneratedTrip {
	sorted := slices.Clone(departures)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	vehicles := editing.VehiclesForLaps(sorted, lapSeconds)
	blocks := map[int]string{}
	for _, v := range vehicles {
		if _, ok := blocks[v]; !ok {
			blocks[v] = editing.NewID()
		}
	}
	out := make([]editing.GeneratedTrip, 0, len(sorted))
	for i, departure := range sorted {
		cols := maps.Clone(columns)
		cols["block_id"] = blocks[vehicles[i]]
		// Without its own sign the engine would name the last stop, which is where a rider got on the lap.
		cols["trip_headsign"] = ringSign
		out = append(out, editing.GeneratedTrip{Columns: cols, Stops: stops(departure)})
	}
	return out
}

// stopTimes gives each stop of a trip its time, shared out by the offsets from the first stop.
func stopTimes(stops []stopPoint, offsets []int, departure int) []editing.GeneratedStop {
	out := make([]editing.GeneratedStop, len(stops))
	for i, s := range stops {
		at := departure + offsets[i]
		out[i] = editing.GeneratedStop{StopID: s.ID, Arrival: at, Departure: at}
	}
	return out
}

func latLons(points []stopPoint) []editing.LatLon {
	out := make([]editing.LatLon, len(points))
	for i, p := range points {
		out[i] = editing.LatLon{Latitude: p.Latitude, Longitude: p.Longitude}
	}
	return out
}

func findTemplate(trips []editing.TripSummary, tripID, routeID string) *editing.TripSummary {
	for i := range trips {
		t := &trips[i]
		if t.ID == tripID && t.RouteID == routeID && !t.Removed && len(t.Pattern) > 0 {
			return t
		}
	}
	return nil
}

// groupBy splits items by key, in the order each key first appears.
func groupBy[K comparable, T any](items []T, key func(T) K) ([]K, [][]T) {
	var keys []K
	var groups [][]T
	at := map[K]int{}
	for _, item := range items {
		k := key(item)
		i, ok := at[k]
		if !ok {
			i = len(keys)
			at[k] = i
			keys = append(keys, k)
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], item)
	}
	return keys, groups
}

func firstDepartures(trips []editing.TripSummary) []int {
	out := make([]int, len(trips))
	for i, t := range trips {
		out[i] = t.FirstDeparture
	}
	return out
}

func toSet(values []int) map[int]bool {
	set := make(map[int]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

func toBands(bands []timeBand) []editing.TimetableBand {
	out := make([]editing.TimetableBand, len(bands))
	for i, b := range bands {
		out[i] = editing.TimetableBand{From: b.From, To: b.To, Every: b.Every}
	}
	return out
}

// calendarFor makes the calendar row of a set of days, or nil when no day is chosen or a date is not yyyyMMdd.
func calendarFor(days []bool, start, end string) map[string]string {
	s, errStart := time.Parse(dateLayout, start)
	e, errEnd := time.Parse(dateLayout, end)
	if len(days) != 7 || !slices.Contains(days, true) || errStart != nil || errEnd != nil || e.Before(s) {
		return nil
	}
	row := map[string]string{"service_id": editing.NewID(), "start_date": start, "end_date": end}
	for i, column := range dayColumns {
		row[column] = "0"
		if days[i] {
			row[column] = "1"
		}
	}
	return row
}

const dateLayout = "20060102"

// sameDays reports whether two sets of days share a day in dates that meet. Dates are yyyyMMdd, so they compare as text.
func sameDays(days []bool, start, end string, other []bool, otherStart, otherEnd string) bool {
	if len(days) != 7 || len(other) != 7 || start > otherEnd || otherStart > end {
		return false
	}
	for i := range days {
		if days[i] && other[i] {
			return true
		}
	}
	return false
}

// overlapping reports whether two of the schedules give one day two timetables for the same dates.
func overlapping(schedules []newSchedule) bool {
	for i, s := range schedules {
		for _, o := range schedules[i+1:] {
			if sameDays(s.Days, s.StartDate, s.EndDate, o.Days, o.StartDate, o.EndDate) {
				return true
			}
		}
	}
	return false
}

func daysOf(row map[string]string) []bool {
	days := make([]bool, len(dayColumns))
	for i, column := range dayColumns {
		days[i] = row[column] == "1"
	}
	return days
}

// validType lists the GTFS route types the panel offers.
func validType(t int) bool {
	switch t {
	case 0, 1, 2, 3, 4, 6, 7, 12:
		return true
	}
	return false
}

func distinctCount(values []string) int {
	set := map[string]bool{}
	for _, v := range values {
		set[v] = true
	}
	return len(set)
}

func coordinate(row map[string]string, column string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(row[column]), 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func optionalCoordinate(row map[string]string, column string) *float64 {
	if v, ok := coordinate(row, column); ok {
		return &v
	}
	return nil
}

// optional returns a column's text, or nil when the row has no such column.
func optional(row map[string]string, column string) *string {
	if v, ok := row[column]; ok {
		return &v
	}
	return nil
}

func compareLines(a, b adminLine) int {
	if n := cmp.Compare(lineNumber(a), lineNumber(b)); n != 0 {
		return n
	}
	return cmp.Compare(turkishLower.Replace(label(a)), turkishLower.Replace(label(b)))
}

// lineNumber sorts numbered lines by their number; other lines come after them.
func lineNumber(l adminLine) int {
	if l.ShortName != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(*l.ShortName)); err == nil {
			return n
		}
	}
	return math.MaxInt32
}

func label(l adminLine) string {
	switch {
	case l.ShortName != nil:
		return *l.ShortName
	case l.LongName != nil:
		return *l.LongName
	}
	return ""
}
