package editing

import (
	"archive/zip"
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/austeralabs/transitloom/internal/platform/gtfs"
)

// Row is one row of a feed file with its corrections applied. Edited says the panel changed or added it.
type Row struct {
	Values map[string]string
	Edited bool
}

// FileRow is a row to store in a file, for ReplaceTrips.
type FileRow struct {
	File   string
	Values map[string]string
}

// TripStopInput is a stop of a trip to add, with its times as GTFS text.
type TripStopInput struct {
	StopID    string
	Arrival   string
	Departure string
}

// GeneratedStop is a stop of a trip to add, with its times in seconds since the start of the service day.
type GeneratedStop struct {
	StopID    string
	Arrival   int
	Departure int
}

// GeneratedTrip is a trip to add: all its columns but its id, and its stops in order.
type GeneratedTrip struct {
	Columns map[string]string
	Stops   []GeneratedStop
}

// StopTimeChange is a new arrival and departure of one stop of a trip, by its stop_sequence.
type StopTimeChange struct {
	Sequence  string
	Arrival   string
	Departure string
}

// LatLon is a point of a line's path.
type LatLon struct {
	Latitude, Longitude float64
}

// ErrTripNotFound means a trip the panel was asked to copy is not in the feed.
var ErrTripNotFound = errors.New("the trip does not exist")

// Agency returns the feed's first agency with its corrections, or nil when the feed has none.
func (m *Module) Agency(ctx context.Context, feedID string) (map[string]string, error) {
	rows, err := m.Rows(ctx, feedID, FileAgency)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0].Values, nil
}

// Rows returns a file's rows with corrections applied, and which were corrected. Empty if the feed has no file yet.
func (m *Module) Rows(ctx context.Context, feedID, file string) ([]Row, error) {
	path, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil || path == "" {
		return nil, err
	}
	edits, err := m.Edits(ctx, feedID, file)
	if err != nil {
		return nil, err
	}
	var rows []Row
	err = withZip(path, func(zr *zip.Reader) error {
		rows, err = fileRows(zr, file, edits)
		return err
	})
	return rows, err
}

// Save stores the values of a row under rowID, merged over what the panel stored for it before.
func (m *Module) Save(ctx context.Context, feedID, file, rowID string, values map[string]string) error {
	if !editable(file) {
		return ErrUnknownFile
	}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := merge(ctx, tx, feedID, file, rowID, values); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// AddRow adds a row that is not in the original file. values holds all its columns, its id included.
func (m *Module) AddRow(ctx context.Context, feedID, file string, values map[string]string) error {
	if !editable(file) {
		return ErrUnknownFile
	}
	return m.Save(ctx, feedID, file, rowKey(file, values), values)
}

// AddRows adds many new rows at once, all or none. The caller has made sure their ids are free.
func (m *Module) AddRows(ctx context.Context, feedID, file string, rows []map[string]string) error {
	if !editable(file) {
		return ErrUnknownFile
	}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := replaceRows(ctx, tx, feedID, file, rows); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// replaceRows stores each row of one file under its key, replacing what was stored there.
func replaceRows(ctx context.Context, tx pgx.Tx, feedID, file string, rows []map[string]string) error {
	for _, row := range rows {
		raw, err := encodeValues(row)
		if err != nil {
			return err
		}
		if err := replace(ctx, tx, feedID, file, rowKey(file, row), raw); err != nil {
			return err
		}
	}
	return nil
}

// SaveShape stores a line's path and points its trips at it, replacing what an earlier draw stored under the same id.
func (m *Module) SaveShape(ctx context.Context, feedID, shapeID string, points []LatLon, tripIDs []string) error {
	rows := make([]map[string]string, len(points))
	for i, point := range points {
		rows[i] = map[string]string{
			"shape_id":          shapeID,
			"shape_pt_lat":      formatCoordinate(point.Latitude),
			"shape_pt_lon":      formatCoordinate(point.Longitude),
			"shape_pt_sequence": strconv.Itoa(i + 1),
		}
	}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM editing.edits WHERE feed_id = $1 AND file = $2 AND starts_with(row_id, $3)`,
			feedID, FileShapes, shapeID+"|"); err != nil {
			return err
		}
		if err := replaceRows(ctx, tx, feedID, FileShapes, rows); err != nil {
			return err
		}
		for _, tripID := range tripIDs {
			if err := merge(ctx, tx, feedID, FileTrips, tripID, map[string]string{"shape_id": shapeID}); err != nil {
				return err
			}
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// AddTrip adds a trip with its stop times in one step, numbering stops from 1, and returns its id.
func (m *Module) AddTrip(ctx context.Context, feedID, routeID, serviceID, headsign string, stops []TripStopInput) (string, error) {
	tripID := NewID()
	trip := map[string]string{"trip_id": tripID, "route_id": routeID, "service_id": serviceID}
	if h := strings.TrimSpace(headsign); h != "" {
		trip["trip_headsign"] = h
	}
	err := m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := merge(ctx, tx, feedID, FileTrips, tripID, trip); err != nil {
			return err
		}
		for i, stop := range stops {
			sequence := strconv.Itoa(i + 1)
			if err := merge(ctx, tx, feedID, FileStopTimes, StopTimeKey(tripID, sequence), map[string]string{
				"trip_id":        tripID,
				"stop_sequence":  sequence,
				"stop_id":        stop.StopID,
				"arrival_time":   stop.Arrival,
				"departure_time": stop.Departure,
			}); err != nil {
				return err
			}
		}
		return markUnpublished(ctx, tx, feedID)
	})
	return tripID, err
}

// SaveStopTimes changes the times of some stops of a trip.
func (m *Module) SaveStopTimes(ctx context.Context, feedID, tripID string, changes []StopTimeChange) error {
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		for _, c := range changes {
			if err := merge(ctx, tx, feedID, FileStopTimes, StopTimeKey(tripID, c.Sequence), map[string]string{
				"arrival_time":   c.Arrival,
				"departure_time": c.Departure,
			}); err != nil {
				return err
			}
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// RemoveAddedRow deletes a row added in the panel. A row from the file has nothing to delete, so it is left alone.
func (m *Module) RemoveAddedRow(ctx context.Context, feedID, file, rowID string) error {
	if !strings.HasPrefix(rowID, AddedPrefix) {
		return nil
	}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM editing.edits WHERE feed_id = $1 AND file = $2 AND row_id = $3`, feedID, file, rowID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// TripColumns returns every trip's columns with corrections applied, keyed by trip id.
func (m *Module) TripColumns(ctx context.Context, feedID string) (map[string]map[string]string, error) {
	rows, err := m.Rows(ctx, feedID, FileTrips)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]string, len(rows))
	for _, row := range rows {
		out[row.Values["trip_id"]] = row.Values
	}
	return out, nil
}

// Copies makes trips like the template, moved to start at each departure (seconds since the start of the service day).
func (m *Module) Copies(ctx context.Context, feedID, templateTripID string, departures []int, serviceID string) ([]GeneratedTrip, error) {
	if len(departures) == 0 {
		return nil, nil
	}
	template, err := m.Trip(ctx, feedID, templateTripID)
	if err != nil {
		return nil, err
	}
	if template == nil {
		return nil, ErrTripNotFound
	}
	columns, err := m.TripColumns(ctx, feedID)
	if err != nil {
		return nil, err
	}
	source, ok := columns[templateTripID]
	if !ok {
		return nil, ErrTripNotFound
	}
	// A block joins specific vehicles' trips, which a new trip is not part of.
	shared := maps.Clone(source)
	shared["service_id"] = serviceID
	delete(shared, "block_id")

	type pair struct{ arrival, departure int }
	times := make([]pair, len(template.StopTimes))
	start := -1
	for i, stop := range template.StopTimes {
		times[i] = pair{ParseTripTime(stop.Arrival), ParseTripTime(stop.Departure)}
		if start < 0 && times[i].departure >= 0 {
			start = times[i].departure
		}
	}
	if start < 0 {
		return nil, ErrNoDepartures
	}

	out := make([]GeneratedTrip, len(departures))
	for d, departure := range departures {
		stops := make([]GeneratedStop, len(times))
		for i, t := range times {
			stops[i] = GeneratedStop{StopID: template.StopTimes[i].StopID, Arrival: shift(t.arrival, start, departure), Departure: shift(t.departure, start, departure)}
		}
		out[d] = GeneratedTrip{Columns: maps.Clone(shared), Stops: stops}
	}
	return out, nil
}

// shift moves a time of the template to the new departure; a time the template lacks stays empty.
func shift(t, start, departure int) int {
	if t < 0 {
		return TripTimeEmpty
	}
	return t - start + departure
}

// ReplaceTrips takes trips out and puts new ones in, in one step. A trip from the file is only marked as left out,
// so dropping the corrections brings it back; a trip added in the panel is deleted, or repeated changes would pile up.
func (m *Module) ReplaceTrips(ctx context.Context, feedID string, removed []TripSummary, created []GeneratedTrip, rows []FileRow) error {
	for _, row := range rows {
		if !editable(row.File) {
			return ErrUnknownFile
		}
	}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if len(removed) > 0 {
			if err := removeTrips(ctx, tx, feedID, removed); err != nil {
				return err
			}
		}
		for _, row := range rows {
			raw, err := encodeValues(row.Values)
			if err != nil {
				return err
			}
			if err := replace(ctx, tx, feedID, row.File, rowKey(row.File, row.Values), raw); err != nil {
				return err
			}
		}
		for _, trip := range created {
			tripID := NewID()
			columns := maps.Clone(trip.Columns)
			columns["trip_id"] = tripID
			if err := merge(ctx, tx, feedID, FileTrips, tripID, columns); err != nil {
				return err
			}
			for i, stop := range trip.Stops {
				sequence := strconv.Itoa(i + 1)
				if err := merge(ctx, tx, feedID, FileStopTimes, StopTimeKey(tripID, sequence), map[string]string{
					"trip_id":        tripID,
					"stop_sequence":  sequence,
					"stop_id":        stop.StopID,
					"arrival_time":   FormatTripTime(stop.Arrival),
					"departure_time": FormatTripTime(stop.Departure),
				}); err != nil {
					return err
				}
			}
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// removeTrips deletes the edits of trips added in the panel and marks trips of the file as left out.
func removeTrips(ctx context.Context, tx pgx.Tx, feedID string, removed []TripSummary) error {
	ids := make([]string, len(removed))
	for i, trip := range removed {
		ids[i] = trip.ID
	}
	deleted, err := tx.Query(ctx, `DELETE FROM editing.edits
		WHERE feed_id = $1 AND file = $2 AND row_id = ANY($3) RETURNING row_id`, feedID, FileTrips, ids)
	if err != nil {
		return err
	}
	addedIDs, err := pgx.CollectRows(deleted, pgx.RowTo[string])
	if err != nil {
		return err
	}
	added := make(map[string]bool, len(addedIDs))
	for _, id := range addedIDs {
		added[id] = true
	}
	for _, id := range ids {
		if added[id] {
			continue
		}
		if err := insertIfMissing(ctx, tx, feedID, repairsFile, removedTripPrefix+id, "{}"); err != nil {
			return err
		}
	}

	storedStopTimes, err := tx.Query(ctx, `SELECT row_id FROM editing.edits WHERE feed_id = $1 AND file = $2`, feedID, FileStopTimes)
	if err != nil {
		return err
	}
	stopTimes, err := pgx.CollectRows(storedStopTimes, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var gone []string
	for _, key := range stopTimes {
		if added[tripOfStopTime(key)] {
			gone = append(gone, key)
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM editing.edits WHERE feed_id = $1 AND file = $2 AND row_id = ANY($3)`, feedID, FileStopTimes, gone)
	return err
}

// tripOfStopTime is the trip part of a stop time key: the sequence is a number, so the last separator is the one.
func tripOfStopTime(key string) string {
	return key[:strings.LastIndexByte(key, '|')]
}

// ServiceIDs returns the service ids from both files that can define them.
func (m *Module) ServiceIDs(ctx context.Context, feedID string) (map[string]bool, error) {
	rows, err := m.Rows(ctx, feedID, FileCalendar)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		out[row.Values["service_id"]] = true
	}
	path, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil || path == "" {
		return out, err
	}
	err = withZip(path, func(zr *zip.Reader) error {
		return gtfs.Rows(zr, "calendar_dates.txt", func(row map[string]string) error {
			out[row["service_id"]] = true
			return nil
		})
	})
	return out, err
}

// FirstAgencyID returns the feed's first agency id as the file gives it, for a new line when the feed names agencies.
func (m *Module) FirstAgencyID(ctx context.Context, feedID string) (string, error) {
	path, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil || path == "" {
		return "", err
	}
	var id string
	err = withZip(path, func(zr *zip.Reader) error {
		return gtfs.Rows(zr, FileAgency, func(row map[string]string) error {
			if id == "" {
				id = row["agency_id"]
			}
			if id != "" {
				return gtfs.ErrStop
			}
			return nil
		})
	})
	return id, err
}

// DeleteAll drops every correction. What riders see still has them until the next publish, so a feed that had any
// is left marked as waiting to be published.
func (m *Module) DeleteAll(ctx context.Context, feedID string) error {
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM editing.edits WHERE feed_id = $1 AND NOT (file = $2 AND row_id = $3)`,
			feedID, repairsFile, unpublishedFlag)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}
