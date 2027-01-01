package realtime

import (
	"archive/zip"
	"cmp"
	"context"
	"log/slog"
	"math"
	"os"
	"runtime"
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
	// MaxFutureSkew allows for small differences between device and server clocks.
	MaxFutureSkew = 2 * time.Minute
	// MaxBatch is the most reports one push may carry; the push handler checks it.
	MaxBatch = 500

	MaxVehiclesPerFeed = 2000
	MaxSpeedKmh        = 200
	MaxBearing         = 360
	maxSnapMeters      = 1500.0
	maxUpcomingStops   = 15
	earlyWindow        = 15 * 60
	lateWindow         = 30 * 60
	bucketSeconds      = 15 * 60
	// scheduleIdle is how long an unused schedule is kept.
	scheduleIdle  = 30 * time.Minute
	defaultZone   = "UTC" // agency.txt must name a zone; a feed without one is read as UTC
	timeEmpty     = -1
	timeInvalid   = -2
	secondsPerDay = 86400
)

// Store keeps the latest positions per feed in memory and matches them to the published schedule.
type Store struct {
	now      func() time.Time
	matching chan struct{}

	mu        sync.Mutex
	feeds     map[string]map[string]gpsPosition
	schedules map[string]*cachedSchedule
}

// Each release has immutable zip paths. Different vehicles can still be
// reporting against different releases during a switch.
type gpsPosition struct {
	Vehicle
	schedulePath  string
	confirmedTrip string
	confirmedAt   time.Time
	pendingTrip   string
	observedTrip  string
	contested     bool
	priorTrip     string
	priorAt       time.Time
}

type obsKey struct {
	id string
	at time.Time
}

// Never publish an old assignment in place of a conflicting one. Remember it
// privately so that a retry, a missing ID, a third ID or a simultaneous
// conflict at the same timestamp cannot restore a trip or confirm a switch.
func (prev gpsPosition) next(v Vehicle, path string, batchContested bool) gpsPosition {
	sameTime := prev.ID != "" && v.Timestamp.Equal(prev.Timestamp)
	priorTrip, priorAt := prev.confirmedTrip, prev.confirmedAt
	if sameTime && prev.schedulePath == path {
		priorTrip, priorAt = prev.priorTrip, prev.priorAt
	} else if prev.schedulePath != path {
		priorTrip, priorAt = "", time.Time{}
	}
	// An unverified or off-duty observation also contradicts a match.
	// Replaying a measurement under a new release is not fresh evidence.
	contested := batchContested || (sameTime && (prev.schedulePath != path || prev.contested || v.TripID != prev.observedTrip))
	if contested {
		return gpsPosition{
			Vehicle:       positionOnly(v),
			schedulePath:  path,
			confirmedTrip: priorTrip,
			confirmedAt:   priorAt,
			contested:     true,
			priorTrip:     priorTrip,
			priorAt:       priorAt,
		}
	}
	next := gpsPosition{
		Vehicle:      v,
		schedulePath: path,
		observedTrip: v.TripID,
		priorTrip:    priorTrip,
		priorAt:      priorAt,
	}
	recent := prev.schedulePath == path && prev.confirmedTrip != "" && v.Timestamp.Sub(prev.confirmedAt) <= continuityGap
	confirmedSwitch := v.TripID != "" && v.TripID == prev.pendingTrip && v.Timestamp.After(prev.Timestamp)
	if recent && v.TripID != prev.confirmedTrip && !confirmedSwitch {
		next.confirmedTrip, next.confirmedAt = prev.confirmedTrip, prev.confirmedAt
		next.pendingTrip = v.TripID
		if v.TripID != "" {
			next.Vehicle = positionOnly(v)
		}
	} else if v.TripID != "" {
		next.confirmedTrip, next.confirmedAt = v.TripID, v.Timestamp
	}
	return next
}

func positionOnly(v Vehicle) Vehicle {
	return Vehicle{ID: v.ID, Latitude: v.Latitude, Longitude: v.Longitude, Timestamp: v.Timestamp,
		Bearing: v.Bearing, SpeedMetersPerSecond: v.SpeedMetersPerSecond}
}

type cachedSchedule struct {
	load func() (*schedule, error)
	used time.Time
}

// NewStore returns an empty store. now is the clock; tests pass a fixed one.
func NewStore(now func() time.Time) *Store {
	return &Store{
		now:       now,
		matching:  make(chan struct{}, min(4, runtime.GOMAXPROCS(0))),
		feeds:     map[string]map[string]gpsPosition{},
		schedules: map[string]*cachedSchedule{},
	}
}

// ValidPosition checks a normalized vehicle identity and WGS84 coordinates.
func ValidPosition(id string, lat, lon float64) bool {
	return id != "" && utf8.RuneCountInString(id) <= 100 && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

// Prepare validates and matches reports without publishing them. An empty zipPath leaves them unmatched.
func (s *Store) Prepare(ctx context.Context, zipPath string, reports []VehicleReport, received time.Time) ([]Vehicle, error) {
	return s.prepare(ctx, zipPath, reports, received, (*batchMatcher).match)
}

func (s *Store) prepare(ctx context.Context, zipPath string, reports []VehicleReport, received time.Time, match func(*batchMatcher, *Vehicle, VehicleReport)) ([]Vehicle, error) {
	// Pushes and snapshots share the same limit without blocking readers.
	select {
	case s.matching <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.matching }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	matcher := batchMatcher{schedule: s.schedule(zipPath, received)}
	positions := make([]Vehicle, 0, len(reports))

	for _, r := range reports {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := strings.TrimSpace(r.ID)
		if !ValidPosition(id, r.Latitude, r.Longitude) {
			continue
		}

		recorded := received
		if r.RecordedAt != nil {
			recorded = *r.RecordedAt
			if received.Sub(recorded) > StaleAfter || recorded.Sub(received) > MaxFutureSkew {
				continue
			}
		}

		v := Vehicle{ID: id, Latitude: r.Latitude, Longitude: r.Longitude, Timestamp: recorded}
		if r.Bearing != nil && *r.Bearing >= 0 && *r.Bearing <= MaxBearing {
			v.Bearing = r.Bearing
		}
		if r.SpeedKmh != nil && *r.SpeedKmh >= 0 && *r.SpeedKmh <= MaxSpeedKmh {
			speed := float32(float64(*r.SpeedKmh) / 3.6)
			v.SpeedMetersPerSecond = &speed
		}
		match(&matcher, &v, r)
		positions = append(positions, v)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return positions, nil
}

// Upsert stores the valid reports of a feed, returning how many were stored and how many matched a trip.
func (s *Store) Upsert(feedID, zipPath string, reports []VehicleReport) (accepted, matched int) {
	positions, err := s.prepare(context.Background(), zipPath, reports, s.now(), (*batchMatcher).matchPublic)
	if err != nil {
		return 0, 0
	}

	var contested map[obsKey]bool
	if len(positions) > 1 {
		seen := make(map[obsKey]string, len(positions))
		for _, v := range positions {
			k := obsKey{v.ID, v.Timestamp.UTC().Round(0)}
			if first, ok := seen[k]; !ok {
				seen[k] = v.TripID
			} else if first != v.TripID {
				if contested == nil {
					contested = map[obsKey]bool{}
				}
				contested[k] = true
			}
		}
	}

	// A newer report may have arrived while this batch was being matched.
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	m := s.feeds[feedID]
	if m == nil {
		m = map[string]gpsPosition{}
		s.feeds[feedID] = m
	}
	prune(m, now)
	for _, v := range positions {
		if now.Sub(v.Timestamp) > StaleAfter || v.Timestamp.Sub(now) > MaxFutureSkew {
			continue
		}
		previous, exists := m[v.ID]
		if exists && v.Timestamp.Before(previous.Timestamp) || !exists && len(m) >= MaxVehiclesPerFeed {
			continue
		}
		pos := previous.next(v, zipPath, contested[obsKey{v.ID, v.Timestamp.UTC().Round(0)}])
		m[v.ID] = pos
		accepted++
		if pos.TripID != "" {
			matched++
		}
	}
	return accepted, matched
}

// Active returns the feed's positions that are not stale, sorted by vehicle ID.
func (s *Store) Active(feedID string) []Vehicle {
	_, positions := s.Snapshot(feedID)
	return positions
}

// Snapshot returns the time used to expire reports and the remaining positions sorted by vehicle ID.
func (s *Store) Snapshot(feedID string) (time.Time, []Vehicle) {
	return s.snapshot(feedID, nil)
}

// ForSchedule returns passenger positions. Only verified trips on the active
// release may supply a TripDescriptor, stops or delays, even for a known line.
func (s *Store) ForSchedule(feedID, path string) []Vehicle {
	_, positions := s.snapshot(feedID, &path)
	return positions
}

func (s *Store) snapshot(feedID string, path *string) (time.Time, []Vehicle) {
	s.mu.Lock()
	now := s.now()
	m := s.feeds[feedID]
	prune(m, now)

	out := make([]Vehicle, 0, len(m))
	for _, pos := range m {
		v := pos.Vehicle
		if path != nil && (*path != pos.schedulePath || v.TripID == "") {
			v = positionOnly(v)
		}
		out = append(out, v)
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b Vehicle) int { return strings.Compare(a.ID, b.ID) })
	return now, out
}

// Counts returns how many of the feed's positions are active and how many of them match a trip.
func (s *Store) Counts(feedID string) (active, matched int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.feeds[feedID]
	prune(m, s.now())
	for _, v := range m {
		if v.TripID != "" {
			matched++
		}
	}
	return len(m), matched
}

func prune(m map[string]gpsPosition, now time.Time) {
	for id, v := range m {
		if now.Sub(v.Timestamp) > StaleAfter {
			delete(m, id)
		}
	}
}

// schedule returns the parsed zip at path, nil when there is none or it cannot be read. A zip is read once and
// kept while batches keep using it.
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
	c := s.schedules[path]
	if c == nil {
		c = &cachedSchedule{load: sync.OnceValues(func() (*schedule, error) {
			return loadSchedule(path)
		})}
		s.schedules[path] = c
	}
	c.used = now
	s.mu.Unlock()

	index, err := c.load()
	if err != nil {
		s.mu.Lock()
		if s.schedules[path] == c {
			delete(s.schedules, path)
		}
		s.mu.Unlock()
		slog.Warn("live vehicles cannot use the published schedule", "error", err)
		return nil
	}
	return index
}

// schedule is the part of a published GTFS that matching needs, read once. Methods are safe for concurrent use.
type schedule struct {
	zone              *time.Location
	routeLabels       map[string]string
	stopNames         map[string]string
	routesByShortName map[string][]string // keyed by lower-case short name
	trips             []*trip
	byRoute           map[string][]*trip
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
	id, routeID, serviceID, direction string
	first, last                       int
	stops                             []stopTime
	multipleDepartures                bool // A trip ID alone cannot identify this departure.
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

	s := &schedule{
		byRoute:     map[string][]*trip{},
		routeLabels: map[string]string{}, stopNames: map[string]string{},
		routesByShortName: map[string][]string{}, tripsByID: map[string]*trip{}, exceptions: map[int][]exception{},
	}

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
			s.stopNames[r["stop_id"]] = r["stop_name"]
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if err := gtfs.Rows(z, "routes.txt", func(r map[string]string) error {
		id := r["route_id"]
		s.routeLabels[id] = cmp.Or(r["route_short_name"], r["route_long_name"], id)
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

		t := &trip{id: id, direction: r["direction_id"], routeID: r["route_id"], serviceID: r["service_id"], last: secondsPerDay, stops: ordered}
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
		t.multipleDepartures = s.tripsByID[id] != nil
		s.trips = append(s.trips, t)
		s.byRoute[t.routeID] = append(s.byRoute[t.routeID], t)
		s.tripsByID[id] = t
		return nil
	}); err != nil {
		return nil, err
	}
	// A frequency template is not an individual scheduled departure.
	if err := gtfs.Rows(z, "frequencies.txt", func(r map[string]string) error {
		if t := s.tripsByID[r["trip_id"]]; t != nil {
			t.multipleDepartures = true
		}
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

// Calendar lookups belong to one batch, so concurrent matches never mutate the shared schedule.
type batchMatcher struct {
	*schedule
	services   map[int]map[string]bool
	candidates map[tripWindow][]*trip
	nearest    []int           // Reused within this batch only.
	choices    []tripCandidate // Scratch space for the current private fleet report.
}

type tripWindow struct {
	day, start int
}

// Scan the full timetable once per time bucket, keeping GTFS order for equal scores.
// Each position still checks the exact time window before choosing a stop.
func (s *batchMatcher) tripsNear(day, clock int) []*trip {
	// Round down even for negative clocks just before tomorrow's first trips.
	start := clock - clock%bucketSeconds
	if start > clock {
		start -= bucketSeconds
	}
	key := tripWindow{day, start}
	if trips, ok := s.candidates[key]; ok {
		return trips
	}
	active := s.servicesOn(day)
	var trips []*trip
	for _, t := range s.trips {
		if t.first-earlyWindow >= key.start+bucketSeconds || t.last+lateWindow < key.start {
			continue
		}
		if len(t.stops) > 0 && active[t.serviceID] {
			trips = append(trips, t)
		}
	}
	if s.candidates == nil {
		s.candidates = make(map[tripWindow][]*trip)
	}
	s.candidates[key] = trips
	return trips
}

func (s *batchMatcher) servicesOn(day int) map[string]bool {
	if s.services == nil {
		s.services = make(map[int]map[string]bool)
	}
	if s.services[day] == nil {
		s.services[day] = s.activeServices(day)
	}
	return s.services[day]
}

// A stop at 24:10 belongs to yesterday at 00:12. A cancelled run must not fall
// back to the same trip a day away and produce a misleading clamped delay.
func (s *batchMatcher) explicitClock(t *trip, local time.Time, scheduled int) (int, bool) {
	clock := secondsSinceMidnight(local)
	if scheduled-clock > secondsPerDay/2 {
		clock += secondsPerDay
		local = local.AddDate(0, 0, -1)
	} else if clock-scheduled > secondsPerDay/2 {
		clock -= secondsPerDay
		if clock < scheduled-earlyWindow {
			return 0, false
		}
		local = local.AddDate(0, 0, 1)
	}
	return clock, s.servicesOn(dayKey(local))[t.serviceID]
}

func secondsSinceMidnight(local time.Time) int {
	return local.Hour()*3600 + local.Minute()*60 + local.Second()
}

// Resolve a route ID before considering short names, which can identify several routes.
func (s *schedule) routesForLine(line string) []string {
	if line == "" {
		return nil
	}
	if _, ok := s.routeLabels[line]; ok {
		return []string{line}
	}
	return s.routesByShortName[strings.ToLower(line)]
}

type tripCandidate struct {
	trip              *trip
	day, clock, index int
	distance          float64
	cost              float64 // Set for private fleet alternatives only.
}

func (c tripCandidate) stop() stopTime { return c.trip.stops[c.index] }

func (c tripCandidate) score() float64 {
	if at := c.stop().scheduled; at >= 0 {
		return c.distance + math.Abs(float64(c.clock-at))*2
	}
	return c.distance + 600
}

// A report can be for yesterday's late service or tomorrow's early departure.
// A reported fleet trip goes through the same checks without scanning unrelated trips.
func (s *batchMatcher) scanTrips(v *Vehicle, routes []string, reported *trip, allVisits bool, visit func(tripCandidate)) {
	local := v.Timestamp.In(s.zone)
	current := secondsSinceMidnight(local)
	for _, offset := range [...]int{0, -1, 1} {
		clock := current - offset*secondsPerDay
		if clock < -earlyWindow {
			continue
		}
		day := dayKey(local.AddDate(0, 0, offset))
		var trips []*trip
		if reported == nil {
			trips = s.tripsNear(day, clock)
		} else if s.servicesOn(day)[reported.serviceID] {
			trips = []*trip{reported}
		}
		for _, t := range trips {
			if len(routes) > 0 && !slices.Contains(routes, t.routeID) {
				continue
			}
			if clock < t.first-earlyWindow || clock > t.last+lateWindow {
				continue
			}
			indexes, dist := s.closestStops(t.stops, v, maxSnapMeters)
			for _, idx := range indexes {
				visit(tripCandidate{trip: t, day: day, clock: clock, index: idx, distance: dist})
				if !allVisits {
					break
				}
			}
		}
	}
}

// matchPublic publishes trip, stop and delay only for an explicit trip ID in the same report that passes
// active GTFS, route, service-day/window, stop proximity and ambiguity checks. It never guesses a trip.
func (s *batchMatcher) matchPublic(v *Vehicle, r VehicleReport) {
	switch r.ServiceStatus {
	case "", InService, ServiceUnknown:
	default:
		return
	}
	if s.schedule == nil {
		return
	}
	line := strings.TrimSpace(r.Line)
	routes := s.routesForLine(line)
	if line != "" && len(routes) == 0 {
		return
	}
	if len(routes) == 1 {
		v.RouteID, v.RouteLabel = routes[0], s.routeLabels[routes[0]]
	}
	id := strings.TrimSpace(r.TripID)
	if id == "" {
		return
	}
	reported := s.tripsByID[id]
	if reported == nil || reported.multipleDepartures {
		return
	}
	chosen, reason := s.firstObservation(v, routes, reported)
	if reason != "" {
		return
	}
	// A long trip may be active while the vehicle is nowhere near the
	// scheduled part of its route.
	if delay := chosen.lateness(v); delay < -earlyWindow || delay > lateWindow {
		return
	}
	s.assignPublic(v, r.GPSContext, chosen)
}

// Legacy matcher kept for Prepare and pilot comparisons.
func (s *batchMatcher) match(v *Vehicle, r VehicleReport) {
	if s.schedule == nil {
		return
	}
	routes := s.routesForLine(strings.TrimSpace(r.Line))
	var chosen tripCandidate
	var explicit *trip
	if id := strings.TrimSpace(r.TripID); id != "" {
		explicit = s.tripsByID[id]
	}
	if explicit != nil {
		if indexes, _ := s.closestStops(explicit.stops, v, math.MaxFloat64); len(indexes) > 0 {
			chosen.trip, chosen.index = explicit, indexes[0]
		}
	} else {
		best := math.MaxFloat64
		s.scanTrips(v, routes, nil, false, func(c tripCandidate) {
			if score := c.score(); score < best {
				chosen, best = c, score
			}
		})
	}
	if chosen.trip == nil {
		if len(routes) > 0 {
			v.RouteID = routes[0]
			v.RouteLabel = s.routeLabels[v.RouteID]
		}
		return
	}
	s.assign(v, chosen, explicit != nil)
}

func (s *batchMatcher) assign(v *Vehicle, c tripCandidate, gpsExplicit bool) {
	chosen, chosenStop, nowSec := c.trip, c.index, c.clock
	ms := chosen.stops[chosenStop]
	v.RouteID = chosen.routeID
	v.RouteLabel = cmp.Or(s.routeLabels[chosen.routeID], chosen.routeID)
	v.TripID = chosen.id
	v.CurrentStopSequence = ms.sequence
	v.CurrentStopID = ms.stopID
	v.CurrentStopName = s.stopNames[ms.stopID]
	if ms.scheduled < 0 {
		return
	}
	if gpsExplicit {
		var ok bool
		nowSec, ok = s.explicitClock(chosen, v.Timestamp.In(s.zone), ms.scheduled)
		if !ok {
			return
		}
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

const metersPerDegreeLat = 111_320.0

// Keep all equally close visits in stop sequence order, including a loop's return stop.
func (s *batchMatcher) closestStops(stops []stopTime, v *Vehicle, limit float64) ([]int, float64) {
	s.nearest = s.nearest[:0]
	best := limit
	for i, st := range stops {
		if !st.hasCoord || math.Abs(v.Latitude-st.lat)*metersPerDegreeLat > best {
			continue
		}
		if d := distanceMeters(v.Latitude, v.Longitude, st.lat, st.lon); d <= best {
			if d < best {
				s.nearest = s.nearest[:0]
				best = d
			}
			s.nearest = append(s.nearest, i)
		}
	}
	return s.nearest, best
}

// distanceMeters is an equirectangular approximation, which is close enough for snapping within a kilometre or two.
func distanceMeters(lat1, lon1, lat2, lon2 float64) float64 {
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
