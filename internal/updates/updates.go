// Package updates tells administrators about new releases and passes their update requests to the updater on
// the host. The server cannot replace its own container: it has no access to Docker, on purpose. It writes the
// wanted version to DATA_DIR/updates/request, and deploy/update.sh, which cron runs every minute as root,
// checks the release's signature, takes a backup, switches the version and restores the backup if the new version
// does not start. The updater reports back in DATA_DIR/updates/status.json.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

// Version is the running release, set at build time: go build -ldflags "-X .../internal/updates.Version=0.2.0".
var Version = "dev"

// Repository is where releases are published; the update check reads its release list.
const Repository = "austeralabs/transitloom"

const (
	checkEvery = 6 * time.Hour
	// The updater touches its heartbeat file every minute; older than this, it is not running.
	updaterStale = 3 * time.Minute
	// A scheduled update starts at this local time.
	tonightHour = 2
	maxNotes    = 20000
)

type Release struct {
	Version     string    `json:"version"`
	Name        string    `json:"name"`
	Notes       string    `json:"notes"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"publishedAt"`
}

type Request struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// Progress is the updater's last run, as it wrote it.
type Progress struct {
	State     string    `json:"state"`
	Step      string    `json:"step"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Status struct {
	Current      string     `json:"current"`
	CheckEnabled bool       `json:"checkEnabled"`
	CheckedAt    *time.Time `json:"checkedAt"`
	CheckFailed  bool       `json:"checkFailed"`
	Releases     []Release  `json:"releases"`
	Updater      bool       `json:"updater"`
	Request      *Request   `json:"request"`
	Progress     *Progress  `json:"progress"`
}

type Module struct {
	dir     string
	enabled bool
	// releasesURL and client are replaced in tests.
	releasesURL string
	client      *http.Client
	now         func() time.Time

	mu        sync.Mutex
	releases  []Release
	checkedAt *time.Time
	failed    bool
}

func New(cfg config.Config) *Module {
	return &Module{
		dir:         cfg.UpdatesDir(),
		enabled:     cfg.UpdateCheck && Version != "dev",
		releasesURL: "https://api.github.com/repos/" + Repository + "/releases?per_page=30",
		client:      &http.Client{Timeout: 20 * time.Second},
		now:         time.Now,
	}
}

// Run checks for new releases now and every few hours.
func (m *Module) Run(ctx context.Context) {
	if !m.enabled {
		return
	}
	for {
		m.check(ctx)
		timer := time.NewTimer(checkEvery)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (m *Module) check(ctx context.Context) {
	list, err := m.fetch(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		slog.Warn("could not check for new releases", "err", err)
		m.failed = true
		return
	}
	now := m.now()
	m.releases, m.checkedAt, m.failed = list, &now, false
}

// fetch lists the published releases newer than this one, newest first.
func (m *Module) fetch(ctx context.Context) ([]Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.releasesURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "transitloom/"+Version)
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release list: HTTP %d", resp.StatusCode)
	}
	var raw []struct {
		Tag         string    `json:"tag_name"`
		Name        string    `json:"name"`
		Body        string    `json:"body"`
		URL         string    `json:"html_url"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		PublishedAt time.Time `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("release list: %w", err)
	}
	current, _ := parse(Version)
	var out []Release
	for _, r := range raw {
		v, ok := parse(strings.TrimPrefix(r.Tag, "v"))
		// The panel links to the notes, so only GitHub's own pages are accepted.
		if r.Draft || r.Prerelease || !ok || !newer(v, current) || !strings.HasPrefix(r.URL, "https://github.com/") {
			continue
		}
		notes := r.Body
		if len(notes) > maxNotes {
			notes = notes[:maxNotes] + "…"
		}
		out = append(out, Release{Version: format(v), Name: r.Name, Notes: notes, URL: r.URL, PublishedAt: r.PublishedAt})
	}
	slices.SortFunc(out, func(a, b Release) int {
		x, _ := parse(a.Version)
		y, _ := parse(b.Version)
		return compare(y, x)
	})
	return out, nil
}

// Status is what the panel's update screen shows.
func (m *Module) Status() Status {
	m.mu.Lock()
	st := Status{Current: Version, CheckEnabled: m.enabled, CheckedAt: m.checkedAt, CheckFailed: m.failed,
		Releases: slices.Clone(m.releases)}
	m.mu.Unlock()
	if st.Releases == nil {
		st.Releases = []Release{}
	}
	if info, err := os.Stat(filepath.Join(m.dir, "updater")); err == nil {
		st.Updater = m.now().Sub(info.ModTime()) < updaterStale
	}
	st.Request = m.request()
	st.Progress = m.progress()
	return st
}

// ErrRefused is an update request the panel shows as is.
type ErrRefused struct{ Message string }

func (e ErrRefused) Error() string { return e.Message }

// Plan asks the updater for a release, now or at tonight's update time.
func (m *Module) Plan(version, when string) error {
	var at time.Time
	switch when {
	case "now":
		at = m.now()
	case "tonight":
		at = nextAt(m.now(), tonightHour)
	default:
		return ErrRefused{"Choose when to update: now or tonight."}
	}
	st := m.Status()
	if !st.Updater {
		return ErrRefused{"Updates from the panel are not available on this server. Update with the install command."}
	}
	if !slices.ContainsFunc(st.Releases, func(r Release) bool { return r.Version == version }) {
		return ErrRefused{"This version is not a newer release."}
	}
	if st.Request != nil || (st.Progress != nil && st.Progress.State == "running") {
		return ErrRefused{"An update is already planned or running."}
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return err
	}
	// Written whole and renamed, so the updater never reads half a line.
	tmp := filepath.Join(m.dir, ".request.tmp")
	line := fmt.Sprintf("%s %d\n", version, at.Unix())
	if err := os.WriteFile(tmp, []byte(line), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(m.dir, "request"))
}

// Cancel removes a planned update. Once the updater has taken the request, it cannot be stopped.
func (m *Module) Cancel() error {
	err := os.Remove(filepath.Join(m.dir, "request"))
	if errors.Is(err, os.ErrNotExist) {
		if p := m.progress(); p != nil && p.State == "running" {
			return ErrRefused{"The update has already started and cannot be cancelled."}
		}
		return nil
	}
	return err
}

func (m *Module) request() *Request {
	b, err := os.ReadFile(filepath.Join(m.dir, "request"))
	if err != nil {
		return nil
	}
	fields := strings.Fields(string(b))
	if len(fields) != 2 {
		return nil
	}
	unix, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return nil
	}
	return &Request{Version: fields[0], At: time.Unix(unix, 0)}
}

func (m *Module) progress() *Progress {
	b, err := os.ReadFile(filepath.Join(m.dir, "status.json"))
	if err != nil || len(b) > 4096 {
		return nil
	}
	var p Progress
	if json.Unmarshal(b, &p) != nil || p.State == "" {
		return nil
	}
	return &p
}

// nextAt is the next time the clock shows hour:00 after now, in now's location.
func nextAt(now time.Time, hour int) time.Time {
	at := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if !at.After(now) {
		at = time.Date(now.Year(), now.Month(), now.Day()+1, hour, 0, 0, 0, now.Location())
	}
	return at
}

// Only plain release numbers (1.2.3) take part; anything else, such as "dev", is not a release.
type semver [3]int

func parse(s string) (semver, bool) {
	var v semver
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func format(v semver) string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

func compare(a, b semver) int { return slices.Compare(a[:], b[:]) }

func newer(a, b semver) bool { return compare(a, b) > 0 }

// Routes serves the panel's update screen; only administrators reach it.
func (m *Module) Routes(mux *http.ServeMux, signedIn, adminOnly httpx.Middleware) {
	admin := func(h http.HandlerFunc) http.Handler { return signedIn(adminOnly(h)) }
	mux.Handle("GET /admin/v1/updates", admin(func(w http.ResponseWriter, r *http.Request) { httpx.OK(w, m.Status()) }))
	mux.Handle("POST /admin/v1/updates", admin(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Version string `json:"version"`
			When    string `json:"when"`
		}
		if !httpx.Decode(w, r, &body) {
			return
		}
		m.answer(w, r, m.Plan(body.Version, body.When))
	}))
	mux.Handle("DELETE /admin/v1/updates", admin(func(w http.ResponseWriter, r *http.Request) { m.answer(w, r, m.Cancel()) }))
}

func (m *Module) answer(w http.ResponseWriter, r *http.Request, err error) {
	var refused ErrRefused
	switch {
	case errors.As(err, &refused):
		httpx.BadRequest(w, refused.Message)
	case err != nil:
		httpx.Internal(w, r, err)
	default:
		httpx.OK(w, m.Status())
	}
}
