package publishing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
)

// panelFor serves the module's routes as user, who is already signed in.
func panelFor(f *fixture, user *auth.User) http.Handler {
	mux := http.NewServeMux()
	f.m.Routes(mux, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), user)))
		})
	})
	return mux
}

func do(t *testing.T, h http.Handler, method, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Code, strings.TrimSpace(string(body))
}

func TestPanelPublishRollbackAndAlertsAnswerAsTheWebAppExpects(t *testing.T) {
	f := setup(t)
	admin := &auth.User{ID: "a", CityID: f.city, Email: "admin@test.org", Role: auth.RoleAdmin}
	editor := &auth.User{ID: "e", CityID: f.city, Email: "editor@test.org", Role: auth.RoleEditor}
	adminPanel := panelFor(f, admin)
	editorPanel := panelFor(f, editor)

	if code, body := do(t, editorPanel, http.MethodPost, "/admin/v1/publish"); code != http.StatusForbidden || !strings.Contains(body, "You do not have permission to publish") {
		t.Fatalf("editor publish: %d %s", code, body)
	}
	if code, body := do(t, editorPanel, http.MethodPost, "/admin/v1/rollback"); code != http.StatusForbidden || !strings.Contains(body, "You do not have permission for this") {
		t.Fatalf("editor rollback: %d %s", code, body)
	}
	if code, body := do(t, editorPanel, http.MethodGet, "/admin/v1/alerts"); code != http.StatusOK || body != "[]" {
		t.Fatalf("editor alerts: %d %s", code, body)
	}

	if code, body := do(t, adminPanel, http.MethodPost, "/admin/v1/publish"); code != http.StatusConflict || !strings.Contains(body, "first publish must be done from the command line") {
		t.Fatalf("publish without a map: %d %s", code, body)
	}
	if err := f.cities.SetMapPath(f.ctx, f.city, f.mapPath); err != nil {
		t.Fatal(err)
	}
	f.addCheck("bus", feeds.Accepted, nil)

	code, body := do(t, adminPanel, http.MethodPost, "/admin/v1/publish")
	if code != http.StatusOK {
		t.Fatalf("publish: %d %s", code, body)
	}
	var published map[string]any
	if err := json.Unmarshal([]byte(body), &published); err != nil {
		t.Fatal(err)
	}
	if published["status"] != "active" || published["error"] != nil || published["impact"] != nil {
		t.Fatalf("publish answer %v", published)
	}
	if got := published["feeds"].([]any); len(got) != 1 || got[0] != "bus" {
		t.Fatalf("feeds %v", got)
	}
	for _, key := range []string{"excluded", "rejected", "outsidePackage"} {
		if list, ok := published[key].([]any); !ok || list == nil {
			t.Fatalf("%s is not a list: %v", key, published[key])
		}
	}

	if code, body := do(t, adminPanel, http.MethodPost, "/admin/v1/rollback"); code != http.StatusOK || !strings.Contains(body, `"status":"failed"`) || !strings.Contains(body, `"error":"no_previous_release"`) {
		t.Fatalf("rollback with nothing earlier: %d %s", code, body)
	}

	if err := f.m.Raise(f.ctx, f.city, "Test", []string{"Something to look at"}); err != nil {
		t.Fatal(err)
	}
	if err := f.m.RaiseInstall(f.ctx, []string{"The install needs a look"}); err != nil {
		t.Fatal(err)
	}
	code, body = do(t, adminPanel, http.MethodGet, "/admin/v1/alerts")
	if code != http.StatusOK || !strings.Contains(body, "Something to look at") || !strings.Contains(body, "The install needs a look") {
		t.Fatalf("alerts: %d %s", code, body)
	}
}

func TestPanelPublishPublishesApprovedDraftAndKeepsActiveWhenCorrectionsRejected(t *testing.T) {
	f := setup(t)
	f.engine.set(func(e *fakeEngine) { e.feeds = []string{"feed0_", "feed1_"} })
	f.writeRejectingValidator()
	admin := &auth.User{ID: "a", CityID: f.city, Email: "admin@test.org", Role: auth.RoleAdmin}
	bus := f.checkedZip("bus", f.source, "")
	metro := f.checkedZip("metro", feeds.SourceUpload, "s4,Metro,38.43,27.13")
	f.publish()

	// Both rejected drafts have an accepted raw file and an earlier accepted draft in history.
	f.checkedZip("bus", f.source, "s4,Raw,38.44,27.14")
	f.checkedZip("tram", feeds.SourceUpload, "s4,Tram,38.45,27.15")
	for _, name := range []string{"bus", "tram"} {
		draft := f.checkedZip(name, feeds.SourcePanel, "s4,Earlier,38.46,27.16")
		f.editor.unpublished[draft.FeedID] = true
	}
	f.editor.unpublished[metro.FeedID] = true
	f.editor.buildFn = func(_ context.Context, id string) (string, error) {
		return f.correction(id != metro.FeedID), nil
	}

	res, err := f.m.PublishForUser(f.ctx, admin, nil)
	if err != nil || res.Status != StatusActive || !slices.Equal(res.Rejected, []string{"bus", "tram"}) || !slices.Equal(res.Excluded, []string{"tram"}) {
		t.Fatalf("panel result %+v, %v", res, err)
	}
	approved := f.latestCheck("metro")
	if approved.Source != feeds.SourcePanel || approved.SHA256 == metro.SHA256 {
		t.Fatalf("approved %+v", approved)
	}
	f.assertLive(bus, approved)
	if !f.editor.unpublished[bus.FeedID] || !f.editor.unpublished[f.feed("tram")] || f.editor.unpublished[metro.FeedID] {
		t.Fatalf("pending drafts %v", f.editor.unpublished)
	}

	// Concurrent publish lock must reject PublishForUser before running checkCorrected.
	holder, err := f.pool.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(f.ctx, `SELECT pg_advisory_lock($1)`, cityLockKey(f.city)); err != nil {
		t.Fatal(err)
	}
	f.editor.buildFn = func(context.Context, string) (string, error) {
		t.Fatal("Build must not run while another publish holds the city lock")
		return "", nil
	}
	if _, err := f.m.PublishForUser(f.ctx, admin, nil); !errors.Is(err, ErrPublishInProgress) {
		t.Fatalf("concurrent PublishForUser err = %v, want ErrPublishInProgress", err)
	}
}
