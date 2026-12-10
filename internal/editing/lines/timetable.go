package lines

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/transitloom/transitloom/internal/editing"
	"github.com/transitloom/transitloom/internal/platform/httpx"
)

// importBodyLimit allows a timetable of the 5 MB limit, which is larger than httpx's JSON limit, plus its JSON.
const importBodyLimit = 2*editing.MaxTimetableCharacters + httpx.MaxJSONBody

var errWorkbookUnreadable = errors.New("The Excel file could not be read. Save it again as .xlsx.")

// timetableRequest is an import as the panel sends it: a CSV text, or an .xlsx workbook in base64. The days and
// dates apply to a CSV; a workbook's sheets name their own days.
type timetableRequest struct {
	CSV       string       `json:"csv"`
	Workbook  *string      `json:"workbook"`
	Days      []bool       `json:"days"`
	StartDate string       `json:"startDate"`
	EndDate   string       `json:"endDate"`
	Type      int          `json:"type"`
	Apply     bool         `json:"apply"`
	NewStops  []placedStop `json:"newStops"`
}

type placedStop struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type importSheet struct {
	name  string
	days  []bool
	lines []editing.TimetableLine
}

// importLine is a line of the import with the service id of its sheet's days.
type importLine struct {
	sheet   string
	service string
	line    editing.TimetableLine
}

type importedLine struct {
	Name      string  `json:"name"`
	Direction *string `json:"direction"`
	Stops     int     `json:"stops"`
	Trips     int     `json:"trips"`
	Sheet     *string `json:"sheet"`
}

type problemJSON struct {
	Line    int     `json:"line"`
	Message string  `json:"message"`
	Sheet   *string `json:"sheet"`
}

type importResult struct {
	Lines        []importedLine `json:"lines"`
	Problems     []problemJSON  `json:"problems"`
	MissingStops []string       `json:"missingStops"`
}

// importTimetable reads a timetable and, when asked and the file has no problems, adds its lines to the feed.
// Nothing is written from a file with problems, so a half-imported timetable cannot be published by mistake.
func (m *Module) importTimetable(w http.ResponseWriter, r *http.Request) {
	ctx, feedID := r.Context(), feedOf(r)
	var req timetableRequest
	if !decodeImport(w, r, &req) {
		return
	}
	if !m.requireFile(w, r, feedID) {
		return
	}
	if !validType(req.Type) {
		httpx.BadRequest(w, "Choose a valid transit mode.")
		return
	}
	sheets, problems, err := readSheets(req)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}

	calendars := make([]map[string]string, len(sheets))
	var lines []importLine
	for i, s := range sheets {
		calendars[i] = calendarFor(s.days, req.StartDate, req.EndDate)
		if calendars[i] == nil {
			httpx.BadRequest(w, "Choose at least one day and valid dates.")
			return
		}
		for _, l := range s.lines {
			lines = append(lines, importLine{sheet: s.name, service: calendars[i]["service_id"], line: l})
		}
	}

	stops, err := m.editor.Rows(ctx, feedID, editing.FileStops)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// A stop is matched by its name, or by its id; the first stop with a name wins.
	byKey := map[string]string{}
	for _, s := range stops {
		if _, ok := byKey[strings.ToLower(s.Values["stop_name"])]; !ok {
			byKey[strings.ToLower(s.Values["stop_name"])] = s.Values["stop_id"]
		}
	}
	for _, s := range stops {
		byKey[strings.ToLower(s.Values["stop_id"])] = s.Values["stop_id"]
	}
	missing := []string{}
	seen := map[string]bool{}
	for _, l := range lines {
		for _, name := range l.line.Stops {
			key := strings.ToLower(name)
			if _, ok := byKey[key]; ok || seen[key] {
				continue
			}
			seen[key] = true
			missing = append(missing, name)
		}
	}

	routes, err := m.editor.Rows(ctx, feedID, editing.FileRoutes)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	existing := map[string]bool{}
	for _, route := range routes {
		existing[strings.ToLower(route.Values["route_short_name"])] = true
	}
	names := map[string]bool{}
	for _, l := range lines {
		if names[l.line.Name] {
			continue
		}
		names[l.line.Name] = true
		if existing[strings.ToLower(l.line.Name)] {
			problems = append(problems, editing.TimetableProblem{Message: fmt.Sprintf("This line already exists: %s.", l.line.Name)})
		}
	}

	trips := 0
	for _, l := range lines {
		trips += len(l.line.Trips)
	}
	if trips > maxNewTrips {
		httpx.BadRequest(w, msgTooMany)
		return
	}

	result := importResult{Lines: make([]importedLine, 0, len(lines)), Problems: make([]problemJSON, 0, len(problems)), MissingStops: missing}
	for _, l := range lines {
		result.Lines = append(result.Lines, importedLine{Name: l.line.Name, Direction: l.line.Direction, Stops: len(l.line.Stops), Trips: len(l.line.Trips), Sheet: nilIfEmpty(l.sheet)})
	}
	for _, p := range problems {
		result.Problems = append(result.Problems, problemJSON{Line: p.Line, Message: p.Message, Sheet: nilIfEmpty(p.Sheet)})
	}

	placed := map[string]placedStop{}
	for _, p := range req.NewStops {
		if p.Latitude >= -90 && p.Latitude <= 90 && p.Longitude >= -180 && p.Longitude <= 180 {
			placed[strings.ToLower(p.Name)] = p
		}
	}
	if !req.Apply || len(problems) > 0 || len(lines) == 0 || !allPlaced(missing, placed) {
		httpx.OK(w, result)
		return
	}

	var rows []editing.FileRow
	for _, name := range missing {
		id := editing.NewID()
		byKey[strings.ToLower(name)] = id
		p := placed[strings.ToLower(name)]
		rows = append(rows, editing.FileRow{File: editing.FileStops, Values: map[string]string{
			"stop_id":   id,
			"stop_name": name,
			"stop_lat":  formatCoordinate(p.Latitude),
			"stop_lon":  formatCoordinate(p.Longitude),
		}})
	}
	for _, c := range calendars {
		rows = append(rows, editing.FileRow{File: editing.FileCalendar, Values: c})
	}
	agency, err := m.editor.FirstAgencyID(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var created []editing.GeneratedTrip
	routeNames, groups := groupBy(lines, func(l importLine) string { return l.line.Name })
	for g, name := range routeNames {
		routeID := editing.NewID()
		route := map[string]string{"route_id": routeID, "route_short_name": name, "route_long_name": "", "route_type": strconv.Itoa(req.Type)}
		if agency != "" {
			route["agency_id"] = agency
		}
		rows = append(rows, editing.FileRow{File: editing.FileRoutes, Values: route})

		var directions []*string
		for _, l := range groups[g] {
			if indexOfDirection(directions, l.line.Direction) < 0 {
				directions = append(directions, l.line.Direction)
			}
		}
		for _, l := range groups[g] {
			direction := strconv.Itoa(min(indexOfDirection(directions, l.line.Direction), 1))
			for _, trip := range l.line.Trips {
				if len(trip) == 0 {
					continue
				}
				stops := make([]editing.GeneratedStop, len(trip))
				for i, call := range trip {
					stops[i] = editing.GeneratedStop{StopID: byKey[strings.ToLower(l.line.Stops[call.Position])], Arrival: call.Seconds, Departure: call.Seconds}
				}
				headsign := l.line.Stops[trip[len(trip)-1].Position]
				if l.line.Direction != nil {
					headsign = *l.line.Direction
				}
				created = append(created, editing.GeneratedTrip{
					Columns: map[string]string{"route_id": routeID, "service_id": l.service, "direction_id": direction, "trip_headsign": headsign},
					Stops:   stops,
				})
			}
		}
	}

	if err := m.editor.ReplaceTrips(ctx, feedID, nil, created, rows); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !m.record(w, r, feedID, "timetable_imported", "", map[string]int{"lines": len(lines), "trips": len(created)}) {
		return
	}
	httpx.OK(w, result)
}

// readSheets reads the CSV or the workbook into sheets. A CSV is one sheet, on the days the panel was given.
func readSheets(req timetableRequest) ([]importSheet, []editing.TimetableProblem, error) {
	if req.Workbook == nil {
		lines, problems, err := editing.ReadTimetableCSV(req.CSV)
		if err != nil {
			return nil, nil, err
		}
		return []importSheet{{days: req.Days, lines: lines}}, problems, nil
	}
	data, err := base64.StdEncoding.DecodeString(*req.Workbook)
	if err != nil {
		return nil, nil, errWorkbookUnreadable
	}
	read, problems, err := editing.ReadTimetableWorkbook(data)
	if err != nil {
		return nil, nil, err
	}
	sheets := make([]importSheet, len(read))
	for i, s := range read {
		sheets[i] = importSheet{name: s.Name, days: slices.Clone(s.Days[:]), lines: s.Lines}
	}
	return sheets, problems, nil
}

// decodeImport reads an import body, which can be several times the size httpx allows for other JSON.
func decodeImport(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, importBodyLimit)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.Error(w, http.StatusRequestEntityTooLarge, "The request is too large.")
		} else {
			httpx.BadRequest(w, "The request body is not valid JSON.")
		}
		return false
	}
	return true
}

func allPlaced(names []string, placed map[string]placedStop) bool {
	for _, name := range names {
		if _, ok := placed[strings.ToLower(name)]; !ok {
			return false
		}
	}
	return true
}

// indexOfDirection finds a direction among the distinct ones; a missing direction is its own value.
func indexOfDirection(directions []*string, direction *string) int {
	for i, d := range directions {
		if d == nil || direction == nil {
			if d == direction {
				return i
			}
		} else if *d == *direction {
			return i
		}
	}
	return -1
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// formatCoordinate writes a coordinate with up to six decimals, as the stop files do.
func formatCoordinate(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(v, 'f', 6, 64), "0"), ".")
}
