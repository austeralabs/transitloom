package editing

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

const (
	panelPageSize       = 50
	stopMessage         = "The stop name cannot be empty, the sign number cannot be longer than 40 characters, and the coordinates must be valid."
	lineNameMessage     = "Enter at least the line’s short or long name."
	transitModeMessage  = "Choose a valid transit mode."
	serviceDatesMessage = "Choose at least one day; the dates must be valid and the end must not be before the start."
	tripStopsMessage    = "A trip must have at least two stops."
	tripTimesMessage    = "The times are not valid. Use HH:MM:ss, fill in the first and last stop, and keep times moving forward."
	stopTimesMessage    = "The times are not valid. Use HH:MM:ss; a departure must not be before its arrival, nor an arrival before the previous stop’s departure."
)

// dayColumns are the calendar.txt columns of the days of the week, Monday first.
var dayColumns = [7]string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// validTransitTypes are the GTFS route types the panel offers.
var validTransitTypes = map[int]bool{0: true, 1: true, 2: true, 3: true, 4: true, 6: true, 7: true, 12: true}

type createdRow struct {
	ID string `json:"id"`
}

// hasRow reports whether a row of the file has the id in its id column.
func hasRow(rows []Row, column, id string) bool {
	for _, row := range rows {
		if row.Values[column] == id {
			return true
		}
	}
	return false
}

// pageOf returns the page the request asks for; pages are numbered from 1.
func pageOf[T any](items []T, r *http.Request) []T {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil {
		n = 1
	}
	start := min(max(n-1, 0)*panelPageSize, len(items))
	return items[start:min(start+panelPageSize, len(items))]
}

// displayRouteName is the line's short name, or its long name when it has none.
func displayRouteName(row map[string]string) string {
	if short := row["route_short_name"]; short != "" {
		return short
	}
	return row["route_long_name"]
}

// routeNames maps each route id to its display name.
func (p *panel) routeNames(ctx context.Context, feedID string) (map[string]string, error) {
	rows, err := p.m.Rows(ctx, feedID, FileRoutes)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.Values["route_id"]] = displayRouteName(row.Values)
	}
	return names, nil
}

// containsFold reports whether s contains sub, ignoring case.
func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// containsTurkish is containsFold with the Turkish dotted and dotless I, which the panel's staff type.
func containsTurkish(s, sub string) bool {
	return strings.Contains(foldTurkish(s), foldTurkish(sub))
}

// foldTurkish lower-cases text the way Turkish does: I becomes dotless ı, İ becomes i.
// shortcut: a plain case fold, not the full tr-TR collation, so letters sort as Unicode does.
func foldTurkish(s string) string {
	return strings.ToLower(strings.NewReplacer("I", "ı", "İ", "i").Replace(s))
}

// compareTurkish orders names the way the panel lists them: ignoring case, then as written.
func compareTurkish(a, b string) int {
	return cmp.Or(strings.Compare(foldTurkish(a), foldTurkish(b)), strings.Compare(a, b))
}

func (p *panel) listStops(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	rows, err := p.m.Rows(r.Context(), feed.ID, FileStops)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	stops := make([]adminStop, 0, len(rows))
	for _, row := range rows {
		s := adminStop{
			ID: row.Values["stop_id"], Name: row.Values["stop_name"], Code: nonEmpty(row.Values["stop_code"]),
			Latitude: optionalCoordinate(row.Values["stop_lat"]), Longitude: optionalCoordinate(row.Values["stop_lon"]), Edited: row.Edited,
		}
		if query == "" || containsTurkish(s.Name, query) || containsFold(s.ID, query) || (s.Code != nil && containsFold(*s.Code, query)) {
			stops = append(stops, s)
		}
	}
	slices.SortStableFunc(stops, func(a, b adminStop) int { return compareTurkish(a.Name, b.Name) })
	total := len(stops)
	httpx.OK(w, adminStopsPage{Total: total, Stops: pageOf(stops, r)})
}

type adminStop struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Code      *string  `json:"code"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Edited    bool     `json:"edited"`
}

type adminStopsPage struct {
	Total int         `json:"total"`
	Stops []adminStop `json:"stops"`
}

// optionalCoordinate reads a coordinate as stored in the file; nil when it is not a number.
func optionalCoordinate(text string) *float64 {
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil
	}
	return &v
}

// stopChange is a stop as the panel sends it.
type stopChange struct {
	Name      string  `json:"name"`
	Code      string  `json:"code"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func (c stopChange) valid() bool {
	return strings.TrimSpace(c.Name) != "" && utf8.RuneCountInString(c.Name) <= maxPanelName &&
		utf8.RuneCountInString(strings.TrimSpace(c.Code)) <= 40 &&
		c.Latitude >= -90 && c.Latitude <= 90 && c.Longitude >= -180 && c.Longitude <= 180
}

// stopValues are the columns the panel sets on a stop, the id excluded.
func stopValues(c stopChange) map[string]string {
	return map[string]string{
		"stop_name": strings.TrimSpace(c.Name),
		"stop_lat":  formatCoordinate(c.Latitude),
		"stop_lon":  formatCoordinate(c.Longitude),
		"stop_code": strings.TrimSpace(c.Code),
	}
}

func (p *panel) saveRow(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed, file, rowID, idColumn string, values map[string]string, action string) {
	rows, err := p.m.Rows(r.Context(), feed.ID, file)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !hasRow(rows, idColumn, rowID) {
		httpx.NotFound(w)
		return
	}
	if err := p.m.Save(r.Context(), feed.ID, file, rowID, values); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, action, rowID, values) {
		return
	}
	httpx.NoContent(w)
}

func (p *panel) saveStop(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body stopChange
	if !httpx.Decode(w, r, &body) {
		return
	}
	if !body.valid() {
		httpx.BadRequest(w, stopMessage)
		return
	}
	p.saveRow(w, r, user, feed, FileStops, r.PathValue("stopID"), "stop_id", stopValues(body), "edit_stops")
}

func (p *panel) addStop(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body stopChange
	if !httpx.Decode(w, r, &body) {
		return
	}
	if !body.valid() {
		httpx.BadRequest(w, stopMessage)
		return
	}
	if !p.hasFile(w, r, feed) {
		return
	}
	id := NewID()
	values := stopValues(body)
	values["stop_id"] = id
	if err := p.m.AddRow(r.Context(), feed.ID, FileStops, values); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "add_stops", id, values) {
		return
	}
	httpx.OK(w, createdRow{ID: id})
}

// lineProblem is a row of a stop list that could not be read.
type lineProblem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type stopPoint struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type stopImportResult struct {
	New          int           `json:"new"`
	Existing     int           `json:"existing"`
	Stops        []stopPoint   `json:"stops"`
	ProblemCount int           `json:"problemCount"`
	Problems     []lineProblem `json:"problems"`
}

// stopPlace identifies a stop by its name and place, for a stop list row without a code.
func stopPlace(name string, latitude, longitude *float64) string {
	text := func(v *float64) string {
		if v == nil {
			return ""
		}
		return formatCoordinate(*v)
	}
	return name + "|" + text(latitude) + "|" + text(longitude)
}

// importStops reads a stop list. Without apply it only reports what would be added, so it serves as the preview.
func (p *panel) importStops(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		Csv   string `json:"csv"`
		Apply bool   `json:"apply"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	if !p.hasFile(w, r, feed) {
		return
	}
	read, problems, err := ReadStopCSV(body.Csv)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}
	rows, err := p.m.Rows(r.Context(), feed.ID, FileStops)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	codes := map[string]bool{}
	places := map[string]bool{}
	for _, row := range rows {
		codes[row.Values["stop_id"]] = true
		places[stopPlace(row.Values["stop_name"], optionalCoordinate(row.Values["stop_lat"]), optionalCoordinate(row.Values["stop_lon"]))] = true
	}
	// A code says which stop it is; without one, the same name at the same place is the same stop.
	codeTaken := func(code string) bool {
		taken := codes[code]
		codes[code] = true
		return taken
	}

	var added []map[string]string
	result := stopImportResult{Stops: []stopPoint{}}
	for _, row := range read {
		placeTaken := places[stopPlace(row.Name, &row.Latitude, &row.Longitude)]
		places[stopPlace(row.Name, &row.Latitude, &row.Longitude)] = true
		if (placeTaken && row.Code == "") || (row.Code != "" && codeTaken(row.Code)) {
			result.Existing++
			continue
		}
		id := row.Code
		if id == "" {
			id = NewID()
		}
		added = append(added, map[string]string{
			"stop_id":   id,
			"stop_name": row.Name,
			"stop_lat":  formatCoordinate(row.Latitude),
			"stop_lon":  formatCoordinate(row.Longitude),
			"stop_code": row.Sign,
		})
		result.Stops = append(result.Stops, stopPoint{Name: row.Name, Latitude: row.Latitude, Longitude: row.Longitude})
	}
	result.New = len(added)

	if body.Apply && len(added) > 0 {
		if err := p.m.AddRows(r.Context(), feed.ID, FileStops, added); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if !p.audit(w, r, user, &feed.ID, "import_stops", strconv.Itoa(len(added)), nil) {
			return
		}
	}

	result.ProblemCount = len(problems)
	result.Problems = []lineProblem{}
	for _, problem := range problems[:min(len(problems), 50)] {
		result.Problems = append(result.Problems, lineProblem{Line: problem.Line, Message: problem.Message})
	}
	httpx.OK(w, result)
}

type adminRoute struct {
	ID        string  `json:"id"`
	ShortName *string `json:"shortName"`
	LongName  *string `json:"longName"`
	Type      string  `json:"type"`
	Edited    bool    `json:"edited"`
}

func (p *panel) listRoutes(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	rows, err := p.m.Rows(r.Context(), feed.ID, FileRoutes)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	out := make([]adminRoute, 0, len(rows))
	for _, row := range rows {
		out = append(out, adminRoute{
			ID: row.Values["route_id"], ShortName: optional(row.Values, "route_short_name"), LongName: optional(row.Values, "route_long_name"),
			Type: row.Values["route_type"], Edited: row.Edited,
		})
	}
	httpx.OK(w, out)
}

// routeNamesOK checks the names of a line: at least one, and each at most 200 characters.
func routeNamesOK(short, long string) bool {
	return (short != "" || long != "") && utf8.RuneCountInString(short) <= maxPanelName && utf8.RuneCountInString(long) <= maxPanelName
}

func (p *panel) saveRoute(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		ShortName string `json:"shortName"`
		LongName  string `json:"longName"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	short, long := strings.TrimSpace(body.ShortName), strings.TrimSpace(body.LongName)
	// GTFS requires at least one of the two names.
	if !routeNamesOK(short, long) {
		httpx.BadRequest(w, lineNameMessage)
		return
	}
	values := map[string]string{"route_short_name": short, "route_long_name": long}
	p.saveRow(w, r, user, feed, FileRoutes, r.PathValue("routeID"), "route_id", values, "edit_routes")
}

func (p *panel) addRoute(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		ShortName string `json:"shortName"`
		LongName  string `json:"longName"`
		Type      int    `json:"type"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	short, long := strings.TrimSpace(body.ShortName), strings.TrimSpace(body.LongName)
	if !routeNamesOK(short, long) {
		httpx.BadRequest(w, lineNameMessage)
		return
	}
	if !validTransitTypes[body.Type] {
		httpx.BadRequest(w, transitModeMessage)
		return
	}
	if !p.hasFile(w, r, feed) {
		return
	}
	id := NewID()
	values := map[string]string{
		"route_id":         id,
		"route_short_name": short,
		"route_long_name":  long,
		"route_type":       strconv.Itoa(body.Type),
	}
	agency, err := p.m.FirstAgencyID(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if agency != "" {
		values["agency_id"] = agency
	}
	if err := p.m.AddRow(r.Context(), feed.ID, FileRoutes, values); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "add_routes", id, values) {
		return
	}
	httpx.OK(w, createdRow{ID: id})
}

type adminService struct {
	ID        string   `json:"id"`
	Days      []bool   `json:"days"`
	StartDate string   `json:"startDate"`
	EndDate   string   `json:"endDate"`
	Edited    bool     `json:"edited"`
	Lines     []string `json:"lines"`
}

// serviceChange is a calendar as the panel sends it.
type serviceChange struct {
	Days      []bool `json:"days"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

// serviceValid checks at least one day is chosen and the dates are yyyyMMdd with the end not before the start.
func (c serviceChange) serviceValid() bool {
	if len(c.Days) != 7 || !slices.Contains(c.Days, true) {
		return false
	}
	start, err1 := time.Parse("20060102", c.StartDate)
	end, err2 := time.Parse("20060102", c.EndDate)
	return err1 == nil && err2 == nil && !end.Before(start)
}

// serviceValues are the calendar columns the panel sets, the id excluded.
func serviceValues(c serviceChange) map[string]string {
	values := map[string]string{"start_date": c.StartDate, "end_date": c.EndDate}
	for i, day := range dayColumns {
		values[day] = "0"
		if c.Days[i] {
			values[day] = "1"
		}
	}
	return values
}

func (p *panel) listServices(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	ctx := r.Context()
	rows, err := p.m.Rows(ctx, feed.ID, FileCalendar)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	names, err := p.routeNames(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	trips, err := p.m.TripSummaries(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// Which lines run on each set of dates, so a person sees what a change reaches before making it.
	lineSets := map[string]map[string]bool{}
	for _, trip := range trips {
		name := names[trip.RouteID]
		if trip.Removed || name == "" {
			continue
		}
		if lineSets[trip.ServiceID] == nil {
			lineSets[trip.ServiceID] = map[string]bool{}
		}
		lineSets[trip.ServiceID][name] = true
	}
	out := make([]adminService, 0, len(rows))
	for _, row := range rows {
		days := make([]bool, 7)
		for i, day := range dayColumns {
			days[i] = row.Values[day] == "1"
		}
		out = append(out, adminService{
			ID: row.Values["service_id"], Days: days, StartDate: row.Values["start_date"], EndDate: row.Values["end_date"],
			Edited: row.Edited, Lines: sortedNames(lineSets[row.Values["service_id"]]),
		})
	}
	httpx.OK(w, out)
}

// sortedNames returns the set's names in line order, as the panel lists lines: 5 before 10.
func sortedNames(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	slices.SortFunc(out, naturalCompare)
	return out
}

func (p *panel) addService(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body serviceChange
	if !httpx.Decode(w, r, &body) {
		return
	}
	if !body.serviceValid() {
		httpx.BadRequest(w, serviceDatesMessage)
		return
	}
	if !p.hasFile(w, r, feed) {
		return
	}
	id := NewID()
	values := serviceValues(body)
	values["service_id"] = id
	if err := p.m.AddRow(r.Context(), feed.ID, FileCalendar, values); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "add_calendar", id, values) {
		return
	}
	httpx.OK(w, createdRow{ID: id})
}

func (p *panel) saveService(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body serviceChange
	if !httpx.Decode(w, r, &body) {
		return
	}
	if !body.serviceValid() {
		httpx.BadRequest(w, serviceDatesMessage)
		return
	}
	p.saveRow(w, r, user, feed, FileCalendar, r.PathValue("serviceID"), "service_id", serviceValues(body), "edit_calendar")
}

type adminCalendarDate struct {
	ServiceID     string `json:"serviceId"`
	Date          string `json:"date"`
	ExceptionType string `json:"exceptionType"`
	Edited        bool   `json:"edited"`
}

type adminCalendarDates struct {
	// ServiceIDs also names the services that only have dates, which the list of weekly periods leaves out.
	ServiceIDs []string            `json:"serviceIds"`
	Dates      []adminCalendarDate `json:"dates"`
}

func (p *panel) listCalendarDates(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	ctx := r.Context()
	rows, err := p.m.Rows(ctx, feed.ID, FileCalendarDates)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	removed, err := p.m.removedCalendarDates(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	services, err := p.m.ServiceIDs(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	out := make([]adminCalendarDate, 0, len(rows))
	for _, row := range rows {
		sid, date := row.Values["service_id"], row.Values["date"]
		if removed[CalendarDateKey(sid, date)] {
			continue
		}
		out = append(out, adminCalendarDate{
			ServiceID:     sid,
			Date:          date,
			ExceptionType: row.Values["exception_type"],
			Edited:        row.Edited,
		})
	}
	slices.SortStableFunc(out, func(a, b adminCalendarDate) int {
		if c := strings.Compare(a.Date, b.Date); c != 0 {
			return c
		}
		return strings.Compare(a.ServiceID, b.ServiceID)
	})
	httpx.OK(w, adminCalendarDates{ServiceIDs: sortedNames(services), Dates: out})
}

func (p *panel) saveCalendarDate(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		ServiceID     string `json:"serviceId"`
		Date          string `json:"date"`
		ExceptionType string `json:"exceptionType"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	sid := strings.TrimSpace(body.ServiceID)
	date := strings.TrimSpace(body.Date)
	exc := strings.TrimSpace(body.ExceptionType)
	if sid == "" || len(sid) > 200 || (exc != "1" && exc != "2") {
		httpx.BadRequest(w, "Enter a calendar ID, a date and whether service is added or removed.")
		return
	}
	if _, err := time.Parse("20060102", date); err != nil {
		httpx.BadRequest(w, "Enter a valid date.")
		return
	}
	if !p.hasFile(w, r, feed) {
		return
	}
	if err := p.m.SaveCalendarDate(r.Context(), feed.ID, sid, date, exc); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "edit_calendar_dates", sid+" "+date, map[string]string{"service_id": sid, "date": date, "exception_type": exc}) {
		return
	}
	httpx.NoContent(w)
}

func (p *panel) removeCalendarDate(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	sid := strings.TrimSpace(r.PathValue("serviceID"))
	date := strings.TrimSpace(r.PathValue("date"))
	if sid == "" || date == "" {
		httpx.NotFound(w)
		return
	}
	if err := p.m.RemoveCalendarDate(r.Context(), feed.ID, sid, date); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "remove_calendar_date", sid+" "+date, nil) {
		return
	}
	httpx.NoContent(w)
}

type adminTrip struct {
	ID             string  `json:"id"`
	RouteID        string  `json:"routeId"`
	RouteName      *string `json:"routeName"`
	Headsign       *string `json:"headsign"`
	ServiceID      string  `json:"serviceId"`
	StopCount      int     `json:"stopCount"`
	FirstDeparture *string `json:"firstDeparture"`
	LastArrival    *string `json:"lastArrival"`
	ProblemCount   int     `json:"problemCount"`
	Edited         bool    `json:"edited"`
	Removed        bool    `json:"removed"`
}

type adminTripsPage struct {
	Total        int         `json:"total"`
	ProblemTrips int         `json:"problemTrips"`
	Trips        []adminTrip `json:"trips"`
}

// clockText writes a time of the day, or nil for a trip with no timed stop.
func clockText(seconds int) *string {
	if seconds < 0 {
		return nil
	}
	s := FormatTripTime(seconds)
	return &s
}

func (p *panel) listTrips(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	ctx := r.Context()
	routeRows, err := p.m.Rows(ctx, feed.ID, FileRoutes)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	routes := make(map[string]string, len(routeRows))
	routeSearch := make(map[string]string, len(routeRows))
	for _, row := range routeRows {
		routes[row.Values["route_id"]] = displayRouteName(row.Values)
		routeSearch[row.Values["route_id"]] = row.Values["route_short_name"] + " " + row.Values["route_long_name"]
	}
	summaries, err := p.m.TripSummaries(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	onlyProblems, _ := strconv.ParseBool(r.URL.Query().Get("problems"))
	routeID := r.URL.Query().Get("routeId")

	problemTrips := 0
	matches := make([]TripSummary, 0, len(summaries))
	for _, trip := range summaries {
		if trip.ProblemCount > 0 {
			problemTrips++
		}
		if onlyProblems && trip.ProblemCount == 0 || routeID != "" && trip.RouteID != routeID {
			continue
		}
		if text != "" && !(containsFold(trip.ID, text) || containsTurkish(routeSearch[trip.RouteID], text) ||
			(trip.Headsign != nil && containsTurkish(*trip.Headsign, text))) {
			continue
		}
		matches = append(matches, trip)
	}
	slices.SortStableFunc(matches, func(a, b TripSummary) int {
		return cmp.Or(strings.Compare(routes[a.RouteID], routes[b.RouteID]), cmp.Compare(a.FirstDeparture, b.FirstDeparture))
	})

	page := pageOf(matches, r)
	out := adminTripsPage{Total: len(matches), ProblemTrips: problemTrips, Trips: make([]adminTrip, 0, len(page))}
	for _, trip := range page {
		var routeName *string
		if name, ok := routes[trip.RouteID]; ok {
			routeName = &name
		}
		out.Trips = append(out.Trips, adminTrip{
			ID: trip.ID, RouteID: trip.RouteID, RouteName: routeName, Headsign: trip.Headsign, ServiceID: trip.ServiceID,
			StopCount: trip.StopCount, FirstDeparture: clockText(trip.FirstDeparture), LastArrival: clockText(trip.LastArrival),
			ProblemCount: trip.ProblemCount, Edited: trip.Edited, Removed: trip.Removed,
		})
	}
	httpx.OK(w, out)
}

type adminStopTime struct {
	Sequence  string `json:"sequence"`
	StopID    string `json:"stopId"`
	StopName  string `json:"stopName"`
	Arrival   string `json:"arrival"`
	Departure string `json:"departure"`
	Edited    bool   `json:"edited"`
	Problem   bool   `json:"problem"`
}

type adminTripDetail struct {
	ID        string          `json:"id"`
	RouteID   string          `json:"routeId"`
	RouteName *string         `json:"routeName"`
	Headsign  *string         `json:"headsign"`
	ServiceID string          `json:"serviceId"`
	StopTimes []adminStopTime `json:"stopTimes"`
	Removed   bool            `json:"removed"`
}

func (p *panel) getTrip(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	ctx := r.Context()
	trip, err := p.m.Trip(ctx, feed.ID, r.PathValue("tripID"))
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if trip == nil {
		httpx.NotFound(w)
		return
	}
	names, err := p.routeNames(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	pairs := make([]TimePair, len(trip.StopTimes))
	for i, t := range trip.StopTimes {
		pairs[i] = TimePair{Arrival: ParseTripTime(t.Arrival), Departure: ParseTripTime(t.Departure)}
	}
	problems := TripTimeProblems(pairs)
	out := adminTripDetail{ID: trip.ID, RouteID: trip.RouteID, Headsign: trip.Headsign, ServiceID: trip.ServiceID, Removed: trip.Removed, StopTimes: make([]adminStopTime, 0, len(trip.StopTimes))}
	if name, ok := names[trip.RouteID]; ok {
		out.RouteName = &name
	}
	for i, t := range trip.StopTimes {
		out.StopTimes = append(out.StopTimes, adminStopTime{
			Sequence: t.Sequence, StopID: t.StopID, StopName: t.StopName, Arrival: t.Arrival, Departure: t.Departure,
			Edited: t.Edited, Problem: slices.Contains(problems, i),
		})
	}
	httpx.OK(w, out)
}

// stopTimeInput is a stop's times in a trip, as the panel sends them.
type stopTimeInput struct {
	Sequence  string `json:"sequence"`
	Arrival   string `json:"arrival"`
	Departure string `json:"departure"`
}

func (p *panel) saveStopTimes(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		Changes []stopTimeInput `json:"changes"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	tripID := r.PathValue("tripID")
	trip, err := p.m.Trip(r.Context(), feed.ID, tripID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if trip == nil {
		httpx.NotFound(w)
		return
	}
	if len(body.Changes) == 0 {
		httpx.BadRequest(w, "No changes.")
		return
	}
	bySequence := make(map[string]stopTimeInput, len(body.Changes))
	for _, c := range body.Changes {
		bySequence[c.Sequence] = c
	}
	known := make(map[string]bool, len(trip.StopTimes))
	for _, t := range trip.StopTimes {
		known[t.Sequence] = true
	}
	for seq := range bySequence {
		if !known[seq] || len(bySequence) != len(body.Changes) {
			httpx.BadRequest(w, "A stop time not on this trip was sent.")
			return
		}
	}

	// The whole trip is checked, not only the changed rows: a change can break the order with a neighbour.
	merged := make([]SequencedTime, len(trip.StopTimes))
	pairs := make([]TimePair, len(trip.StopTimes))
	for i, t := range trip.StopTimes {
		arrival, departure := t.Arrival, t.Departure
		if c, ok := bySequence[t.Sequence]; ok {
			arrival, departure = strings.TrimSpace(c.Arrival), strings.TrimSpace(c.Departure)
		}
		merged[i] = SequencedTime{Sequence: t.Sequence, Arrival: arrival, Departure: departure}
		pairs[i] = TimePair{Arrival: ParseTripTime(arrival), Departure: ParseTripTime(departure)}
	}
	if problems := TripTimeProblems(pairs); len(problems) > 0 {
		sequences := make([]string, 0, len(problems))
		for _, i := range problems {
			sequences = append(sequences, merged[i].Sequence)
		}
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": stopTimesMessage, "sequences": sequences})
		return
	}

	saved := make([]StopTimeChange, 0, len(body.Changes))
	for _, t := range merged {
		if _, ok := bySequence[t.Sequence]; ok {
			saved = append(saved, StopTimeChange{Sequence: t.Sequence, Arrival: t.Arrival, Departure: t.Departure})
		}
	}
	if err := p.m.SaveStopTimes(r.Context(), feed.ID, tripID, saved); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "edit_stop_times", tripID, body.Changes) {
		return
	}
	httpx.NoContent(w)
}

func (p *panel) saveTripRemoval(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		Removed bool `json:"removed"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	tripID := r.PathValue("tripID")
	trip, err := p.m.Trip(r.Context(), feed.ID, tripID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if trip == nil {
		httpx.NotFound(w)
		return
	}
	if err := p.m.SetTripRemoved(r.Context(), feed.ID, tripID, body.Removed); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	action := "trip_restored"
	if body.Removed {
		action = "trip_removed"
	}
	if !p.audit(w, r, user, &feed.ID, action, tripID, nil) {
		return
	}
	httpx.NoContent(w)
}

func (p *panel) addTrip(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		RouteID   string `json:"routeId"`
		ServiceID string `json:"serviceId"`
		Headsign  string `json:"headsign"`
		Stops     []struct {
			StopID    string `json:"stopId"`
			Arrival   string `json:"arrival"`
			Departure string `json:"departure"`
		} `json:"stops"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	ctx := r.Context()
	if !p.hasFile(w, r, feed) {
		return
	}
	if len(body.Stops) < 2 {
		httpx.BadRequest(w, tripStopsMessage)
		return
	}
	if utf8.RuneCountInString(body.Headsign) > maxPanelName {
		httpx.BadRequest(w, "The direction name is too long.")
		return
	}
	routes, err := p.m.Rows(ctx, feed.ID, FileRoutes)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !hasRow(routes, "route_id", body.RouteID) {
		httpx.BadRequest(w, "The chosen line was not found.")
		return
	}
	services, err := p.m.ServiceIDs(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !services[body.ServiceID] {
		httpx.BadRequest(w, "The chosen calendar was not found.")
		return
	}
	stops, err := p.m.Rows(ctx, feed.ID, FileStops)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	known := map[string]bool{}
	for _, row := range stops {
		known[row.Values["stop_id"]] = true
	}
	var unknown []string
	for _, s := range body.Stops {
		if !known[s.StopID] && !slices.Contains(unknown, s.StopID) {
			unknown = append(unknown, s.StopID)
		}
	}
	if len(unknown) > 0 {
		httpx.BadRequest(w, "These stop codes were not found: "+strings.Join(unknown, ", "))
		return
	}

	inputs := make([]TripStopInput, len(body.Stops))
	pairs := make([]TimePair, len(body.Stops))
	for i, s := range body.Stops {
		arrival, departure := strings.TrimSpace(s.Arrival), strings.TrimSpace(s.Departure)
		inputs[i] = TripStopInput{StopID: s.StopID, Arrival: arrival, Departure: departure}
		pairs[i] = TimePair{Arrival: ParseTripTime(arrival), Departure: ParseTripTime(departure)}
	}
	problems := TripTimeProblems(pairs)
	// GTFS lets only stops in between leave their times out.
	if pairs[0].Arrival == TripTimeEmpty {
		problems = append(problems, 0)
	}
	if last := len(pairs) - 1; pairs[last].Arrival == TripTimeEmpty {
		problems = append(problems, last)
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": tripTimesMessage, "positions": problems})
		return
	}

	id, err := p.m.AddTrip(ctx, feed.ID, body.RouteID, body.ServiceID, body.Headsign, inputs)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "add_trips", id, body) {
		return
	}
	httpx.OK(w, createdRow{ID: id})
}
