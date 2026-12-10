// Package health checks the engines, live data, disk space, backups and the install's own certificate on a
// schedule, alerts the operator when one of them changes state, and serves the status card of the panel.
package health

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/config"
)

const (
	checkInterval         = time.Minute
	engineFailuresToAlert = 3
	dryChecksToAlert      = 10
	runningMetric         = "current_trips_running_scheduled_count"
	withRealtimeMetric    = "current_trips_running_scheduled_with_realtime_count"
	requestTimeout        = 5 * time.Second
	heartbeatTimeout      = 10 * time.Second
	fileCheckTimeout      = 10 * time.Second
	backupStale           = 26 * time.Hour
	maxResponseBytes      = 16 << 20
	// Keep two server copies from checking at once; the refresh uses 7_215_004_991.
	healthLockKey int64 = 7_215_004_992
	leaderLockKey int64 = 7_215_004_993
)

// Cities is what health needs of the cities module.
type Cities interface {
	List(ctx context.Context) ([]*cities.City, error)
}

// Feeds is what health needs of the feeds module.
type Feeds interface {
	ByCity(ctx context.Context, cityID string) ([]*feeds.Feed, error)
}

// Publishing is what health needs of the publishing module. ActiveFeedNames and PublishPending do not exist yet.
type Publishing interface {
	// ActiveFeedNames returns the feed names of the city's active release; ok is false when the city has none.
	ActiveFeedNames(ctx context.Context, cityID string) (names []string, ok bool, err error)
	// PublishPending reports whether a publish of the city is running, or started within the last hour.
	PublishPending(ctx context.Context, cityID string) (bool, error)
	// Raise stores the messages for the city and sends them to the alert webhook.
	Raise(ctx context.Context, cityID, label string, messages []string) error
	// RaiseInstall does the same for messages about the install itself.
	RaiseInstall(ctx context.Context, messages []string) error
	// TidyEngines starts the engines of active releases that stopped, and removes those a publish left behind.
	TidyEngines(ctx context.Context) error
}

// Module runs the checks and remembers what it found between runs. The state is in memory, so after a restart a
// problem that is still there alerts again.
type Module struct {
	pool       *pgxpool.Pool
	cities     Cities
	feeds      Feeds
	publishing Publishing
	cfg        config.Config
	client     *http.Client
	now        func() time.Time
	// started stands in for the install's age when there is no backup marker yet.
	started time.Time

	// mu guards what the checks write and the panel reads.
	mu           sync.Mutex
	engines      map[string]*cityState
	disk         *DiskUsage
	diskLow      bool
	backupStale  bool
	lastBackupAt *time.Time
	certExpires  *time.Time
	certStage    *int
	certBroken   bool

	// Only the run loop uses the fields below.
	diskHung     bool
	databaseDown bool
	pendingFiles chan []string
	leader       *pgx.Conn
}

// New makes the module. Run starts the checks.
func New(pool *pgxpool.Pool, cityStore Cities, feedStore Feeds, pub Publishing, cfg config.Config) *Module {
	return &Module{
		pool:       pool,
		cities:     cityStore,
		feeds:      feedStore,
		publishing: pub,
		cfg:        cfg,
		client:     &http.Client{},
		now:        time.Now,
		started:    time.Now(),
		engines:    map[string]*cityState{},
	}
}

// Run checks every minute until ctx ends. Only the copy holding the leader lock checks, so two copies never both alert.
func (m *Module) Run(ctx context.Context) {
	defer m.releaseLeader()
	for {
		timer := time.NewTimer(checkInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if m.isLeader(ctx) {
			m.checkOnce(ctx)
		}
	}
}

// isLeader keeps the leader lock on a connection of its own. A lost connection gives it up, and the next run tries again.
func (m *Module) isLeader(ctx context.Context) bool {
	if m.leader == nil {
		conn, got, err := m.tryLock(ctx, leaderLockKey)
		if err != nil {
			// Without a database there is no lock to compare; the check reports the database as down.
			slog.Warn("could not hold the health check lock", "err", err)
			return true
		}
		if got {
			m.leader = conn
		}
		return got
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := m.leader.Exec(pingCtx, "SELECT 1"); err != nil {
		slog.Warn("could not hold the health check lock", "err", err)
		m.releaseLeader()
	}
	return true
}

func (m *Module) releaseLeader() {
	if m.leader == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = m.leader.Close(ctx)
	m.leader = nil
}

// tryLock takes an advisory lock on a connection of its own. The caller closes the connection to release it.
func (m *Module) tryLock(ctx context.Context, key int64) (*pgx.Conn, bool, error) {
	pooled, err := m.pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	// Hijacked, so the pool never hands out a connection that still holds the lock.
	conn := pooled.Hijack()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&got); err != nil || !got {
		_ = conn.Close(context.Background())
		return nil, false, err
	}
	return conn, true, nil
}

// checkOnce runs every check once. A run another copy holds the lock for is skipped, and the heartbeat goes out
// only after a run that happened.
func (m *Module) checkOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	lock, locked, err := m.tryLock(ctx, healthLockKey)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if !m.databaseDown {
			m.databaseDown = true
			m.raiseInstall(ctx, "The database cannot be reached. Riders still get routes; the panel, publishing and new records have stopped.")
		}
		slog.Error("health check could not reach the database", "err", err)
		return
	}
	if m.databaseDown {
		m.databaseDown = false
		m.raiseInstall(ctx, "The database is responding again.")
	}
	if !locked {
		return
	}

	m.runChecks(ctx)
	// Closing the connection ends the session, which releases the lock.
	_ = lock.Close(context.Background())
	m.heartbeat(ctx)
}

func (m *Module) runChecks(ctx context.Context) {
	m.raiseInstall(ctx, m.checkFiles(ctx)...)
	if err := m.publishing.TidyEngines(ctx); err != nil {
		slog.Warn("could not tidy the engines", "err", err)
	}
	m.checkCities(ctx)
}

func (m *Module) raiseInstall(ctx context.Context, messages ...string) {
	if err := m.publishing.RaiseInstall(ctx, messages); err != nil {
		slog.Error("could not raise an install alert", "err", err)
	}
}

// get returns the body of a successful GET, and ok false when it failed or timed out. The address is never logged,
// since it may hold a key; errors from net/http include it, so only the host and the cause are logged.
func (m *Module) get(ctx context.Context, raw string, timeout time.Duration) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		slog.Debug("health request invalid", "host", hostOf(raw))
		return "", false
	}
	res, err := m.client.Do(req)
	if err != nil {
		slog.Debug("health request failed", "host", hostOf(raw), "cause", failure(err))
		return "", false
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxResponseBytes))
		slog.Debug("health request returned an error status", "host", hostOf(raw), "status", res.StatusCode)
		return "", false
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		slog.Debug("health response failed", "host", hostOf(raw), "cause", failure(err))
		return "", false
	}
	return string(body), true
}

func (m *Module) heartbeat(ctx context.Context) {
	raw := m.cfg.HeartbeatURL
	if raw == "" {
		return
	}
	if _, ok := m.get(ctx, raw, heartbeatTimeout); !ok {
		slog.Warn("heartbeat was not accepted", "host", hostOf(raw))
	}
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// failure names why a request failed, without the address that net/http puts in its error.
func failure(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err.Error()
	}
	return err.Error()
}

func appendIf(msgs []string, msg string) []string {
	if msg == "" {
		return msgs
	}
	return append(msgs, msg)
}
