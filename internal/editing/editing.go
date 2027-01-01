// Package editing holds the corrections a city's staff make to a feed in the panel, and builds the corrected
// file. The original file is never changed: corrections are stored apart and applied over it when built, so
// everything the agency sent that the panel does not model survives unchanged.
package editing

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/db"
	"github.com/austeralabs/transitloom/internal/platform/gtfs"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Migrations() db.Migrations { return db.Migrations{Module: "editing", Files: db.Sub(migrations)} }

var (
	// ErrUnknownFile means a file is not one the panel edits row by row.
	ErrUnknownFile = errors.New("this file cannot be edited in the panel")
	// ErrHasFile means a feed that already has a file was asked to start empty.
	ErrHasFile = errors.New("this data already has a file")
	// ErrNoDepartures means the trip to copy has no stop with a departure time.
	ErrNoDepartures = errors.New("the trip to copy has no departure times")
	// ErrInvalidAgency means an agency's website or time zone is missing or not allowed.
	ErrInvalidAgency = errors.New("the agency needs a website that starts with http or https, and a time zone such as Europe/Istanbul")
)

// The GTFS files the panel edits, by name.
const (
	FileAgency        = "agency.txt"
	FileStops         = "stops.txt"
	FileRoutes        = "routes.txt"
	FileCalendar      = "calendar.txt"
	FileCalendarDates = "calendar_dates.txt"
	FileTrips         = "trips.txt"
	FileStopTimes     = "stop_times.txt"
	FileShapes        = "shapes.txt"
)

// AddedPrefix starts the id of every row added in the panel, so it cannot clash with the file's own ids.
const AddedPrefix = "tl-"

// Flags live in the pseudo file repairsFile, which is not a GTFS file.
const (
	repairsFile               = "_repairs"
	unpublishedFlag           = "unpublished"
	removeBrokenFlag          = "remove_broken_trips"
	fixStopTimesFlag          = "fix_stop_times"
	removedTripPrefix         = "remove_trip:"
	removedCalendarDatePrefix = "remove_cal_date:"
	carRoutePrefix            = "car_route:"
	carsAllowedColumn         = "cars_allowed"
)

// Feeds is what the editor needs from the feeds module.
type Feeds interface {
	ByID(ctx context.Context, id string) (*feeds.Feed, error)
	UpstreamFile(ctx context.Context, feedID string) (path, source string, err error)
	CheckRecorded(ctx context.Context, feedID, path, recordedSource string) (*feeds.Check, error)
	Create(ctx context.Context, cityID, name string) (*feeds.Feed, error)
	Delete(ctx context.Context, feedID string) error
}

// Module reads, changes and builds feeds' corrections.
type Module struct {
	pool    *pgxpool.Pool
	catalog Feeds
	dir     string
	now     func() time.Time

	mu    sync.Mutex
	trips map[string]cachedTrips
}

func New(pool *pgxpool.Pool, feeds Feeds, cfg config.Config) *Module {
	return &Module{pool: pool, catalog: feeds, dir: cfg.FeedsDir(), trips: map[string]cachedTrips{}}
}

// NewID returns a row id for a row added in the panel.
func NewID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return AddedPrefix + hex.EncodeToString(b[:])
}

// StopTimeKey is the key of a stop time. The sequence is a number, so the last separator is unambiguous.
func StopTimeKey(tripID, sequence string) string { return tripID + "|" + sequence }

// CalendarDateKey is the key of a calendar_dates.txt exception row.
func CalendarDateKey(serviceID, date string) string { return serviceID + "|" + date }

// editable reports whether rows of the file can be stored and keyed by rowKey.
func editable(file string) bool {
	switch file {
	case FileAgency, FileStops, FileRoutes, FileCalendar, FileCalendarDates, FileTrips, FileStopTimes, FileShapes:
		return true
	}
	return false
}

var idColumns = map[string]string{FileStops: "stop_id", FileRoutes: "route_id", FileCalendar: "service_id", FileTrips: "trip_id"}

// rowKey is the id a row of the file is stored under.
func rowKey(file string, row map[string]string) string {
	switch file {
	case FileStopTimes:
		return StopTimeKey(row["trip_id"], row["stop_sequence"])
	case FileCalendarDates:
		return CalendarDateKey(row["service_id"], row["date"])
	case FileShapes:
		return row["shape_id"] + "|" + row["shape_pt_sequence"]
	case FileAgency:
		// agency_id is optional in a feed with one agency.
		return row["agency_id"]
	}
	return row[idColumns[file]]
}

// storedEdit is one row of the edits table, with its values as JSON text.
type storedEdit struct {
	File   string
	RowID  string
	Values string
}

type rowQueryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func queryStoredEdits(ctx context.Context, q rowQueryer, feedID, file string) ([]storedEdit, error) {
	rows, err := q.Query(ctx, `SELECT file, row_id, values::text FROM editing.edits
		WHERE feed_id = $1 AND ($2 = '' OR file = $2) ORDER BY file, row_id`, feedID, file)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[storedEdit])
}

// storedEdits returns a feed's edits of one file, or of every file when file is "".
func (m *Module) storedEdits(ctx context.Context, feedID, file string) ([]storedEdit, error) {
	return queryStoredEdits(ctx, m.pool, feedID, file)
}

func decodeValues(raw string) (map[string]string, error) {
	var values map[string]string
	err := json.Unmarshal([]byte(raw), &values)
	return values, err
}

// encodeValues writes a row's values; a nil map becomes an empty object, which merges as a no-op.
func encodeValues(values map[string]string) (string, error) {
	if values == nil {
		values = map[string]string{}
	}
	raw, err := json.Marshal(values)
	return string(raw), err
}

// Edits returns a file's corrected rows by row id: added rows and rows the panel changed.
func (m *Module) Edits(ctx context.Context, feedID, file string) (map[string]map[string]string, error) {
	stored, err := m.storedEdits(ctx, feedID, file)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]string, len(stored))
	for _, e := range stored {
		values, err := decodeValues(e.Values)
		if err != nil {
			return nil, err
		}
		out[e.RowID] = values
	}
	return out, nil
}

// CountEdits counts a feed's corrections, flags included, not the unpublished mark.
func (m *Module) CountEdits(ctx context.Context, feedID string) (int, error) {
	var n int
	err := m.pool.QueryRow(ctx, `SELECT count(*) FROM editing.edits
		WHERE feed_id = $1 AND NOT (file = $2 AND row_id = $3)`, feedID, repairsFile, unpublishedFlag).Scan(&n)
	return n, err
}

// UnpublishedFeeds returns the set of the given feeds that have changes riders do not see yet.
func (m *Module) UnpublishedFeeds(ctx context.Context, feedIDs []string) (map[string]bool, error) {
	revisions, err := m.DraftRevisions(ctx, feedIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(revisions))
	for id := range revisions {
		out[id] = true
	}
	return out, nil
}

// DraftRevisions identifies the pending edits at the start of a publish. Older markers contain {}.
func (m *Module) DraftRevisions(ctx context.Context, feedIDs []string) (map[string]string, error) {
	rows, err := m.pool.Query(ctx, `SELECT feed_id::text, values::text FROM editing.edits
		WHERE feed_id = ANY($1::uuid[]) AND file = $2 AND row_id = $3`, validIDs(feedIDs), repairsFile, unpublishedFlag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var id, revision string
		if err := rows.Scan(&id, &revision); err != nil {
			return nil, err
		}
		out[id] = revision
	}
	return out, rows.Err()
}

// MarkPublished leaves edits made while the engine was building pending for the next approval.
func (m *Module) MarkPublished(ctx context.Context, revisions map[string]string) error {
	if len(revisions) == 0 {
		return nil
	}
	_, err := m.pool.Exec(ctx, `DELETE FROM editing.edits e USING jsonb_each_text($1::jsonb) AS draft
		WHERE e.feed_id = draft.key::uuid AND e.file = $2 AND e.row_id = $3 AND e.values = draft.value::jsonb`,
		revisions, repairsFile, unpublishedFlag)
	return err
}

// validIDs keeps the ids that are UUIDs, lower-cased as PostgreSQL returns them.
func validIDs(feedIDs []string) []string {
	out := make([]string, 0, len(feedIDs))
	for _, id := range feedIDs {
		if ids.Valid(id) {
			out = append(out, ids.Normal(id))
		}
	}
	return out
}

// change runs fn in one transaction and drops the feed's cached trips. fn marks the feed unpublished itself.
func (m *Module) change(ctx context.Context, feedID string, fn func(pgx.Tx) error) error {
	defer m.forget(feedID)
	return pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		// Serialize edits per feed, including inserts where there is no calendar
		// row to lock yet. A recovery can then compare the draft before writing.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(lower($1), 0))`, feedID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func markUnpublished(ctx context.Context, tx pgx.Tx, feedID string) error {
	return replace(ctx, tx, feedID, repairsFile, unpublishedFlag, `{"revision":"`+ids.New()+`"}`)
}

// merge stores values over the row's stored values, column by column, as a correction is applied over the file.
func merge(ctx context.Context, tx pgx.Tx, feedID, file, rowID string, values map[string]string) error {
	raw, err := encodeValues(values)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO editing.edits (feed_id, file, row_id, values) VALUES ($1, $2, $3, $4::jsonb)
		ON CONFLICT (feed_id, file, row_id) DO UPDATE SET values = editing.edits.values || EXCLUDED.values`, feedID, file, rowID, raw)
	return err
}

// replace stores a row's values as given, dropping what was stored before.
func replace(ctx context.Context, tx pgx.Tx, feedID, file, rowID, raw string) error {
	_, err := tx.Exec(ctx, `INSERT INTO editing.edits (feed_id, file, row_id, values) VALUES ($1, $2, $3, $4::jsonb)
		ON CONFLICT (feed_id, file, row_id) DO UPDATE SET values = EXCLUDED.values`, feedID, file, rowID, raw)
	return err
}

func insertIfMissing(ctx context.Context, tx pgx.Tx, feedID, file, rowID, raw string) error {
	_, err := tx.Exec(ctx, `INSERT INTO editing.edits (feed_id, file, row_id, values) VALUES ($1, $2, $3, $4::jsonb)
		ON CONFLICT DO NOTHING`, feedID, file, rowID, raw)
	return err
}

// setFlagRow adds or removes a flag row in the pseudo file.
func setFlagRow(ctx context.Context, tx pgx.Tx, feedID, row string, on bool) error {
	if on {
		return insertIfMissing(ctx, tx, feedID, repairsFile, row, "{}")
	}
	_, err := tx.Exec(ctx, `DELETE FROM editing.edits WHERE feed_id = $1 AND file = $2 AND row_id = $3`, feedID, repairsFile, row)
	return err
}

func flagIsSet(ctx context.Context, m *Module, feedID, row string) (bool, error) {
	var found bool
	err := m.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM editing.edits WHERE feed_id = $1 AND file = $2 AND row_id = $3)`,
		feedID, repairsFile, row).Scan(&found)
	return found, err
}

// RemovesBrokenTrips reports whether the build leaves out trips with fewer than two known stops or without a known
// line or calendar, and stop times at stops missing from the file.
func (m *Module) RemovesBrokenTrips(ctx context.Context, feedID string) (bool, error) {
	return flagIsSet(ctx, m, feedID, removeBrokenFlag)
}

// SetRemoveBrokenTrips turns that on or off.
func (m *Module) SetRemoveBrokenTrips(ctx context.Context, feedID string, remove bool) error {
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := setFlagRow(ctx, tx, feedID, removeBrokenFlag, remove); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// FixesStopTimes reports whether the build moves backward stop times forward so that times never decrease.
func (m *Module) FixesStopTimes(ctx context.Context, feedID string) (bool, error) {
	return flagIsSet(ctx, m, feedID, fixStopTimesFlag)
}

// SetFixStopTimes turns that on or off.
func (m *Module) SetFixStopTimes(ctx context.Context, feedID string, fix bool) error {
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := setFlagRow(ctx, tx, feedID, fixStopTimesFlag, fix); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// removedTrips returns the ids of trips left out of the built file.
func (m *Module) removedTrips(ctx context.Context, feedID string) (map[string]bool, error) {
	rows, err := m.pool.Query(ctx, `SELECT row_id FROM editing.edits
		WHERE feed_id = $1 AND file = $2 AND starts_with(row_id, $3)`, feedID, repairsFile, removedTripPrefix)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(found))
	for _, row := range found {
		out[row[len(removedTripPrefix):]] = true
	}
	return out, nil
}

// SetTripRemoved leaves a trip out of the built file, or brings it back. For trips too broken to correct by hand.
// A trip from the file is only marked, so dropping the corrections brings it back; a trip added in the panel is deleted.
func (m *Module) SetTripRemoved(ctx context.Context, feedID, tripID string, removed bool) error {
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := setFlagRow(ctx, tx, feedID, removedTripPrefix+tripID, removed); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// removedCalendarDates returns the service_id|date keys left out of calendar_dates.txt.
func (m *Module) removedCalendarDates(ctx context.Context, feedID string) (map[string]bool, error) {
	rows, err := m.pool.Query(ctx, `SELECT row_id FROM editing.edits
		WHERE feed_id = $1 AND file = $2 AND starts_with(row_id, $3)`, feedID, repairsFile, removedCalendarDatePrefix)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(found))
	for _, row := range found {
		out[row[len(removedCalendarDatePrefix):]] = true
	}
	return out, nil
}

// SaveCalendarDate adds or updates a calendar_dates.txt exception and clears any removal flag for that key.
func (m *Module) SaveCalendarDate(ctx context.Context, feedID, serviceID, date, exceptionType string) error {
	key := CalendarDateKey(serviceID, date)
	values := map[string]string{"service_id": serviceID, "date": date, "exception_type": exceptionType}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := setFlagRow(ctx, tx, feedID, removedCalendarDatePrefix+key, false); err != nil {
			return err
		}
		if err := merge(ctx, tx, feedID, FileCalendarDates, key, values); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// RemoveCalendarDate deletes a panel-added exception and marks any upstream row for removal when built.
func (m *Module) RemoveCalendarDate(ctx context.Context, feedID, serviceID, date string) error {
	key := CalendarDateKey(serviceID, date)
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM editing.edits WHERE feed_id = $1 AND file = $2 AND row_id = $3`, feedID, FileCalendarDates, key); err != nil {
			return err
		}
		if err := setFlagRow(ctx, tx, feedID, removedCalendarDatePrefix+key, true); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

// CarRoutes returns the lines that carry cars: those the file says so of, as overruled in the panel.
func (m *Module) CarRoutes(ctx context.Context, feedID string) (map[string]bool, error) {
	out := map[string]bool{}
	path, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil {
		return nil, err
	}
	if path != "" {
		err := withZip(path, func(zr *zip.Reader) error {
			return gtfs.Rows(zr, FileTrips, func(trip map[string]string) error {
				if trip[carsAllowedColumn] == "1" {
					out[trip["route_id"]] = true
				}
				return nil
			})
		})
		if err != nil {
			return nil, err
		}
	}

	choices, err := m.carChoices(ctx, feedID)
	if err != nil {
		return nil, err
	}
	for route, carries := range choices {
		out[route] = carries == "1"
	}
	return out, nil
}

// carChoices returns the panel's answers per line: "1" carries cars, "2" does not.
func (m *Module) carChoices(ctx context.Context, feedID string) (map[string]string, error) {
	stored, err := m.storedEdits(ctx, feedID, repairsFile)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range stored {
		if strings.HasPrefix(e.RowID, carRoutePrefix) {
			choice, err := decodeChoice(e.Values)
			if err != nil {
				return nil, err
			}
			out[e.RowID[len(carRoutePrefix):]] = choice
		}
	}
	return out, nil
}

func decodeChoice(raw string) (string, error) {
	var choice string
	err := json.Unmarshal([]byte(raw), &choice)
	return choice, err
}

// SetCarriesCars records whether a line carries cars, overruling what the file says. Applied when building.
func (m *Module) SetCarriesCars(ctx context.Context, feedID, routeID string, carries bool) error {
	choice := "2"
	if carries {
		choice = "1"
	}
	raw, err := json.Marshal(choice)
	if err != nil {
		return err
	}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		if err := replace(ctx, tx, feedID, repairsFile, carRoutePrefix+routeID, string(raw)); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}
