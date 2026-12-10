// Package feeds owns a city's GTFS feeds: the files they were built from, the checks each file passed or
// failed, the live-data address and vehicle key of each feed, and the service alerts shown in GTFS-Realtime.
//
// A feed's file is downloaded or read, validated by the GTFS validator script, and stored under the feeds
// directory. Only a file that passed is published; rejected ones are kept so the panel can correct them.
package feeds

import (
	"context"
	"embed"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/db"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Migrations() db.Migrations { return db.Migrations{Module: "feeds", Files: db.Sub(migrations)} }

var (
	ErrNotFound     = errors.New("feed not found")
	ErrNameTaken    = errors.New("a feed with this name already exists in the city")
	ErrNameRequired = errors.New("a feed needs a name")
	// ErrRealtimeURL means a live-data address is not a public http(s) address.
	ErrRealtimeURL = errors.New("the address must start with http or https, contain no spaces or user details, stay within 2000 characters and point to a public server")
	// ErrInvalidAlert means an alert's title, description, effect or end time is not allowed.
	ErrInvalidAlert = errors.New("enter an alert title (at most 200 characters), an optional description (at most 1000 characters), a valid effect and an end time in the future")
)

// Module reads and writes feeds. Files are stored under the config's feeds directory.
type Module struct {
	pool             *pgxpool.Pool
	dir              string
	validator        string
	client           *http.Client
	maxDownload      int64
	maxUncompressed  int64
	validatorTimeout time.Duration
}

func New(pool *pgxpool.Pool, cfg config.Config) *Module {
	return &Module{
		pool:      pool,
		dir:       cfg.FeedsDir(),
		validator: cfg.ValidatorScript,
		// Every connection, redirects and later refreshes included, may reach only public addresses: a feed address
		// is given in the panel, and must not make this server request its own network.
		client:           &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{DialContext: PublicOnlyDialer.DialContext}},
		maxDownload:      500_000_000,
		maxUncompressed:  5_000_000_000,
		validatorTimeout: 10 * time.Minute,
	}
}

// Feed is one GTFS source of a city. Its checks are read with Latest and History.
type Feed struct {
	ID                   string
	CityID               string
	Name                 string
	RealtimeURL          *string
	CorrectionsDroppedAt *time.Time
	CreatedAt            time.Time
}

const feedColumns = `id, city_id, name, realtime_url, corrections_dropped_at, created_at`

func scanFeed(row pgx.Row) (*Feed, error) {
	var f Feed
	err := row.Scan(&f.ID, &f.CityID, &f.Name, &f.RealtimeURL, &f.CorrectionsDroppedAt, &f.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &f, err
}

func (m *Module) one(ctx context.Context, where string, args ...any) (*Feed, error) {
	return scanFeed(m.pool.QueryRow(ctx, `SELECT `+feedColumns+` FROM feeds.feeds WHERE `+where, args...))
}

// exec runs an update that must change a row, and reports ErrNotFound when none matched.
func (m *Module) exec(ctx context.Context, sql string, args ...any) error {
	tag, err := m.pool.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Create adds a feed to a city. Its files are added later with Check.
func (m *Module) Create(ctx context.Context, cityID, name string) (*Feed, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrNameRequired
	}
	id := ids.New()
	_, err := m.pool.Exec(ctx, `INSERT INTO feeds.feeds (id, city_id, name) VALUES ($1, $2, $3)`, id, cityID, name)
	if unique(err) {
		return nil, ErrNameTaken
	}
	if err != nil {
		return nil, err
	}
	return m.ByID(ctx, id)
}

// Delete removes a feed with its checks and alerts. The panel uses it when a new feed's first file could not be read.
func (m *Module) Delete(ctx context.Context, feedID string) error {
	return m.exec(ctx, `DELETE FROM feeds.feeds WHERE id = $1`, feedID)
}

func (m *Module) ByID(ctx context.Context, id string) (*Feed, error) {
	if !ids.Valid(id) {
		return nil, ErrNotFound
	}
	return m.one(ctx, `id = $1`, id)
}

func (m *Module) ByName(ctx context.Context, cityID, name string) (*Feed, error) {
	return m.one(ctx, `city_id = $1 AND name = $2`, cityID, name)
}

// ByCity lists a city's feeds by name.
func (m *Module) ByCity(ctx context.Context, cityID string) ([]*Feed, error) {
	rows, err := m.pool.Query(ctx, `SELECT `+feedColumns+` FROM feeds.feeds WHERE city_id = $1 ORDER BY name`, cityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Feed
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Names returns the names of the feeds with the given ids, sorted; ids that do not exist are left out.
func (m *Module) Names(ctx context.Context, feedIDs []string) ([]string, error) {
	rows, err := m.pool.Query(ctx, `SELECT name FROM feeds.feeds WHERE id = ANY($1::uuid[]) ORDER BY name`, feedIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// SetRealtimeURL stores the feed's live-data address, or clears it with nil. An address must pass
// IsAcceptableRealtimeURL and must not resolve to a private address.
func (m *Module) SetRealtimeURL(ctx context.Context, feedID string, url *string) error {
	if url != nil && (!IsAcceptableRealtimeURL(*url) || ResolvesToNonPublic(ctx, *url)) {
		return ErrRealtimeURL
	}
	return m.exec(ctx, `UPDATE feeds.feeds SET realtime_url = $2 WHERE id = $1`, feedID, url)
}

// MarkCorrectionsDropped records that the panel's corrections were undone, so panel files built before now are no longer published.
func (m *Module) MarkCorrectionsDropped(ctx context.Context, feedID string) error {
	return m.exec(ctx, `UPDATE feeds.feeds SET corrections_dropped_at = now() WHERE id = $1`, feedID)
}

// CreateVehicleKey makes a new key for the feed's vehicle devices and returns it once; only its hash is stored,
// and a new key replaces the old one at once.
func (m *Module) CreateVehicleKey(ctx context.Context, feedID string) (string, error) {
	key := cities.GenerateKey()
	if err := m.exec(ctx, `UPDATE feeds.feeds SET vehicle_key_hash = $2 WHERE id = $1`, feedID, cities.HashKey(key)); err != nil {
		return "", err
	}
	return key, nil
}

// FeedForVehicleKey returns the feed only when key is its current vehicle key; otherwise ErrNotFound.
func (m *Module) FeedForVehicleKey(ctx context.Context, feedID, key string) (*Feed, error) {
	if !ids.Valid(feedID) {
		return nil, ErrNotFound
	}
	return m.one(ctx, `id = $1 AND vehicle_key_hash = $2`, feedID, cities.HashKey(key))
}

// HasVehicleKey reports whether the feed has a vehicle key the panel can show as set.
func (m *Module) HasVehicleKey(ctx context.Context, feedID string) (bool, error) {
	var has bool
	err := m.pool.QueryRow(ctx, `SELECT vehicle_key_hash IS NOT NULL FROM feeds.feeds WHERE id = $1`, feedID).Scan(&has)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	return has, err
}

func unique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
