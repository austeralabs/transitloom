package editing

import (
	"archive/zip"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/transitloom/transitloom/internal/platform/gtfs"
)

// TripSummary describes a trip for the trip list, with its problems counted.
type TripSummary struct {
	ID        string
	RouteID   string
	Headsign  *string
	ServiceID string
	StopCount int
	// FirstDeparture and LastArrival are TripTimeEmpty when the trip has no timed stop.
	FirstDeparture int
	LastArrival    int
	ProblemCount   int
	Edited         bool
	Removed        bool
	// Pattern is the trip's stops in order. Trips with the same stops share one slice, which callers must not change.
	Pattern []string
}

// TripStopTime is one stop of a trip, with its times as GTFS text.
type TripStopTime struct {
	Sequence  string
	StopID    string
	StopName  string
	Arrival   string
	Departure string
	Edited    bool
}

// TripDetail is a trip with its stop times in stop order and corrections applied.
type TripDetail struct {
	ID        string
	RouteID   string
	Headsign  *string
	ServiceID string
	StopTimes []TripStopTime
	Removed   bool
}

// cachedTrips is a feed's trip summaries, kept for the upstream file they were read from.
type cachedTrips struct {
	path  string
	trips []TripSummary
}

func (m *Module) cachedTripSummaries(feedID, path string) ([]TripSummary, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.trips[feedID]
	if !ok || c.path != path {
		return nil, false
	}
	return c.trips, true
}

// forget drops a feed's cached trips after a change; the cache is per process, so it is only as fresh as this one.
// shortcut: several API instances each keep their own cache, so a change refreshes only the instance that made it.
func (m *Module) forget(feedID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.trips, feedID)
}

// stopRow is a stop time read from the file or from an edit, with its times in seconds.
type stopRow struct {
	sequence  int
	arrival   int
	departure int
	stopID    string
}

func headsignOf(trip map[string]string) *string {
	if h, ok := trip["trip_headsign"]; ok {
		return &h
	}
	return nil
}

// TripSummaries returns every trip with its stops, times and problems. Reading a big feed takes seconds, so the result
// is kept until the feed's file or its corrections change. The slice is shared: callers must not change it.
func (m *Module) TripSummaries(ctx context.Context, feedID string) ([]TripSummary, error) {
	path, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil || path == "" {
		return nil, err
	}
	if trips, ok := m.cachedTripSummaries(feedID, path); ok {
		return trips, nil
	}

	removed, err := m.removedTrips(ctx, feedID)
	if err != nil {
		return nil, err
	}
	fixStopTimes, err := m.FixesStopTimes(ctx, feedID)
	if err != nil {
		return nil, err
	}
	stopEdits, err := m.Edits(ctx, feedID, FileStopTimes)
	if err != nil {
		return nil, err
	}
	editedTrips := make(map[string]bool, len(stopEdits))
	for key := range stopEdits {
		editedTrips[tripOfStopTime(key)] = true
	}
	addedTrips, err := m.Edits(ctx, feedID, FileTrips)
	if err != nil {
		return nil, err
	}

	var trips []TripSummary
	err = withZip(path, func(zr *zip.Reader) error {
		byTrip, err := stopRowsByTrip(zr, stopEdits)
		if err != nil {
			return err
		}
		patterns := map[string][]string{}
		summarize := func(id string, trip map[string]string) {
			rows := byTrip[id]
			slices.SortStableFunc(rows, func(a, b stopRow) int { return a.sequence - b.sequence })
			raw := make([]TimePair, len(rows))
			stops := make([]string, len(rows))
			for i, r := range rows {
				raw[i] = TimePair{Arrival: r.arrival, Departure: r.departure}
				stops[i] = r.stopID
			}
			effective := raw
			if fixStopTimes && len(raw) > 0 {
				effective = RepairTripTimes(raw)
			}
			var timed []TimePair
			for _, t := range effective {
				if t.Departure >= 0 || t.Arrival >= 0 {
					timed = append(timed, t)
				}
			}

			key := strings.Join(stops, "\n")
			pattern, ok := patterns[key]
			if !ok {
				pattern = stops
				patterns[key] = pattern
			}

			summary := TripSummary{
				ID:             id,
				RouteID:        trip["route_id"],
				Headsign:       headsignOf(trip),
				ServiceID:      trip["service_id"],
				StopCount:      len(rows),
				FirstDeparture: TripTimeEmpty,
				LastArrival:    TripTimeEmpty,
				Edited:         editedTrips[id] || (fixStopTimes && !slices.Equal(effective, raw)),
				Removed:        removed[id],
				Pattern:        pattern,
			}
			if len(timed) > 0 {
				summary.FirstDeparture = timed[0].Departure
				summary.LastArrival = timed[len(timed)-1].Arrival
			}
			// A removed trip will not be published, so its problems no longer need attention.
			if !removed[id] {
				summary.ProblemCount = len(TripTimeProblems(effective))
			}
			trips = append(trips, summary)
		}

		if err := gtfs.Rows(zr, FileTrips, func(trip map[string]string) error {
			summarize(trip["trip_id"], trip)
			return nil
		}); err != nil {
			return err
		}
		// Trips added in the panel have no rows in the file's trips.txt, only edits.
		for _, id := range slices.Sorted(maps.Keys(addedTrips)) {
			summarize(id, addedTrips[id])
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m.storeTripSummaries(feedID, path, trips)
	return trips, nil
}

func (m *Module) storeTripSummaries(feedID, path string, trips []TripSummary) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trips[feedID] = cachedTrips{path: path, trips: trips}
}

// stopRowsByTrip reads every stop time of the file with its corrections, then the stop times of trips added in
// the panel, which exist only as edits. An edit of a stop time in the file replaces its times.
func stopRowsByTrip(zr *zip.Reader, edits map[string]map[string]string) (map[string][]stopRow, error) {
	byTrip := map[string][]stopRow{}
	seen := map[string]bool{}
	var cols []int
	err := scanRecords(zr, FileStopTimes, func(header []string) error {
		var err error
		cols, err = columnIndexes(FileStopTimes, header, "trip_id", "stop_sequence", "arrival_time", "departure_time", "stop_id")
		return err
	}, func(rec []string) error {
		if len(rec) <= slices.Max(cols) {
			return nil
		}
		trip, sequence := rec[cols[0]], rec[cols[1]]
		arrival, departure := rec[cols[2]], rec[cols[3]]
		key := StopTimeKey(trip, sequence)
		if values, ok := edits[key]; ok {
			seen[key] = true
			arrival = valueOr(values, "arrival_time", arrival)
			departure = valueOr(values, "departure_time", departure)
		}
		byTrip[trip] = append(byTrip[trip], stopRow{
			sequence:  atoiOr0(sequence),
			arrival:   ParseTripTime(arrival),
			departure: ParseTripTime(departure),
			stopID:    rec[cols[4]],
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(edits)) {
		if seen[key] {
			continue
		}
		values := edits[key]
		trip := values["trip_id"]
		byTrip[trip] = append(byTrip[trip], stopRow{
			sequence:  atoiOr0(values["stop_sequence"]),
			arrival:   ParseTripTime(values["arrival_time"]),
			departure: ParseTripTime(values["departure_time"]),
			stopID:    values["stop_id"],
		})
	}
	return byTrip, nil
}

func valueOr(values map[string]string, column, fallback string) string {
	if v, ok := values[column]; ok {
		return v
	}
	return fallback
}

// Trip returns a trip with its stop times in stop order and corrections applied, or nil if the trip does not exist.
func (m *Module) Trip(ctx context.Context, feedID, tripID string) (*TripDetail, error) {
	path, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil || path == "" {
		return nil, err
	}
	stopEdits, err := m.Edits(ctx, feedID, FileStopTimes)
	if err != nil {
		return nil, err
	}
	stopNameEdits, err := m.Edits(ctx, feedID, FileStops)
	if err != nil {
		return nil, err
	}
	addedTrips, err := m.Edits(ctx, feedID, FileTrips)
	if err != nil {
		return nil, err
	}
	removed, err := m.removedTrips(ctx, feedID)
	if err != nil {
		return nil, err
	}
	fixStopTimes, err := m.FixesStopTimes(ctx, feedID)
	if err != nil {
		return nil, err
	}

	var detail *TripDetail
	err = withZip(path, func(zr *zip.Reader) error {
		trip, added := addedTrips[tripID]
		if !added {
			err := gtfs.Rows(zr, FileTrips, func(row map[string]string) error {
				if row["trip_id"] != tripID {
					return nil
				}
				trip = row
				return gtfs.ErrStop
			})
			if err != nil || trip == nil {
				return err
			}
		}
		if trip == nil {
			return nil
		}

		names := map[string]string{}
		stops, err := fileRows(zr, FileStops, stopNameEdits)
		if err != nil {
			return err
		}
		for _, s := range stops {
			names[s.Values["stop_id"]] = s.Values["stop_name"]
		}

		times, err := tripStopTimes(zr, tripID, added, stopEdits, names)
		if err != nil {
			return err
		}
		slices.SortStableFunc(times, func(a, b TripStopTime) int { return atoiOr0(a.Sequence) - atoiOr0(b.Sequence) })
		if fixStopTimes {
			times = repairTripStopTimes(times)
		}

		detail = &TripDetail{
			ID:        tripID,
			RouteID:   trip["route_id"],
			Headsign:  headsignOf(trip),
			ServiceID: trip["service_id"],
			StopTimes: times,
			Removed:   removed[tripID],
		}
		return nil
	})
	return detail, err
}

// tripStopTimes returns a trip's stop times with corrections applied. A trip added in the panel has no rows in
// the file, so only its edits are read.
func tripStopTimes(zr *zip.Reader, tripID string, added bool, edits map[string]map[string]string, names map[string]string) ([]TripStopTime, error) {
	var out []TripStopTime
	add := func(sequence, stopID, arrival, departure string) {
		key := StopTimeKey(tripID, sequence)
		values, edited := edits[key]
		if edited {
			arrival = valueOr(values, "arrival_time", arrival)
			departure = valueOr(values, "departure_time", departure)
		}
		out = append(out, TripStopTime{
			Sequence:  sequence,
			StopID:    stopID,
			StopName:  names[stopID],
			Arrival:   arrival,
			Departure: departure,
			Edited:    edited,
		})
	}

	if added {
		for _, key := range slices.Sorted(maps.Keys(edits)) {
			values := edits[key]
			if values["trip_id"] == tripID {
				add(values["stop_sequence"], values["stop_id"], values["arrival_time"], values["departure_time"])
			}
		}
		return out, nil
	}
	var cols []int
	err := scanRecords(zr, FileStopTimes, func(header []string) error {
		var err error
		cols, err = columnIndexes(FileStopTimes, header, "trip_id", "stop_sequence", "stop_id", "arrival_time", "departure_time")
		return err
	}, func(rec []string) error {
		if len(rec) <= slices.Max(cols) || rec[cols[0]] != tripID {
			return nil
		}
		add(rec[cols[1]], rec[cols[2]], rec[cols[3]], rec[cols[4]])
		return nil
	})
	return out, err
}

// repairTripStopTimes applies the fixed times of a trip's stops, marking the stops it changed as edited.
func repairTripStopTimes(times []TripStopTime) []TripStopTime {
	ordered := make([]SequencedTime, len(times))
	for i, t := range times {
		ordered[i] = SequencedTime{Sequence: t.Sequence, Arrival: t.Arrival, Departure: t.Departure}
	}
	fixes := RepairTripTimeOrder(ordered)
	for i, t := range times {
		if fixed, ok := fixes[t.Sequence]; ok {
			times[i].Arrival, times[i].Departure, times[i].Edited = fixed.Arrival, fixed.Departure, true
		}
	}
	return times
}
