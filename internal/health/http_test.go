package health

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/feeds"
	"github.com/transitloom/transitloom/internal/platform/auth"
	"github.com/transitloom/transitloom/internal/platform/config"
	"github.com/transitloom/transitloom/internal/platform/dbtest"
)

type fakeCities []*cities.City

func (f fakeCities) List(context.Context) ([]*cities.City, error) { return f, nil }

type fakeFeeds struct{}

func (fakeFeeds) ByCity(context.Context, string) ([]*feeds.Feed, error) { return nil, nil }

type fakePublishing struct {
	mu      sync.Mutex
	active  bool
	pending bool
	raised  [][]string
	install [][]string
}

func (f *fakePublishing) ActiveFeedNames(context.Context, string) ([]string, bool, error) {
	return []string{"feed"}, f.active, nil
}

func (f *fakePublishing) PublishPending(context.Context, string) (bool, error) { return f.pending, nil }

func (f *fakePublishing) Raise(_ context.Context, _, _ string, messages []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raised = append(f.raised, messages)
	return nil
}

func (f *fakePublishing) TidyEngines(context.Context) error { return nil }

func (f *fakePublishing) RaiseInstall(_ context.Context, messages []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.install = append(f.install, messages)
	return nil
}

// asRole signs the request in as the given role of city "city-1", as the accounts module does.
func asRole(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := r.Header.Get("X-Role")
		if role == "" {
			httpErr(w)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{CityID: "city-1", Role: role})))
	})
}

func httpErr(w http.ResponseWriter) { w.WriteHeader(http.StatusUnauthorized) }

func TestHealthEndpointAdminAndEditor(t *testing.T) {
	m := New(nil, fakeCities{}, fakeFeeds{}, &fakePublishing{}, config.Config{})
	m.engines["city-1"] = &cityState{failures: 1, liveCoverage: ptrF(75)}
	m.disk = &DiskUsage{FreeBytes: 12 * gib, TotalBytes: 100 * gib}
	backup := m.now().Add(-2 * day)
	m.lastBackupAt = &backup
	expires := m.now().Add(60 * day)
	m.certExpires = &expires

	mux := http.NewServeMux()
	m.Routes(mux, asRole)

	get := func(role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/admin/v1/health", nil)
		req.Header.Set("X-Role", role)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	editor := get("editor")
	if editor.Code != http.StatusForbidden {
		t.Fatalf("editor status = %d, want 403", editor.Code)
	}
	var denied map[string]string
	if err := json.NewDecoder(editor.Body).Decode(&denied); err != nil {
		t.Fatal(err)
	}
	if denied["error"] != "Only the city administrator can see the system status." {
		t.Errorf("editor error = %q", denied["error"])
	}

	admin := get("admin")
	if admin.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200", admin.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(admin.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["engine"] != "failing" || body["liveCoverage"] != 75.0 {
		t.Errorf("engine/liveCoverage = %v / %v", body["engine"], body["liveCoverage"])
	}
	disk := body["disk"].(map[string]any)
	if disk["freeGb"] != 12.0 || disk["freePercent"] != 12.0 {
		t.Errorf("disk = %v", disk)
	}
	if body["lastBackupAt"] == nil || body["certificate"].(map[string]any)["expiresAt"] == nil {
		t.Errorf("backup and certificate missing: %v", body)
	}
}

func TestHealthEndpointUnknownCity(t *testing.T) {
	m := New(nil, fakeCities{}, fakeFeeds{}, &fakePublishing{}, config.Config{})
	rep := m.snapshot("city-1")
	if rep.engine != "unknown" || rep.liveCoverage != nil || rep.disk != nil {
		t.Errorf("snapshot of a city never checked = %+v", rep)
	}
}

func TestCityAlertsOnceAfterThreeFailures(t *testing.T) {
	var up atomic.Bool
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if up.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer engine.Close()

	pub := &fakePublishing{active: true}
	m := New(nil, fakeCities{{ID: "city-1", Name: "Sample", EngineURL: engine.URL}}, fakeFeeds{}, pub, config.Config{})
	ctx := context.Background()

	for i := 0; i < 4; i++ {
		m.checkCities(ctx)
	}
	if len(pub.raised) != 1 || len(pub.raised[0]) != 1 || !strings.Contains(pub.raised[0][0], "not responding") {
		t.Fatalf("after four failures raised %q, want one 'not responding' alert", pub.raised)
	}

	up.Store(true)
	m.checkCities(ctx)
	m.checkCities(ctx)
	if len(pub.raised) != 2 || pub.raised[1][0] != "The routing engine is responding again." {
		t.Errorf("after recovery raised %q", pub.raised)
	}
}

func TestPendingPublishIsSkipped(t *testing.T) {
	pub := &fakePublishing{active: true, pending: true}
	m := New(nil, fakeCities{{ID: "city-1", Name: "Sample", EngineURL: "http://127.0.0.1:1"}}, fakeFeeds{}, pub, config.Config{})
	for i := 0; i < 5; i++ {
		m.checkCities(context.Background())
	}
	if len(pub.raised) != 0 || len(m.engines) != 0 {
		t.Errorf("a city being published must not be checked: raised %q, states %d", pub.raised, len(m.engines))
	}
}

func TestLeaderLockAllowsOneCopy(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	first := New(pool, fakeCities{}, fakeFeeds{}, &fakePublishing{}, config.Config{})
	second := New(pool, fakeCities{}, fakeFeeds{}, &fakePublishing{}, config.Config{})
	defer first.releaseLeader()
	defer second.releaseLeader()

	if !first.isLeader(ctx) {
		t.Fatal("the first copy must lead")
	}
	if second.isLeader(ctx) {
		t.Fatal("a second copy must not lead while the first holds the lock")
	}
	first.releaseLeader()
	if !second.isLeader(ctx) {
		t.Error("the second copy must lead once the first has gone")
	}
}

func ptrF(v float64) *float64 { return &v }
