package realtime

import (
	"archive/zip"
	"cmp"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // zones for servers without a system tz database
	"unicode/utf8"

	"github.com/austeralabs/transitloom/internal/platform/gtfs"
)

const (
	// StaleAfter is how long a position counts after its time.
	StaleAfter = 5 * time.Minute
	// MaxBatch is the most reports one push may carry; the push handler checks it.
	MaxBatch = 500

	maxVehiclesPerFeed = 2000
	maxSnapMeters      = 1500.0
	maxUpcomingStops   = 15
	// scheduleIdle is how long a read schedule is kept without a push using it.
	scheduleIdle  = 30 * time.Minute
	defaultZone   = "UTC" // agency.txt must name a zone; a feed without one is read as UTC
	timeEmpty     = -1
	timeInvalid   = -2
	secondsPerDay = 86400
)

// Store keeps the latest positions per feed in memory and matches them to the published schedule.
type Store struct {
	now func() time.Time

	mu        sync.Mutex
	feeds     map[string]map[string]Vehicle
	schedules map[string]*cachedSchedule
}

type cachedSchedule struct {
	index *schedule
	used  time.Time
}

// NewStore returns an empty store. now is the clock; tests pass a fixed one.
func NewStore(now func() time.Time) *Store {
	return &Store{now: now, feeds: map[string]map[string]Vehicle{}, schedules: map[string]*cachedSchedule{}}
}

// Upsert stores the valid reports of a feed, matched against the GTFS zip at zipPath (empty when none is published).
// It returns how many reports were stored and how many of those matched a trip.
func (s *Store) Upsert(feedID, zipPath string, reports []VehicleReport) (accepted, matched int) {
	now := s.now()
	sched := s.schedule(zipPath, now)

	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.feeds[feedID]
	if m == nil {
		m = map[string]Vehicle{}
		s.feeds[feedID] = m
	}
	prune(m, now)

	for _, r := range reports {
		id := strings.TrimSpace(r.ID)
		if id == "" || utf8.RuneCountInString(id) > 100 || !(r.Latitude >= -90 && r.Latitude <= 90) || !(r.Longitude >= -180 && r.Longitude <= 180) {
			continue
		}

		recorded := now
		if r.RecordedAt != nil {
			recorded = *r.RecordedAt
			if now.Sub(recorded) > StaleAfter || recorded.Sub(now) > 2*time.Minute {
				continue
			}
		}

		if previous, exists := m[id]; exists {
			if recorded.Before(previous.Timestamp) {
				continue
			}
		} else if len(m) >= maxVehiclesPerFeed {
			continue
		}

		v := Vehicle{ID: id, Latitude: r.Latitude, Longitude: r.Longitude, Timestamp: recorded}
		if r.Bearing != nil && *r.Bearing >= 0 && *r.Bearing <= 360 {
			v.Bearing = r.Bearing
		}
		if r.SpeedKmh != nil && *r.SpeedKmh >= 0 && *r.SpeedKmh <= 200 {
			speed := float32(float64(*r.SpeedKmh) / 3.6)
			v.SpeedMetersPerSecond = &speed
		}
		sched.match(&v, r.Line, r.TripID)

		m[id] = v
		accepted++
		if v.TripID != "" {
			matched++
		}
	}
	return accepted, matched
}

// Active returns the feed's positions that are not stale, sorted by vehicle ID.
func (s *Store) Active(feedID string) []Vehicle {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.feeds[feedID]
	prune(m, s.now())

	out := make([]Vehicle, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b Vehicle) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Counts returns how many of the feed's positions are active and how many of them match a trip.
func (s *Store) Counts(feedID string) (active, matched int) {
	for _, v := range s.Active(feedID) {
		active++
		if v.TripID != "" {
			matched++
		}
	}
	return active, matched
}

func prune(m map[string]Vehicle, now time.Time) {
	for id, v := range m {
		if now.Sub(v.Timestamp) > StaleAfter {
			delete(m, id)
		}
	}
}

// schedule returns the parsed zip at path, nil when there is none or it cannot be read. A zip is read once and
// kept while pushes keep using it, so a push never rereads the whole file.
func (s *Store) schedule(path string, now time.Time) *schedule {
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil
	}

	s.mu.Lock()
	for p, c := range s.schedules {
		if now.Sub(c.used) > scheduleIdle {
			delete(s.schedules, p)
		}
	}
	if c := s.schedules[path]; c != nil {
		c.used = now
		s.mu.Unlock()
		return c.index
	}
	s.mu.Unlock()

	index, err := loadSchedule(path)
	if err != nil {
		slog.Warn("live vehicles cannot use the published schedule", "error", err)
		return nil
	}

	s.mu.Lock()
	s.schedules[path] = &cachedSchedule{index: index, used: now}
	s.mu.Unlock()
	return index
}

// schedule is the part of a published GTFS that matching needs, read once. Methods are safe for concurrent use.
type schedule struct {
	zone              *time.Location
	routeIDs          map[string]bool
	routesByShortName map[string][]string // keyed by lower-case short name
	trips             []*trip
	tripsByID         map[string]*trip
	calendars         []calendar
	exceptions        map[int][]exception // keyed by yyyymmdd
}

type stopTime struct {
	sequence  int
	stopID    string
	lat, lon  float64
	hasCoord  bool
	scheduled int // seconds into the service day, or timeEmpty / timeInvalid
}

type coord struct{ lat, lon float64 }

type trip struct {
	id, routeID, serviceID string
	first, last            int
	stops                  []stopTime
}

type calendar struct {
	serviceID  string
	days       [7]bool // Monday first
	start, end int
}

type exception struct {
	serviceID string
	added     bool
}

var dayColumns = [7]string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

func loadSchedule(path string) (*schedule, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	z := &zr.Reader

	s := &schedule{routeIDs: map[string]bool{}, routesByShortName: map[string][]string{}, tripsByID: map[string]*trip{}, exceptions: map[int][]exception{}}

	var agencyZone string
	if err := gtfs.Rows(z, "agency.txt", func(r map[string]string) error {
		if agencyZone == "" {
			agencyZone = r["agency_timezone"]
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if agencyZone == "" {
		agencyZone = defaultZone
	}
	s.zone, err = time.LoadLocation(agencyZone)
	if err != nil {
		s.zone = time.UTC
	}

	stops := map[string]coord{}
	if err := gtfs.Rows(z, "stops.txt", func(r map[string]string) error {
		lat, errLat := strconv.ParseFloat(r["stop_lat"], 64)
		lon, errLon := strconv.ParseFloat(r["stop_lon"], 64)
		if errLat == nil && errLon == nil {
			stops[r["stop_id"]] = coord{lat, lon}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if err := gtfs.Rows(z, "routes.txt", func(r map[string]string) error {
		id := r["route_id"]
		s.routeIDs[id] = true
		if short := r["route_short_name"]; short != "" {
			key := strings.ToLower(short)
			s.routesByShortName[key] = append(s.routesByShortName[key], id)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if err := gtfs.Rows(z, "calendar.txt", func(r map[string]string) error {
		start, okStart := parseDay(r["start_date"])
		end, okEnd := parseDay(r["end_date"])
		if okStart && okEnd {
			c := calendar{serviceID: r["service_id"], start: start, end: end}
			for i, col := range dayColumns {
				c.days[i] = r[col] == "1"
			}
			s.calendars = append(s.calendars, c)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if err := gtfs.Rows(z, "calendar_dates.txt", func(r map[string]string) error {
		if day, ok := parseDay(r["date"]); ok {
			s.exceptions[day] = append(s.exceptions[day], exception{serviceID: r["service_id"], added: r["exception_type"] == "1"})
		}
		return nil
	}); err != nil {
		return nil, err
	}

	byTrip, err := readStopTimes(z, stops)
	if err != nil {
		return nil, err
	}

	if err := gtfs.Rows(z, "trips.txt", func(r map[string]string) error {
		id := r["trip_id"]
		ordered := byTrip[id]
		slices.SortStableFunc(ordered, func(a, b stopTime) int { return cmp.Compare(a.sequence, b.sequence) })

		t := &trip{id: id, routeID: r["route_id"], serviceID: r["service_id"], last: secondsPerDay, stops: ordered}
		var timed []stopTime
		for _, st := range ordered {
			if st.scheduled >= 0 {
				timed = append(timed, st)
			}
		}
		if len(timed) > 0 {
			t.first = timed[0].scheduled
			t.last = timed[len(timed)-1].scheduled
		}
		s.trips = append(s.trips, t)
		s.tripsByID[id] = t
		return nil
	}); err != nil {
		return nil, err
	}
	return s, nil
}

// readStopTimes groups stop_times.txt by trip. The file can hold millions of rows, so it is streamed. A file
// without the columns read here yields no stop times.
func readStopTimes(z *zip.Reader, stops map[string]coord) (map[string][]stopTime, error) {
	byTrip := map[string][]stopTime{}
	f := gtfs.Find(z, "stop_times.txt")
	if f == nil {
		return byTrip, nil
	}

	var cols struct{ trip, seq, stop, arr, dep int }
	first := true
	err := gtfs.Records(f, func(rec []string) error {
		if first {
			first = false
			cols.trip, cols.seq = slices.Index(rec, "trip_id"), slices.Index(rec, "stop_sequence")
			cols.stop, cols.arr, cols.dep = slices.Index(rec, "stop_id"), slices.Index(rec, "arrival_time"), slices.Index(rec, "departure_time")
			if cols.trip < 0 || cols.seq < 0 || cols.stop < 0 || cols.arr < 0 || cols.dep < 0 {
				return gtfs.ErrStop
			}
			return nil
		}
		width := max(cols.trip, cols.seq, cols.stop, cols.arr, cols.dep) + 1
		if len(rec) < width {
			return nil
		}

		seq, _ := strconv.Atoi(rec[cols.seq])
		stopID := rec[cols.stop]
		c, hasCoord := stops[stopID]
		arrival, departure := parseClock(rec[cols.arr]), parseClock(rec[cols.dep])
		scheduled := arrival
		if departure >= 0 {
			scheduled = departure
		}
		tripID := rec[cols.trip]
		byTrip[tripID] = append(byTrip[tripID], stopTime{sequence: seq, stopID: stopID, lat: c.lat, lon: c.lon, hasCoord: hasCoord, scheduled: scheduled})
		return nil
	})
	return byTrip, err
}

// match fills in the route, trip, stop and delay of v. Without a match only the route, if the line names one, is set.
func (s *schedule) match(v *Vehicle, line, explicitTrip string) {
	if s == nil {
		return
	}
	local := v.Timestamp.In(s.zone)
	today := dayKey(local)
	yesterday := dayKey(local.AddDate(0, 0, -1))
	nowSec := local.Hour()*3600 + local.Minute()*60 + local.Second()

	var resolvedRoute string
	var candidates map[string]bool // nil: any route
	if line = strings.TrimSpace(line); line != "" {
		if s.routeIDs[line] {
			resolvedRoute = line
			candidates = map[string]bool{line: true}
		} else if routes := s.routesByShortName[strings.ToLower(line)]; len(routes) > 0 {
			resolvedRoute = routes[0]
			candidates = map[string]bool{}
			for _, id := range routes {
				candidates[id] = true
			}
		}
	}

	var chosen *trip
	chosenStop := -1
	if explicit := strings.TrimSpace(explicitTrip); explicit != "" && s.tripsByID[explicit] != nil {
		chosen = s.tripsByID[explicit]
		chosenStop, _ = closestStop(chosen.stops, v.Latitude, v.Longitude)
	} else {
		// Today's service, and yesterday's service running past midnight.
		best := math.MaxFloat64
		for _, c := range []struct{ date, clock int }{{today, nowSec}, {yesterday, nowSec + secondsPerDay}} {
			active := s.activeServices(c.date)
			for _, t := range s.trips {
				if candidates != nil && !candidates[t.routeID] {
					continue
				}
				if !active[t.serviceID] || len(t.stops) == 0 {
					continue
				}
				if c.clock < t.first-900 || c.clock > t.last+1800 {
					continue
				}
				idx, dist := closestStop(t.stops, v.Latitude, v.Longitude)
				if idx < 0 || dist > maxSnapMeters {
					continue
				}
				score := dist
				if at := t.stops[idx].scheduled; at >= 0 {
					score += math.Abs(float64(c.clock-at)) * 2
				} else {
					score += 600
				}
				if score < best {
					best, chosen, chosenStop, nowSec = score, t, idx, c.clock
				}
			}
		}
	}

	if chosen == nil || chosenStop < 0 {
		v.RouteID = resolvedRoute
		return
	}

	ms := chosen.stops[chosenStop]
	v.RouteID = chosen.routeID
	v.TripID = chosen.id
	v.CurrentStopSequence = ms.sequence
	v.CurrentStopID = ms.stopID
	if ms.scheduled < 0 {
		return
	}

	delay := min(max(nowSec-ms.scheduled, -600), 7200)
	v.DelaySeconds = &delay
	end := min(chosenStop+maxUpcomingStops, len(chosen.stops))
	for _, st := range chosen.stops[chosenStop:end] {
		v.StopUpdates = append(v.StopUpdates, StopTimeUpdate{StopSequence: st.sequence, StopID: st.stopID, DelaySeconds: delay})
	}
}

// activeServices returns the services running on the day (yyyymmdd).
func (s *schedule) activeServices(day int) map[string]bool {
	weekday := (int(civil(day).Weekday()) + 6) % 7 // Monday = 0
	active := map[string]bool{}
	for _, c := range s.calendars {
		if day >= c.start && day <= c.end && c.days[weekday] {
			active[c.serviceID] = true
		}
	}
	for _, e := range s.exceptions[day] {
		if e.added {
			active[e.serviceID] = true
		} else {
			delete(active, e.serviceID)
		}
	}
	return active
}

// closestStop returns the index of the stop nearest to the point, or -1 with MaxFloat64 when no stop has coordinates.
func closestStop(stops []stopTime, lat, lon float64) (int, float64) {
	best, bestDist := -1, math.MaxFloat64
	for i, st := range stops {
		if !st.hasCoord {
			continue
		}
		if d := distanceMeters(lat, lon, st.lat, st.lon); d < bestDist {
			best, bestDist = i, d
		}
	}
	return best, bestDist
}

// distanceMeters is an equirectangular approximation, which is close enough for snapping within a kilometre or two.
func distanceMeters(lat1, lon1, lat2, lon2 float64) float64 {
	const metersPerDegreeLat = 111_320.0
	dLat := (lat2 - lat1) * metersPerDegreeLat
	dLon := (lon2 - lon1) * metersPerDegreeLat * math.Cos((lat1+lat2)*0.5*(math.Pi/180.0))
	return math.Sqrt(dLat*dLat + dLon*dLon)
}

// civil returns the calendar date yyyymmdd at UTC midnight, for its weekday.
func civil(day int) time.Time {
	return time.Date(day/10000, time.Month(day/100%100), day%100, 0, 0, 0, 0, time.UTC)
}

func dayKey(t time.Time) int {
	y, m, d := t.Date()
	return y*10000 + int(m)*100 + d
}

// parseDay reads a GTFS date (yyyymmdd).
func parseDay(s string) (int, bool) {
	t, err := time.Parse("20060102", s)
	if err != nil {
		return 0, false
	}
	return dayKey(t), true
}

// parseClock reads a GTFS time (hh:mm:ss, hours may pass 24) as seconds into the service day.
func parseClock(s string) int {
	if s == "" {
		return timeEmpty
	}
	first := strings.IndexByte(s, ':')
	if first <= 0 || len(s) != first+6 || s[first+3] != ':' {
		return timeInvalid
	}
	h, okH := digits(s[:first])
	m, okM := digits(s[first+1 : first+3])
	sec, okS := digits(s[first+4:])
	if !okH || !okM || !okS || h > 999 || m > 59 || sec > 59 {
		return timeInvalid
	}
	return h*3600 + m*60 + sec
}

func digits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
		if n > 1_000_000 {
			return 0, false
		}
	}
	return n, true
}
