package publishing

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

var today = time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)

const validatorReport = `{"summary":{"feedInfo":{"feedServiceWindowStart":"2026-01-01","feedServiceWindowEnd":"2026-12-31"}},"notices":[]}`

// fakeEditor has no drafts unless a test adds them.
type fakeEditor struct {
	mu          sync.Mutex
	unpublished map[string]bool
	edits       map[string]int
	buildFn     func(ctx context.Context, feedID string) (string, error)
	published   []string
}

func (e *fakeEditor) Build(ctx context.Context, feedID string) (string, error) {
	e.mu.Lock()
	fn := e.buildFn
	e.mu.Unlock()
	if fn != nil {
		return fn(ctx, feedID)
	}
	return "", nil
}

func (e *fakeEditor) CountEdits(_ context.Context, feedID string) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.edits[feedID], nil
}

func (e *fakeEditor) DraftRevisions(_ context.Context, feedIDs []string) (map[string]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]string{}
	for _, id := range feedIDs {
		if e.unpublished[id] {
			out[id] = "draft"
		}
	}
	return out, nil
}

func (e *fakeEditor) MarkPublished(_ context.Context, revisions map[string]string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id := range revisions {
		e.published = append(e.published, id)
		delete(e.unpublished, id)
	}
	return nil
}

// fakeEngine answers the MOTIS endpoints the publisher and the trip comparison use.
type fakeEngine struct {
	mu          sync.Mutex
	srv         *httptest.Server
	ready       bool
	itineraries int
	duration    int
	feeds       []string
	planFn      func(url.Values) (int, string)
	plans       []url.Values
}

func newFakeEngine(t *testing.T) *fakeEngine {
	t.Helper()
	e := &fakeEngine{ready: true, itineraries: 1, duration: 600, feeds: []string{"feed0_"}}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		defer e.mu.Unlock()
		switch r.URL.Path {
		case "/api/v1/map/initial":
			if !e.ready {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Write([]byte("{}"))
		case "/api/v5/plan":
			e.plans = append(e.plans, r.URL.Query())
			if e.planFn != nil {
				status, body := e.planFn(r.URL.Query())
				w.WriteHeader(status)
				w.Write([]byte(body))
				return
			}
			items := make([]string, 0, e.itineraries*len(e.feeds))
			for _, prefix := range e.feeds {
				for i := 0; i < e.itineraries; i++ {
					items = append(items, transitItineraryJSON(e.duration, "BUS", prefix))
				}
			}
			w.Write([]byte(`{"itineraries":[` + strings.Join(items, ",") + `]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func transitItineraryJSON(duration int, mode, feedPrefix string) string {
	return fmt.Sprintf(`{"duration":%d,"legs":[{"mode":"WALK","duration":120,"from":{"name":"START"},"to":{"name":"Stop 1","stopId":"%ss1"}},{"mode":%q,"duration":%d,"routeId":"%sr1","tripId":"%st1","from":{"name":"Stop 1","stopId":"%ss1"},"to":{"name":"Stop 3","stopId":"%ss3"}}]}`,
		duration, feedPrefix, mode, duration, feedPrefix, feedPrefix, feedPrefix, feedPrefix)
}

func transitPlanJSON(duration int, mode, feedPrefix string) string {
	return `{"itineraries":[` + transitItineraryJSON(duration, mode, feedPrefix) + `]}`
}

func walkOnlyPlanJSON(duration int) string {
	return fmt.Sprintf(`{"itineraries":[{"duration":%d,"legs":[{"mode":"WALK","duration":%d,"from":{"name":"START"},"to":{"name":"Stop","stopId":"feed0_s1"}}]}]}`, duration, duration)
}

func (e *fakeEngine) planQueries() []url.Values {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]url.Values(nil), e.plans...)
}

func (e *fakeEngine) set(f func(*fakeEngine)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(e)
}

// fakeHook records the bodies sent to the alert webhook.
type fakeHook struct {
	mu     sync.Mutex
	srv    *httptest.Server
	bodies []string
	fail   bool
}

func newFakeHook(t *testing.T) *fakeHook {
	t.Helper()
	h := &fakeHook{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			h.bodies = append(h.bodies, body.Text)
		}
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *fakeHook) sent() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.bodies...)
}

func (h *fakeHook) setFail(fail bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.fail = fail
}

type fixture struct {
	t       *testing.T
	ctx     context.Context
	pool    *pgxpool.Pool
	cfg     config.Config
	cities  *cities.Store
	feeds   *feeds.Module
	editor  *fakeEditor
	m       *Module
	city    string
	mapPath string
	source  string
	calls   string
	running string
	script  string
	engine  *fakeEngine
	hook    *fakeHook
}

// setup gives a city on a fresh database, with a fake engine script, a fake validator, a fake engine and a
// fake alert webhook. The city's engine is "http://original.test" until a publish switches it.
func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	hook := newFakeHook(t)
	engine := newFakeEngine(t)
	validator := filepath.Join(root, "validator.sh")
	writeFile(t, validator, "#!/bin/sh\necho '"+validatorReport+"' > \"$2/report.json\"\n", 0o755)
	cfg := config.Config{
		DataDir:         root,
		ValidatorScript: validator,
		EngineScript:    filepath.Join(root, "engine.sh"),
		AlertWebhook:    hook.srv.URL,
	}
	pool := dbtest.New(t, Migrations(), cities.Migrations(), feeds.Migrations())
	store := cities.NewStore(pool, func(context.Context) bool { return false })
	city, _, err := store.Create(ctx, "Test", "http://original.test", []cities.Mode{cities.Bus})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		t:       t,
		ctx:     ctx,
		pool:    pool,
		cfg:     cfg,
		cities:  store,
		feeds:   feeds.New(pool, cfg),
		editor:  &fakeEditor{unpublished: map[string]bool{}, edits: map[string]int{}},
		city:    city.ID,
		mapPath: filepath.Join(root, "map.osm.pbf"),
		source:  filepath.Join(root, "source.zip"),
		calls:   filepath.Join(root, "calls.log"),
		running: filepath.Join(root, "running.txt"),
		script:  cfg.EngineScript,
		engine:  engine,
		hook:    hook,
	}
	writeFile(t, f.mapPath, "map", 0o644)
	writeFile(t, f.running, "", 0o644)
	f.writeScript(0, engine.srv.URL)
	f.m = New(pool, store, f.feeds, f.editor, cfg, nil)
	f.m.readyTimeout = 200 * time.Millisecond
	f.m.readyPoll = 10 * time.Millisecond
	f.m.drainTime = 0
	return f
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// writeScript replaces the engine script: import exits with importExit, start prints startOutput.
func (f *fixture) writeScript(importExit int, startOutput string) {
	f.t.Helper()
	body := fmt.Sprintf(`#!/bin/sh
case "$1" in
  import) echo import >> "%[1]s"; exit %[2]d ;;
  start) echo start >> "%[1]s"; echo "%[3]s" ;;
  stop) echo "stop $2" >> "%[1]s" ;;
  list) cat "%[4]s" ;;
esac
`, f.calls, importExit, startOutput, f.running)
	writeFile(f.t, f.script, body, 0o755)
}

// callLog returns the engine script's calls, one per line, since the last reset.
func (f *fixture) callLog() []string {
	raw, err := os.ReadFile(f.calls)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func (f *fixture) resetCalls() {
	_ = os.Remove(f.calls)
}

// feed returns the ID of the city's feed with the name, creating the feed if needed.
func (f *fixture) feed(name string) string {
	f.t.Helper()
	list, err := f.feeds.ByCity(f.ctx, f.city)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, feed := range list {
		if feed.Name == name {
			return feed.ID
		}
	}
	feed, err := f.feeds.Create(f.ctx, f.city, name)
	if err != nil {
		f.t.Fatal(err)
	}
	return feed.ID
}

// addCheck records a check of a feed without validating a file. A rejected check has no file.
func (f *fixture) addCheck(name string, status feeds.Status, serviceEnd *time.Time) string {
	f.t.Helper()
	return f.addCustomCheck(name, status, serviceEnd, nil)
}

func (f *fixture) addCustomCheck(name string, status feeds.Status, serviceEnd *time.Time, zipFiles map[string]string) string {
	f.t.Helper()
	feedID := f.feed(name)
	sha := fmt.Sprintf("%064x", time.Now().UnixNano())
	var stored any
	if status == feeds.Accepted {
		rel := filepath.Join(feedID, sha+".zip")
		path := filepath.Join(f.cfg.FeedsDir(), rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if zipFiles != nil {
			writeZipFiles(f.t, path, zipFiles)
		} else {
			writeZip(f.t, path, "")
		}
		stored = rel
	}
	end := time.Date(2999, 12, 31, 0, 0, 0, 0, time.UTC)
	if serviceEnd != nil {
		end = *serviceEnd
	}
	_, err := f.pool.Exec(f.ctx, `INSERT INTO feeds.checks (id, feed_id, source, sha256, stored_path, checked_for_date,
		checked_at, status, service_end, findings) VALUES ($1, $2, 'test', $3, $4, $5, now(), $6, $7, '[]')`,
		ids.New(), feedID, sha, stored, today, string(status), end)
	if err != nil {
		f.t.Fatal(err)
	}
	return sha
}

// writeSource puts a valid zip at the feed source, with one more stop when extraStop is given.
func (f *fixture) writeSource(extraStop string) {
	f.t.Helper()
	_ = os.Remove(f.source)
	writeZip(f.t, f.source, extraStop)
}

// publishFromSource checks the feed's source and publishes the city; it must succeed.
func (f *fixture) publishFromSource() *Release {
	f.t.Helper()
	f.writeSource("")
	check, err := f.feeds.Check(f.ctx, f.feed("bus"), f.source)
	if err != nil {
		f.t.Fatal(err)
	}
	if check.Status != feeds.Accepted {
		f.t.Fatalf("source rejected: %s", check.RejectionCode)
	}
	return f.publish()
}

func (f *fixture) publish() *Release {
	f.t.Helper()
	r, err := f.m.Publish(f.ctx, f.city, f.mapPath, today)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

// cityEngine is the engine URL the city currently points at.
func (f *fixture) cityEngine() string {
	f.t.Helper()
	c, err := f.cities.ByID(f.ctx, f.city)
	if err != nil {
		f.t.Fatal(err)
	}
	return c.EngineURL
}

func (f *fixture) releaseStatus(id string) string {
	f.t.Helper()
	var status string
	if err := f.pool.QueryRow(f.ctx, `SELECT status FROM publishing.releases WHERE id = $1`, id).Scan(&status); err != nil {
		f.t.Fatal(err)
	}
	return status
}

func (f *fixture) releaseDir(id string) string {
	return filepath.Join(f.cfg.ReleasesDir(), compact(id))
}

func writeZip(t *testing.T, path, extraStop string) {
	t.Helper()
	stops := "stop_id,stop_name,stop_lat,stop_lon\ns1,\"Birinci, Merkez\",38.4,27.1\ns2,Orta,38.41,27.11\ns3,Son,38.42,27.12\n" + extraStop + "\n"
	times := "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nt1,08:00:00,08:00:00,s1,1\nt1,08:05:00,08:05:00,s2,2\nt1,08:10:00,08:10:00,s3,3\n"
	writeZipFiles(t, path, map[string]string{"stops.txt": stops, "stop_times.txt": times})
}

func writeZipFiles(t *testing.T, path string, files map[string]string) {
	t.Helper()
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishSwitchesCityAndWritesTheRelease(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)

	rel := f.publish()

	if rel.Status != StatusActive || rel.EngineURL != f.engine.srv.URL || len(rel.Feeds) != 1 || rel.Feeds[0].Name != "bus" {
		t.Fatalf("release %+v", rel)
	}
	if got := f.cityEngine(); got != f.engine.srv.URL {
		t.Fatalf("city engine %q", got)
	}
	if calls := f.callLog(); strings.Join(calls, " ") != "import start" {
		t.Fatalf("calls %v", calls)
	}
	raw, err := os.ReadFile(filepath.Join(f.releaseDir(rel.ID), "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	config := string(raw)
	dir := f.releaseDir(rel.ID)
	port, err := os.ReadFile(filepath.Join(dir, "port"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  host: 127.0.0.1\n  port: \"" + string(port) + "\"\n",
		"osm: " + mustJSON(t, filepath.Join(dir, "map.osm.pbf")),
		"    feed0:\n      path: " + strings.TrimSuffix(mustJSON(t, filepath.Join(dir, "feeds", "0-")), `"`),
		"  update_interval: 60\n",
	} {
		if !strings.Contains(config, want) {
			t.Fatalf("config lacks %q:\n%s", want, config)
		}
	}
	if strings.Contains(config, "      rt:\n") {
		t.Fatalf("config has a live address without one:\n%s", config)
	}
	if got := f.m.FeedFile(rel.ID, 0, rel.Feeds[0].Sha256); !strings.HasPrefix(got, filepath.Join(f.releaseDir(rel.ID), "feeds")) {
		t.Fatalf("feed file %s", got)
	}
}

func TestLiveAddressIsWrittenAsAJSONString(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)
	url := "https://live.example.com/trips\"evil\n  evil: 1"
	if _, err := f.pool.Exec(f.ctx, `UPDATE feeds.feeds SET realtime_url = $1`, url); err != nil {
		t.Fatal(err)
	}

	rel := f.publish()

	raw, err := os.ReadFile(filepath.Join(f.releaseDir(rel.ID), "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(raw), "      rt:\n        - url: "+mustJSON(t, url)+"\n") {
		t.Fatalf("config ends wrongly:\n%s", raw)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSmokeTestAsksForARouteBetweenTheFirstAndLastStopOfATrip(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)

	f.publish()

	plans := f.engine.planQueries()
	if len(plans) != 1 {
		t.Fatalf("%d plan requests", len(plans))
	}
	q := plans[0]
	if q.Get("fromPlace") != "38.4,27.1" || q.Get("toPlace") != "38.42,27.12" || q.Get("time") != "2026-11-03T05:00:00Z" {
		t.Fatalf("plan query %v", q)
	}
}

// feedPath is the stored file of the city's accepted bus feed.
func (f *fixture) feedPath(t *testing.T) string {
	t.Helper()
	var stored string
	if err := f.pool.QueryRow(f.ctx, `SELECT stored_path FROM feeds.checks WHERE status = 'accepted' ORDER BY checked_at DESC LIMIT 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(f.cfg.FeedsDir(), stored)
}

func TestNewReleaseReplacesThePreviousEngineOnlyAfterSwitching(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)
	first := f.publish()
	f.resetCalls()
	candidate := newFakeEngine(t)
	f.writeScript(0, candidate.srv.URL)

	second := f.publish()

	if second.Status != StatusActive || f.cityEngine() != candidate.srv.URL {
		t.Fatalf("second %+v, city on %s", second, f.cityEngine())
	}
	if calls := strings.Join(f.callLog(), " "); calls != "import start stop "+first.EngineName {
		t.Fatalf("calls %q", calls)
	}
	if _, err := os.Stat(f.releaseDir(first.ID)); !os.IsNotExist(err) {
		t.Fatalf("old release files still there: %v", err)
	}
	if got := f.releaseStatus(first.ID); got != StatusSuperseded {
		t.Fatalf("old status %s", got)
	}
}

func TestSecondPublishMeasuresSlowerCorridorsAgainstTheRunningEngine(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)
	first := f.publish()
	if first.Impact != nil {
		t.Fatalf("first publish has an impact: %+v", first.Impact)
	}
	f.engine.set(func(e *fakeEngine) { e.duration = 1200 })
	candidate := newFakeEngine(t)
	candidate.set(func(e *fakeEngine) { e.duration = 2100 })
	f.writeScript(0, candidate.srv.URL)

	second := f.publish()

	if second.Status != StatusActive || second.Impact == nil {
		t.Fatalf("second %+v", second)
	}
	want := RoutingImpact{SampledCorridors: 1, LostCorridors: 0, SlowerCorridors: 1, MaxAddedMinutes: 15}
	if *second.Impact != want {
		t.Fatalf("impact %+v, want %+v", *second.Impact, want)
	}
}

func TestFailedBuildKeepsTheCityOnItsEngineAndRetiresTheNewOne(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *fixture)
		code  string
	}{
		{"import", func(f *fixture) { f.writeScript(1, f.engine.srv.URL) }, errImportFailed},
		{"start without an address", func(f *fixture) { f.writeScript(0, "nonsense") }, errEngineStartFailed},
		{"never ready", func(f *fixture) { f.engine.set(func(e *fakeEngine) { e.ready = false }) }, errEngineNotReady},
		{"no routes", func(f *fixture) { f.engine.set(func(e *fakeEngine) { e.itineraries = 0 }) }, errSmokeTestFailed + ":bus"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			f.addCheck("bus", feeds.Accepted, nil)
			tc.setup(f)

			rel := f.publish()

			if rel.Status != StatusFailed || rel.Error != tc.code {
				t.Fatalf("release %+v", rel)
			}
			if got := f.cityEngine(); got != "http://original.test" {
				t.Fatalf("city moved to %s", got)
			}
			if !hasPrefix(f.callLog(), "stop "+"transitloom-engine-") {
				t.Fatalf("new engine not stopped: %v", f.callLog())
			}
		})
	}
}

func hasPrefix(list []string, prefix string) bool {
	for _, v := range list {
		if strings.HasPrefix(v, prefix) {
			return true
		}
	}
	return false
}

func TestNothingIsBuiltWithoutAPublishableFeedOrAMap(t *testing.T) {
	t.Run("no publishable feed", func(t *testing.T) {
		f := setup(t)
		f.addCheck("bus", feeds.Rejected, nil)
		rel := f.publish()
		if rel.Error != errNoPublishableFeeds || len(rel.ExcludedFeeds) != 1 || rel.ExcludedFeeds[0] != "bus" {
			t.Fatalf("release %+v", rel)
		}
		if len(f.callLog()) != 0 {
			t.Fatalf("engine called: %v", f.callLog())
		}
	})
	t.Run("missing map", func(t *testing.T) {
		f := setup(t)
		f.addCheck("bus", feeds.Accepted, nil)
		if err := os.Remove(f.mapPath); err != nil {
			t.Fatal(err)
		}
		rel := f.publish()
		if rel.Error != errMapNotFound || len(f.callLog()) != 0 {
			t.Fatalf("release %+v calls %v", rel, f.callLog())
		}
	})
}

func TestOnlyTheLastAcceptedFileOfAFeedIsPublished(t *testing.T) {
	f := setup(t)
	accepted := f.addCheck("bus", feeds.Accepted, nil)
	f.addCheck("bus", feeds.Rejected, nil)
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	f.addCheck("ended", feeds.Accepted, &end)
	f.addCheck("rejected", feeds.Rejected, nil)
	f.addCheck("missing", feeds.Accepted, nil)
	f.removeStored("missing")

	rel := f.publish()

	if rel.Status != StatusActive || len(rel.Feeds) != 1 || rel.Feeds[0].Name != "bus" || rel.Feeds[0].Sha256 != accepted {
		t.Fatalf("release %+v", rel)
	}
	if got := strings.Join(rel.ExcludedFeeds, ","); got != "ended,missing,rejected" {
		t.Fatalf("excluded %s", got)
	}
}

// removeStored deletes the stored file of a feed's accepted check, as if the file were lost.
func (f *fixture) removeStored(name string) {
	f.t.Helper()
	var stored string
	if err := f.pool.QueryRow(f.ctx, `SELECT stored_path FROM feeds.checks WHERE feed_id = $1 AND status = 'accepted' ORDER BY checked_at DESC LIMIT 1`, f.feed(name)).Scan(&stored); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.cfg.FeedsDir(), stored)); err != nil {
		f.t.Fatal(err)
	}
}

func TestOtherCitiesFeedsAreNotPublished(t *testing.T) {
	f := setup(t)
	licensed := cities.NewStore(f.pool, func(context.Context) bool { return true })
	other, _, err := licensed.Create(f.ctx, "Other", "http://other.test", []cities.Mode{cities.Bus})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.feeds.Create(f.ctx, other.ID, "bus"); err != nil {
		t.Fatal(err)
	}

	rel := f.publish()

	if rel.Error != errNoPublishableFeeds || len(rel.ExcludedFeeds) != 0 {
		t.Fatalf("release %+v", rel)
	}
}

func TestConcurrentPublishOfTheCityIsRefused(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)
	holder, err := f.pool.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(f.ctx, `SELECT pg_advisory_lock($1)`, cityLockKey(f.city)); err != nil {
		t.Fatal(err)
	}

	if _, err := f.m.Publish(f.ctx, f.city, f.mapPath, today); err != ErrPublishInProgress {
		t.Fatalf("err %v", err)
	}
	if len(f.callLog()) != 0 {
		t.Fatalf("engine called: %v", f.callLog())
	}
}

func TestLeftoversOfAStoppedPublishAreRemovedButARunningOneAndTheActiveEngineAreNot(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)
	active := f.publish()
	abandoned := f.insertRelease(StatusPublishing, "transitloom-engine-abandoned")
	replaced := f.insertRelease(StatusSuperseded, "transitloom-engine-replaced")
	writeFile(t, f.running, active.EngineName+"\n"+abandoned.EngineName+"\n"+replaced.EngineName+"\ntransitloom-engine-of-nobody\n", 0o644)

	// A publish of the city holds the lock, so nothing may be called abandoned yet.
	holder, err := f.pool.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(f.ctx, `SELECT pg_advisory_lock($1)`, cityLockKey(f.city)); err != nil {
		t.Fatal(err)
	}
	f.resetCalls()
	if err := f.m.TidyEngines(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.callLog()) != 0 {
		t.Fatalf("engines touched while locked: %v", f.callLog())
	}
	if _, err := holder.Exec(f.ctx, `SELECT pg_advisory_unlock($1)`, cityLockKey(f.city)); err != nil {
		t.Fatal(err)
	}
	holder.Release()

	if err := f.m.TidyEngines(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sortedCopy(f.callLog()), " "); got != "stop transitloom-engine-abandoned stop transitloom-engine-replaced" {
		t.Fatalf("calls %q", got)
	}
	if got := f.releaseStatus(abandoned.ID); got != StatusFailed {
		t.Fatalf("abandoned status %s", got)
	}
	var reason string
	if err := f.pool.QueryRow(f.ctx, `SELECT error FROM publishing.releases WHERE id = $1`, abandoned.ID).Scan(&reason); err != nil || reason != errInterrupted {
		t.Fatalf("abandoned error %q %v", reason, err)
	}
}

func sortedCopy(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return out
}

func TestEngineThatServesTheCityIsNeverRemovedAsLeftover(t *testing.T) {
	f := setup(t)
	name := "transitloom-engine-switched"
	r := f.insertRelease(StatusSuperseded, name)
	if err := os.MkdirAll(f.releaseDir(r.ID), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.releaseDir(r.ID), "port"), "41234", 0o644)
	if err := f.cities.SetEngine(f.ctx, f.city, "http://127.0.0.1:41234", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.running, name+"\n", 0o644)
	f.resetCalls()

	if err := f.m.TidyEngines(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.callLog()) != 0 {
		t.Fatalf("engine touched: %v", f.callLog())
	}
}

func TestStoppedEngineOfTheActiveReleaseIsStartedAgain(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)
	active := f.publish()
	writeFile(t, f.running, "", 0o644)

	// Without imported data there is nothing to start from; republish-all rebuilds it.
	f.resetCalls()
	if err := f.m.TidyEngines(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.callLog()) != 0 {
		t.Fatalf("started without data: %v", f.callLog())
	}

	if err := os.MkdirAll(filepath.Join(f.releaseDir(active.ID), "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.m.TidyEngines(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.callLog(), " "); got != "start" {
		t.Fatalf("calls %q", got)
	}
}

// insertRelease stores a release of the city in the given status, without building anything.
func (f *fixture) insertRelease(status, engine string) *Release {
	f.t.Helper()
	r := &Release{
		ID:            ids.New(),
		CityID:        f.city,
		CreatedAt:     time.Now().UTC(),
		EngineName:    engine,
		MapPath:       f.mapPath,
		Status:        status,
		ExcludedFeeds: []string{},
		Feeds:         []ReleaseFeed{},
	}
	if err := f.m.insert(f.ctx, r); err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestSmokeCheckRequiresTransitFromEachFeed(t *testing.T) {
	for _, tc := range []struct{ name, body, failed string }{
		{"walk only", walkOnlyPlanJSON(900), "bus"},
		{"car", transitPlanJSON(600, "CAR", "feed0_"), "bus"},
		{"empty legs", `{"itineraries":[{"duration":600,"legs":[]}]}`, "bus"},
		{"cancelled", `{"itineraries":[{"duration":600,"legs":[{"mode":"BUS","routeId":"feed0_r1","cancelled":true}]}]}`, "bus"},
		{"unknown mode", transitPlanJSON(600, "TELEPORT", "feed0_"), "bus"},
		{"other feed", transitPlanJSON(600, "BUS", "feed0_"), "train"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			f.addCheck("bus", feeds.Accepted, nil)
			f.addCheck("train", feeds.Accepted, nil)
			f.engine.set(func(e *fakeEngine) {
				e.planFn = func(url.Values) (int, string) { return http.StatusOK, tc.body }
			})
			rel := f.publish()
			if rel.Status != StatusFailed || rel.Error != errSmokeTestFailed+":"+tc.failed ||
				f.cityEngine() != "http://original.test" || !hasPrefix(f.callLog(), "stop "+rel.EngineName) {
				t.Fatalf("release %+v, calls %v", rel, f.callLog())
			}
		})
	}
}

func TestLostCorridorsFailPublishBeforeSetEngineAndPersistImpact(t *testing.T) {
	f := setup(t)
	f.addCustomCheck("tokyo-bus", feeds.Accepted, nil, map[string]string{
		"stops.txt":      "stop_id,stop_lat,stop_lon\nb1,35.68,139.76\nb2,35.69,139.77\n",
		"stop_times.txt": "trip_id,stop_id,stop_sequence\ntb1,b1,1\ntb1,b2,2\n",
	})
	f.addCustomCheck("tokyo-train", feeds.Accepted, nil, map[string]string{
		"stops.txt":      "stop_id,stop_lat,stop_lon\nr1,35.70,139.70\nr2,35.71,139.71\n",
		"stop_times.txt": "trip_id,stop_id,stop_sequence\ntr1,r1,1\ntr1,r2,2\n",
	})
	f.engine.set(func(e *fakeEngine) {
		e.planFn = func(q url.Values) (int, string) {
			switch q.Get("fromPlace") {
			case "35.68,139.76":
				return http.StatusOK, transitPlanJSON(900, "BUS", "feed0_")
			case "35.7,139.7":
				return http.StatusOK, transitPlanJSON(1200, "REGIONAL_RAIL", "feed1_")
			default:
				return http.StatusOK, `{"itineraries":[]}`
			}
		}
	})
	first := f.publish()
	if first.Status != StatusActive {
		t.Fatalf("first publish: %+v", first)
	}

	// Expire tokyo-train so the candidate drops it completely while tokyo-bus still passes smoke test.
	end := today.AddDate(0, 0, -1)
	if _, err := f.pool.Exec(f.ctx, `UPDATE feeds.checks SET service_end = $1 WHERE feed_id = $2`, end, f.feed("tokyo-train")); err != nil {
		t.Fatal(err)
	}
	candidate := newFakeEngine(t)
	candidate.set(func(e *fakeEngine) {
		e.planFn = func(q url.Values) (int, string) {
			if q.Get("fromPlace") == "35.68,139.76" {
				return http.StatusOK, transitPlanJSON(900, "BUS", "feed0_")
			}
			// Walk-only on the dropped train corridor must still count as lost.
			return http.StatusOK, walkOnlyPlanJSON(3000)
		}
	})
	f.writeScript(0, candidate.srv.URL)
	f.resetCalls()

	second := f.publish()
	if second.Status != StatusFailed || second.Error != errRoutingCorridorsLost {
		t.Fatalf("second %+v, want failed with %s", second, errRoutingCorridorsLost)
	}
	wantImpact := RoutingImpact{SampledCorridors: 2, LostCorridors: 1, SlowerCorridors: 0, MaxAddedMinutes: 0}
	if second.Impact == nil || *second.Impact != wantImpact {
		t.Fatalf("impact %+v, want %+v", second.Impact, wantImpact)
	}
	if f.cityEngine() != f.engine.srv.URL {
		t.Fatalf("city switched despite lost corridors: %s", f.cityEngine())
	}
	if f.releaseStatus(first.ID) != StatusActive {
		t.Fatalf("previous release status %s, want active", f.releaseStatus(first.ID))
	}
	if !hasPrefix(f.callLog(), "stop "+second.EngineName) {
		t.Fatalf("candidate not retired: %v", f.callLog())
	}

	// Verify the failed release and its impact were persisted in Postgres.
	stored, err := scanRelease(f.pool.QueryRow(f.ctx, `SELECT `+releaseColumns+` FROM publishing.releases WHERE id = $1`, second.ID))
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != StatusFailed || stored.Error != errRoutingCorridorsLost || stored.Impact == nil || *stored.Impact != wantImpact {
		t.Fatalf("stored release %+v (impact %+v)", stored, stored.Impact)
	}
}

func TestComparisonFailureStopsPublishWithRoutingComparisonFailed(t *testing.T) {
	cases := []struct {
		name    string
		breakFn func(t *testing.T, f *fixture, first *Release)
	}{
		{
			name: "previous engine returns 500",
			breakFn: func(_ *testing.T, f *fixture, _ *Release) {
				f.engine.set(func(e *fakeEngine) {
					e.planFn = func(url.Values) (int, string) { return http.StatusInternalServerError, "boom" }
				})
			},
		},
		{
			name: "previous engine unreachable",
			breakFn: func(_ *testing.T, f *fixture, _ *Release) {
				f.engine.srv.Close()
			},
		},
		{
			name: "previous immutable feed zip missing",
			breakFn: func(t *testing.T, f *fixture, first *Release) {
				if err := os.Remove(f.m.FeedFile(first.ID, 0, first.Feeds[0].Sha256)); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			f.addCheck("bus", feeds.Accepted, nil)
			first := f.publish()
			if first.Status != StatusActive {
				t.Fatalf("first %+v", first)
			}
			tc.breakFn(t, f, first)

			candidate := newFakeEngine(t)
			f.writeScript(0, candidate.srv.URL)
			f.resetCalls()

			second := f.publish()
			if second.Status != StatusFailed || second.Error != errRoutingComparisonFailed {
				t.Fatalf("second %+v, want failed with %s", second, errRoutingComparisonFailed)
			}
			if f.cityEngine() != first.EngineURL {
				t.Fatalf("city moved to %s", f.cityEngine())
			}
			if f.releaseStatus(first.ID) != StatusActive {
				t.Fatalf("first status %s", f.releaseStatus(first.ID))
			}
			if !hasPrefix(f.callLog(), "stop "+second.EngineName) {
				t.Fatalf("candidate not retired: %v", f.callLog())
			}
		})
	}
}

func TestRebuildActiveSucceedsWithoutPreviousEngineOrReleaseFiles(t *testing.T) {
	f := setup(t)
	f.addCheck("bus", feeds.Accepted, nil)
	first := f.publish()
	if first.Status != StatusActive {
		t.Fatalf("first %+v", first)
	}
	// Simulate disaster recovery: old engine is dead and old release directory (with its feed zips) is gone.
	f.engine.srv.Close()
	if err := os.RemoveAll(f.releaseDir(first.ID)); err != nil {
		t.Fatal(err)
	}

	rebuiltEngine := newFakeEngine(t)
	f.writeScript(0, rebuiltEngine.srv.URL)

	rebuilt, err := f.m.RebuildActive(f.ctx, f.city, today)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt.Status != StatusActive || rebuilt.EngineURL != rebuiltEngine.srv.URL || rebuilt.Impact != nil {
		t.Fatalf("rebuilt %+v", rebuilt)
	}
	if f.cityEngine() != rebuiltEngine.srv.URL {
		t.Fatalf("city engine %s, want %s", f.cityEngine(), rebuiltEngine.srv.URL)
	}
	if f.releaseStatus(first.ID) != StatusSuperseded {
		t.Fatalf("old status %s, want superseded", f.releaseStatus(first.ID))
	}
}
