// Package publishing builds a city's engine from its feeds, their corrections and its map, checks that the new
// engine answers real trips, and only then switches the city to it. Every build is kept as a release, so a
// rollback can return to the last good data, and a nightly refresh republishes what a source changed.
package publishing

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/engine"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/db"
	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/platform/process"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Migrations() db.Migrations {
	return db.Migrations{Module: "publishing", Files: db.Sub(migrations)}
}

// Release statuses. Only one release per city is active.
const (
	StatusPublishing = "publishing"
	StatusActive     = "active"
	StatusSuperseded = "superseded"
	StatusFailed     = "failed"
	StatusRolledBack = "rolled_back"
)

// Why a release failed. A smoke test names the feed too: "smoke_test_failed:<feed>".
const (
	errNoPublishableFeeds      = "no_publishable_feeds"
	errMapNotFound             = "map_not_found"
	errImportFailed            = "import_failed"
	errEngineStartFailed       = "engine_start_failed"
	errEngineNotReady          = "engine_not_ready"
	errSmokeTestFailed         = "smoke_test_failed"
	errRoutingCorridorsLost    = "routing_corridors_lost"
	errRoutingComparisonFailed = "routing_comparison_failed"
	errInterrupted             = "interrupted"
	errNoPreviousRelease       = "no_previous_release"
	errPreviousFilesMissing    = "previous_files_missing"
	// errUnexpected stands for a failure with no code of its own; the cause is logged.
	errUnexpected = "unexpected_error"
)

// ErrPublishInProgress means another publish of the city holds its lock.
var ErrPublishInProgress = errors.New("another publish is already running for this city")

var errNoActiveRelease = errors.New("the city has no active release")

// Cities is what publishing needs of the cities module.
type Cities interface {
	ByID(ctx context.Context, id string) (*cities.City, error)
	SetEngine(ctx context.Context, id, engineURL string, published []cities.Mode, carRoutes, approximateRoutes []string) error
}

// Feeds is what publishing needs of the feeds module.
type Feeds interface {
	ByCity(ctx context.Context, cityID string) ([]*feeds.Feed, error)
	Publishable(ctx context.Context, cityID string, day time.Time) (feeds.Selection, error)
	Versions(ctx context.Context, cityID string, versions []feeds.Version) ([]feeds.PublishableFeed, bool, error)
	Sources(ctx context.Context, cityID string) ([]feeds.FeedSource, error)
	Check(ctx context.Context, feedID, source string) (*feeds.Check, error)
	CheckRecorded(ctx context.Context, feedID, path, recordedSource string) (*feeds.Check, error)
	Latest(ctx context.Context, feedID string) (*feeds.Check, error)
}

// Editor is what publishing needs of the editing module. Build gives "" when the feed has no file to build from.
type Editor interface {
	Build(ctx context.Context, feedID string) (path string, err error)
	CountEdits(ctx context.Context, feedID string) (int, error)
	DraftRevisions(ctx context.Context, feedIDs []string) (map[string]string, error)
	MarkPublished(ctx context.Context, revisions map[string]string) error
}

// Audit records who changed what; publishing calls it for the publish and rollback actions of the panel.
type Audit interface {
	Record(ctx context.Context, cityID, actor string, feedID *string, action, subject string, details any) error
}

// ReleaseFeed is one feed file of a release.
type ReleaseFeed struct {
	Name   string `json:"name"`
	Sha256 string `json:"sha256"`
}

// RoutingImpact compares sample trips on the previous engine and the new one.
type RoutingImpact struct {
	SampledCorridors int `json:"sampledCorridors"`
	LostCorridors    int `json:"lostCorridors"`
	SlowerCorridors  int `json:"slowerCorridors"`
	MaxAddedMinutes  int `json:"maxAddedMinutes"`
}

// Release is one engine build of a city.
type Release struct {
	ID         string
	CityID     string
	CreatedAt  time.Time
	EngineName string
	EngineURL  string
	// MapPath is the map the release was built from; scheduled refreshes reuse it.
	MapPath       string
	Status        string
	Error         string
	Pinned        bool
	ExcludedFeeds []string
	Feeds         []ReleaseFeed
	// Impact is measured right before the switch, against the previous engine.
	Impact *RoutingImpact
}

// Module builds, switches and rolls back city engines.
type Module struct {
	pool   *pgxpool.Pool
	cities Cities
	feeds  Feeds
	editor Editor
	audit  Audit
	cfg    config.Config
	// engine talks to the engines: no kept connections, so a dead engine fails at once.
	engine  *http.Client
	webhook *http.Client

	importTimeout, commandTimeout time.Duration
	readyTimeout, readyPoll       time.Duration
	drainTime                     time.Duration
	maxReleaseAge                 time.Duration

	// ApproveCoveredRequests runs after a panel publish switches a city, to approve the publish requests its feeds
	// cover. It is an Enterprise feature; nil in the core.
	ApproveCoveredRequests func(ctx context.Context, user *auth.User, release *Release) error
}

// New makes the module. audit may be nil.
func New(pool *pgxpool.Pool, cities Cities, feeds Feeds, editor Editor, cfg config.Config, audit Audit) *Module {
	return &Module{
		pool:   pool,
		cities: cities,
		feeds:  feeds,
		editor: editor,
		audit:  audit,
		cfg:    cfg,
		engine: &http.Client{
			Timeout:   30 * time.Second,
			Transport: &http.Transport{DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext},
		},
		webhook:        &http.Client{Timeout: 15 * time.Second},
		importTimeout:  30 * time.Minute,
		commandTimeout: 2 * time.Minute,
		readyTimeout:   2 * time.Minute,
		readyPoll:      time.Second,
		// Longer than the engine client's timeout, so requests in flight can finish before an engine is stopped.
		drainTime:     35 * time.Second,
		maxReleaseAge: 30 * 24 * time.Hour,
	}
}

const releaseColumns = `id, city_id, created_at, engine_name, engine_url, map_path, status, error, pinned, excluded_feeds, feeds, impact`

type scanner interface{ Scan(dest ...any) error }

func scanRelease(row scanner) (*Release, error) {
	var r Release
	var feedsJSON, impactJSON []byte
	err := row.Scan(&r.ID, &r.CityID, &r.CreatedAt, &r.EngineName, &r.EngineURL, &r.MapPath, &r.Status, &r.Error,
		&r.Pinned, &r.ExcludedFeeds, &feedsJSON, &impactJSON)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(feedsJSON, &r.Feeds); err != nil {
		return nil, err
	}
	if impactJSON != nil {
		r.Impact = &RoutingImpact{}
		if err := json.Unmarshal(impactJSON, r.Impact); err != nil {
			return nil, err
		}
	}
	return &r, nil
}

func (m *Module) releases(ctx context.Context, sql string, args ...any) ([]*Release, error) {
	rows, err := m.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Release
	for rows.Next() {
		r, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ActiveRelease returns the city's running release, or nil when it has none.
func (m *Module) ActiveRelease(ctx context.Context, cityID string) (*Release, error) {
	r, err := scanRelease(m.pool.QueryRow(ctx, `SELECT `+releaseColumns+` FROM publishing.releases WHERE city_id = $1 AND status = 'active'`, cityID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// ActiveFeedNames lists the feeds of the city's active release; ok is false when the city has none.
func (m *Module) ActiveFeedNames(ctx context.Context, cityID string) ([]string, bool, error) {
	r, err := m.ActiveRelease(ctx, cityID)
	if err != nil || r == nil {
		return nil, false, err
	}
	return feedNames(r.Feeds), true, nil
}

// PublishPending reports whether a publish of the city started within the last hour is still marked running; an
// older one was left by a crash and must not keep the city's engine from being checked.
func (m *Module) PublishPending(ctx context.Context, cityID string) (bool, error) {
	var pending bool
	err := m.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM publishing.releases
		WHERE city_id = $1 AND status = $2 AND created_at > now() - interval '1 hour')`, cityID, StatusPublishing).Scan(&pending)
	return pending, err
}

// FeedFile is the absolute path of a release's feed file at the given position of its feeds.
func (m *Module) FeedFile(releaseID string, index int, sha256 string) string {
	return filepath.Join(m.dirOf(releaseID), "feeds", fmt.Sprintf("%d-%s.zip", index, sha256))
}

// Publish builds a release of the city's publishable feeds from mapPath and switches the city to it if it passes.
// The returned release says whether it did; a failure is a release with an error, not an error.
func (m *Module) Publish(ctx context.Context, cityID, mapPath string, today time.Time) (*Release, error) {
	return m.locked(ctx, cityID, func() (*Release, error) {
		active, err := m.ActiveRelease(ctx, cityID)
		if err != nil {
			return nil, err
		}
		sel, err := m.selectFeeds(ctx, cityID, today, active, candidates{})
		if err != nil {
			return nil, err
		}
		return m.build(ctx, cityID, mapPath, today, sel, publishRelease)
	})
}

// RebuildActive builds the running release again from its exact data, for after a restore: its engines are gone.
// A rollback's pause is kept.
func (m *Module) RebuildActive(ctx context.Context, cityID string, today time.Time) (*Release, error) {
	return m.locked(ctx, cityID, func() (*Release, error) {
		active, err := m.ActiveRelease(ctx, cityID)
		if err != nil {
			return nil, err
		}
		if active == nil {
			return nil, errNoActiveRelease
		}
		files, ok, err := m.feeds.Versions(ctx, cityID, versionsOf(active.Feeds))
		if err != nil {
			return nil, err
		}
		if !ok {
			return m.recordFailure(ctx, cityID, active.MapPath, errPreviousFilesMissing)
		}
		return m.build(ctx, cityID, active.MapPath, today, feeds.Selection{Feeds: files}, restoreRelease)
	})
}

// Rollback goes back to the exact data of the last release that differs from the running one, through the same
// checks as a publish, and holds it there until someone publishes by hand.
func (m *Module) Rollback(ctx context.Context, cityID string, today time.Time) (*Release, error) {
	return m.locked(ctx, cityID, func() (*Release, error) {
		active, err := m.ActiveRelease(ctx, cityID)
		if err != nil {
			return nil, err
		}
		if active == nil {
			return m.recordFailure(ctx, cityID, "", errNoPreviousRelease)
		}
		earlier, err := m.releases(ctx, `SELECT `+releaseColumns+` FROM publishing.releases
			WHERE city_id = $1 AND status = 'superseded' AND created_at < $2 ORDER BY created_at DESC`, cityID, active.CreatedAt)
		if err != nil {
			return nil, err
		}
		// After a rollback the running data also exists as an older release, and going there would change nothing.
		running := active.Feeds
		var target *Release
		for _, r := range earlier {
			if !slices.Equal(r.Feeds, running) {
				target = r
				break
			}
		}
		if target == nil {
			return m.recordFailure(ctx, cityID, active.MapPath, errNoPreviousRelease)
		}
		files, ok, err := m.feeds.Versions(ctx, cityID, versionsOf(target.Feeds))
		if err != nil {
			return nil, err
		}
		if !ok {
			return m.recordFailure(ctx, cityID, active.MapPath, errPreviousFilesMissing)
		}
		var kept []string
		for _, f := range target.Feeds {
			kept = append(kept, f.Name)
		}
		excluded := []string{}
		for _, f := range active.Feeds {
			if !slices.Contains(kept, f.Name) {
				excluded = append(excluded, f.Name)
			}
		}
		return m.build(ctx, cityID, active.MapPath, today, feeds.Selection{Feeds: files, Excluded: excluded}, rollbackRelease)
	})
}

// TidyEngines keeps the engines in step with the releases. It starts the engine of an active release that does not
// run, after a restart of the machine or a crash, from the data it imported. And it clears what a stopped server
// left behind: a city whose lock is free has no publish running, so its release still marked publishing is
// abandoned, and an engine of a release that is not active is waiting for removal.
func (m *Module) TidyEngines(ctx context.Context) error {
	list, err := m.engineCommand(ctx, m.commandTimeout, "list")
	if err != nil || list.ExitCode != 0 {
		return fmt.Errorf("could not list engines: %v %s", err, list.Error)
	}
	running := strings.Fields(list.Output)
	if running == nil {
		running = []string{}
	}
	if err := m.startStoppedEngines(ctx, running); err != nil {
		return err
	}
	cityIDs, err := m.leftoverCities(ctx, running)
	if err != nil {
		return err
	}
	for _, cityID := range cityIDs {
		_, err := m.locked(ctx, cityID, func() (*Release, error) {
			leftovers, err := m.releases(ctx, `SELECT `+releaseColumns+` FROM publishing.releases
				WHERE city_id = $1 AND (status = 'publishing' OR (status <> 'active' AND engine_name = ANY($2)))`, cityID, running)
			if err != nil {
				return nil, err
			}
			city, cerr := m.cities.ByID(ctx, cityID)
			engineURL := ""
			if cerr == nil {
				engineURL = city.EngineURL
			}
			for _, r := range leftovers {
				switch {
				case engineURL != "" && m.addressOf(r) == engineURL:
					// A crash right after the switch: riders are on this engine, so it stays and an operator publishes again.
					slog.Error("engine serves its city but its release is not active; publish again", "engine", r.EngineName, "status", r.Status)
				case r.Status == StatusPublishing:
					m.retire(r)
					if _, err := m.fail(ctx, r, errInterrupted); err != nil {
						return nil, err
					}
				default:
					m.retire(r)
				}
			}
			return nil, nil
		})
		if err != nil && !errors.Is(err, ErrPublishInProgress) {
			return err
		}
	}
	return nil
}

// startStoppedEngines starts the engines of active releases that are not running. A release whose data is gone,
// as after restoring a backup, is left to republish-all.
func (m *Module) startStoppedEngines(ctx context.Context, running []string) error {
	active, err := m.releases(ctx, `SELECT `+releaseColumns+` FROM publishing.releases WHERE status = 'active' AND NOT engine_name = ANY($1)`, running)
	if err != nil {
		return err
	}
	for _, r := range active {
		if _, err := os.Stat(filepath.Join(m.dirOf(r.ID), "data")); err != nil {
			continue
		}
		start, err := m.engineCommand(ctx, m.commandTimeout, "start", r.EngineName)
		if err != nil || start.ExitCode != 0 {
			slog.Error("could not start the engine of an active release", "engine", r.EngineName, "error", err, "stderr", start.Error)
			continue
		}
		slog.Info("started the engine of an active release", "engine", r.EngineName)
	}
	return nil
}

// addressOf is where the release's engine answers: its port file, or what the release recorded.
func (m *Module) addressOf(r *Release) string {
	if raw, err := os.ReadFile(filepath.Join(m.dirOf(r.ID), engine.PortFile)); err == nil {
		return "http://127.0.0.1:" + strings.TrimSpace(string(raw))
	}
	return r.EngineURL
}

func (m *Module) leftoverCities(ctx context.Context, running []string) ([]string, error) {
	rows, err := m.pool.Query(ctx, `SELECT DISTINCT city_id FROM publishing.releases
		WHERE status = 'publishing' OR (status <> 'active' AND engine_name = ANY($1))`, running)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

type buildKind uint8

const (
	publishRelease buildKind = iota
	rollbackRelease
	restoreRelease
)

// build makes a release from sel and switches the city to it if the new engine passes. A release that fails is
// recorded as failed, and its engine is removed; the city stays on its current engine.
func (m *Module) build(ctx context.Context, cityID, mapPath string, today time.Time, sel feeds.Selection, kind buildKind) (*Release, error) {
	previous, err := m.ActiveRelease(ctx, cityID)
	if err != nil {
		return nil, err
	}
	baseline := previous
	replaced := StatusSuperseded
	pinned := false
	switch kind {
	case rollbackRelease:
		pinned, replaced = true, StatusRolledBack
	case restoreRelease:
		// RebuildActive reloads the exact running data after a restore. The
		// prior engine can be gone, but all candidate checks must still run.
		if previous == nil || !slices.Equal(previous.Feeds, releaseFeeds(sel.Feeds)) {
			return nil, errors.New("restore must use the active release's exact feeds")
		}
		pinned, baseline = previous.Pinned, nil
	}
	absMap, err := filepath.Abs(mapPath)
	if err != nil {
		return nil, err
	}
	id := ids.New()
	r := &Release{
		ID:            id,
		CityID:        cityID,
		CreatedAt:     time.Now().UTC(),
		EngineName:    engine.NamePrefix + compact(id),
		MapPath:       absMap,
		Status:        StatusPublishing,
		Pinned:        pinned,
		ExcludedFeeds: nonNilStrings(sel.Excluded),
		Feeds:         releaseFeeds(sel.Feeds),
	}
	if err := m.insert(ctx, r); err != nil {
		return nil, err
	}
	if len(sel.Feeds) == 0 {
		return m.fail(ctx, r, errNoPublishableFeeds)
	}
	if info, err := os.Stat(mapPath); err != nil || info.IsDir() {
		return m.fail(ctx, r, errMapNotFound)
	}

	b, code, err := m.prepare(ctx, r, mapPath, sel.Feeds, today, baseline)
	if err != nil {
		slog.Error("publishing failed", "release", r.ID, "error", err)
		code = errUnexpected
	}
	if code != "" {
		m.retire(r)
		return m.fail(ctx, r, code)
	}

	// The city moves first: the reverse order could mark a release active that receives no traffic.
	if err := m.cities.SetEngine(ctx, cityID, b.url, b.modes, b.carRoutes, b.approximateRoutes); err != nil {
		slog.Error("could not switch the city to the new engine", "release", r.ID, "error", err)
		m.retire(r)
		return m.fail(ctx, r, errUnexpected)
	}
	r.EngineURL, r.Status = b.url, StatusActive
	if err := m.commit(ctx, r, previous, replaced); err != nil {
		// The city already points at this engine, so it keeps running; the record is repaired by publishing again.
		slog.Error("release switched but not recorded", "release", r.ID, "error", err)
		return nil, err
	}
	if previous != nil {
		select {
		case <-time.After(m.drainTime):
		case <-ctx.Done():
		}
		m.retire(previous)
	}
	return r, nil
}

// built is what a release's engine reported, which the city takes over when it is switched.
type built struct {
	url                          string
	modes                        []cities.Mode
	carRoutes, approximateRoutes []string
}

// prepare starts the release's engine and proves it answers. A failed check gives the code to record; err is an
// unexpected failure.
func (m *Module) prepare(ctx context.Context, r *Release, mapPath string, files []feeds.PublishableFeed, today time.Time, previous *Release) (*built, string, error) {
	dir := m.dirOf(r.ID)
	if err := writeInput(dir, mapPath, m.cfg.MotisDir, files); err != nil {
		return nil, "", err
	}
	imp, err := m.engineCommand(ctx, m.importTimeout, "import", r.EngineName)
	if err != nil || imp.ExitCode != 0 {
		slog.Error("engine import failed", "error", err, "stderr", imp.Error)
		return nil, errImportFailed, nil
	}
	start, err := m.engineCommand(ctx, m.commandTimeout, "start", r.EngineName)
	base := strings.TrimSpace(start.Output)
	if err != nil || start.ExitCode != 0 {
		slog.Error("engine start failed", "error", err, "stderr", start.Error)
		return nil, errEngineStartFailed, nil
	}
	if u, err := url.Parse(base); err != nil || !u.IsAbs() {
		slog.Error("engine start printed no address", "engine", r.EngineName)
		return nil, errEngineStartFailed, nil
	}
	if !m.waitUntilReady(ctx, base) {
		return nil, errEngineNotReady, nil
	}
	for i, f := range files {
		ok, err := findsRoute(ctx, m.engine, base, m.FeedFile(r.ID, i, f.SHA256), fmt.Sprintf("feed%d_", i), today)
		if err != nil {
			slog.Error("candidate route check failed", "release", r.ID, "feed", f.Name, "error", err)
			return nil, errSmokeTestFailed + ":" + f.Name, nil
		}
		if !ok {
			return nil, errSmokeTestFailed + ":" + f.Name, nil
		}
	}
	if previous != nil {
		if previous.EngineURL == "" || len(previous.Feeds) == 0 {
			slog.Error("routing comparison failed: previous release has no engine or feeds", "release", r.ID, "previous", previous.ID)
			return nil, errRoutingComparisonFailed, nil
		}
		previousPaths := make([]string, len(previous.Feeds))
		for i, f := range previous.Feeds {
			previousPaths[i] = m.FeedFile(previous.ID, i, f.Sha256)
		}
		impact, err := compareImpact(ctx, m.engine, previous.EngineURL, base, previousPaths, today)
		if err != nil {
			slog.Error("routing comparison failed", "release", r.ID, "previous", previous.ID, "error", err)
			return nil, errRoutingComparisonFailed, nil
		}
		r.Impact = impact
		if impact != nil && impact.LostCorridors > 0 {
			return nil, errRoutingCorridorsLost, nil
		}
	}
	modes, err := publishedModes(files)
	if err != nil {
		return nil, "", err
	}
	cars, err := carRoutes(files)
	if err != nil {
		return nil, "", err
	}
	approximate, err := approximateRoutes(files)
	if err != nil {
		return nil, "", err
	}
	return &built{url: base, modes: modes, carRoutes: cars, approximateRoutes: approximate}, "", nil
}

// waitUntilReady polls the engine until it serves its first map, or readyTimeout passes.
func (m *Module) waitUntilReady(ctx context.Context, base string) bool {
	deadline := time.Now().Add(m.readyTimeout)
	for time.Now().Before(deadline) {
		if ok, _ := m.get(ctx, base+"/api/v1/map/initial"); ok {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(m.readyPoll):
		}
	}
	return false
}

// get reports whether the URL answers with a success status; a connection error is not a failure yet.
func (m *Module) get(ctx context.Context, rawURL string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, err
	}
	res, err := m.engine.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode >= 200 && res.StatusCode < 300, nil
}

// commit records the switch: the replaced release and the new one change in one transaction.
func (m *Module) commit(ctx context.Context, r, previous *Release, replaced string) error {
	ctx = context.WithoutCancel(ctx)
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if previous != nil {
		if _, err := tx.Exec(ctx, `UPDATE publishing.releases SET status = $2 WHERE id = $1`, previous.ID, replaced); err != nil {
			return err
		}
	}
	_, impact := releaseJSON(r)
	if _, err := tx.Exec(ctx, `UPDATE publishing.releases SET status = $2, engine_url = $3, impact = $4 WHERE id = $1`,
		r.ID, r.Status, r.EngineURL, impact); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (m *Module) insert(ctx context.Context, r *Release) error {
	feedsJSON, impact := releaseJSON(r)
	_, err := m.pool.Exec(ctx, `INSERT INTO publishing.releases (id, city_id, created_at, engine_name, engine_url, map_path,
		status, error, pinned, excluded_feeds, feeds, impact) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		r.ID, r.CityID, r.CreatedAt, r.EngineName, r.EngineURL, r.MapPath, r.Status, r.Error, r.Pinned, r.ExcludedFeeds, feedsJSON, impact)
	return err
}

// recordFailure stores a release that never got as far as an engine, such as a rollback with nothing to return to.
func (m *Module) recordFailure(ctx context.Context, cityID, mapPath, code string) (*Release, error) {
	id := ids.New()
	r := &Release{
		ID:            id,
		CityID:        cityID,
		CreatedAt:     time.Now().UTC(),
		EngineName:    engine.NamePrefix + compact(id),
		MapPath:       mapPath,
		Status:        StatusFailed,
		Error:         code,
		ExcludedFeeds: []string{},
		Feeds:         []ReleaseFeed{},
	}
	if err := m.insert(ctx, r); err != nil {
		return nil, err
	}
	return r, nil
}

// fail records the release's failure. It runs without the caller's context, so a cancelled request cannot leave a release publishing.
func (m *Module) fail(ctx context.Context, r *Release, code string) (*Release, error) {
	r.Status, r.Error = StatusFailed, code
	_, impact := releaseJSON(r)
	if _, err := m.pool.Exec(context.WithoutCancel(ctx), `UPDATE publishing.releases SET status = $2, error = $3, impact = $4 WHERE id = $1`,
		r.ID, r.Status, r.Error, impact); err != nil {
		return nil, err
	}
	return r, nil
}

// retire stops a release's engine and removes its files. Failures are logged only: the switch already happened.
func (m *Module) retire(r *Release) {
	ctx := context.Background()
	stop, err := m.engineCommand(ctx, m.commandTimeout, "stop", r.EngineName)
	if err != nil || stop.ExitCode != 0 {
		slog.Error("could not stop engine", "engine", r.EngineName, "error", err, "stderr", stop.Error)
	}
	if err := os.RemoveAll(m.dirOf(r.ID)); err != nil {
		slog.Error("could not remove release files", "engine", r.EngineName, "error", err)
	}
}

// engineCommand runs `transitloom engine ...`, or the script tests put in its place.
func (m *Module) engineCommand(ctx context.Context, timeout time.Duration, args ...string) (process.Result, error) {
	if m.cfg.EngineScript != "" {
		return process.Run(ctx, m.cfg.EngineScript, args, timeout)
	}
	self, err := os.Executable()
	if err != nil {
		return process.Result{}, err
	}
	return process.Run(ctx, self, append([]string{"engine"}, args...), timeout)
}

func (m *Module) dirOf(releaseID string) string {
	return filepath.Join(m.cfg.ReleasesDir(), compact(releaseID))
}

// locked runs fn while holding the city's publish lock. ErrPublishInProgress means another publish holds it.
func (m *Module) locked(ctx context.Context, cityID string, fn func() (*Release, error)) (*Release, error) {
	r, ok, err := withLock(ctx, m.pool, cityLockKey(cityID), fn)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrPublishInProgress
	}
	return r, nil
}

// withLock runs fn while holding the advisory lock key on a connection of its own, which is what keeps the lock:
// a session lock, so a crashed publish cannot block the city forever. ok is false when another holds it.
func withLock[T any](ctx context.Context, pool *pgxpool.Pool, key int64, fn func() (T, error)) (result T, ok bool, err error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return result, false, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&got); err != nil {
		return result, false, err
	}
	if !got {
		return result, false, nil
	}
	defer func() {
		if _, err := conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key); err != nil {
			// A connection that still holds the lock must not go back to the pool.
			slog.Error("could not release the publish lock", "error", err)
			_ = conn.Conn().Close(context.Background())
		}
	}()
	result, err = fn()
	return result, true, err
}

func cityLockKey(cityID string) int64 {
	h := fnv.New64a()
	h.Write([]byte("publishing:" + cityID))
	return int64(h.Sum64())
}

func compact(id string) string { return strings.ReplaceAll(id, "-", "") }

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func releaseFeeds(files []feeds.PublishableFeed) []ReleaseFeed {
	out := make([]ReleaseFeed, 0, len(files))
	for _, f := range files {
		out = append(out, ReleaseFeed{Name: f.Name, Sha256: f.SHA256})
	}
	return out
}

func versionsOf(list []ReleaseFeed) []feeds.Version {
	out := make([]feeds.Version, 0, len(list))
	for _, f := range list {
		out = append(out, feeds.Version{Name: f.Name, SHA256: f.Sha256})
	}
	return out
}

// releaseJSON encodes a release's feed list and impact for the jsonb columns; a nil impact is SQL NULL.
func releaseJSON(r *Release) (feedsJSON []byte, impactJSON []byte) {
	feedsJSON, _ = json.Marshal(releaseFeedsOrEmpty(r.Feeds))
	if r.Impact != nil {
		impactJSON, _ = json.Marshal(r.Impact)
	}
	return feedsJSON, impactJSON
}

func releaseFeedsOrEmpty(list []ReleaseFeed) []ReleaseFeed {
	if list == nil {
		return []ReleaseFeed{}
	}
	return list
}
