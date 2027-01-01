// Transitloom Enterprise License: see ee/LICENSE.
package approval

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/austeralabs/transitloom/internal/accounts"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/publishing"
)

// fakeEditing holds the city's unpublished feeds; a publish sends them all out.
type fakeEditing struct {
	unpublished []*feeds.Feed
	mapPath     string
	published   int
	keepDraft   bool
}

func (f *fakeEditing) Unpublished(context.Context, string) ([]*feeds.Feed, error) {
	return f.unpublished, nil
}

func (f *fakeEditing) PublishForUser(ctx context.Context, _ *auth.User, onActive func(context.Context, *publishing.Release) error) (*publishing.PanelResult, error) {
	if f.mapPath == "" {
		return nil, publishing.ErrNoMap
	}
	f.published++
	release := &publishing.Release{ID: ids.New(), Status: publishing.StatusActive}
	names := []string{}
	for _, x := range f.unpublished {
		release.Feeds = append(release.Feeds, publishing.ReleaseFeed{Name: x.Name})
		names = append(names, x.Name)
	}
	if !f.keepDraft {
		f.unpublished = nil
	}
	if err := onActive(ctx, release); err != nil {
		return nil, err
	}
	return &publishing.PanelResult{Status: release.Status, Feeds: names, Excluded: []string{}, Rejected: []string{}, OutsidePackage: []string{}}, nil
}

type fakeFeeds struct{ list []*feeds.Feed }

func (f fakeFeeds) Names(_ context.Context, feedIDs []string) ([]string, error) {
	var out []string
	for _, x := range f.list {
		for _, id := range feedIDs {
			if x.ID == id {
				out = append(out, x.Name)
			}
		}
	}
	return out, nil
}

func as(u *auth.User) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		})
	}
}

func open(next http.Handler) http.Handler { return next }

type env struct {
	acc     *accounts.Module
	editing *fakeEditing
	city    string
	admin   *auth.User
	busEd   *auth.User
	tramEd  *auth.User
	bus     *feeds.Feed
	tram    *feeds.Feed
	mod     *Module
}

func setup(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t, accounts.Migrations(), Migrations())
	e := &env{
		acc:     accounts.New(pool, nil, nil, config.Config{}),
		editing: &fakeEditing{mapPath: "city.map"},
		city:    ids.New(),
	}
	e.bus = &feeds.Feed{ID: ids.New(), CityID: e.city, Name: "bus"}
	e.tram = &feeds.Feed{ID: ids.New(), CityID: e.city, Name: "tram"}
	e.editing.unpublished = []*feeds.Feed{e.bus}
	e.mod = New(pool, e.acc, fakeFeeds{list: []*feeds.Feed{e.bus, e.tram}}, e.editing, e.editing)

	if err := e.acc.CreateUserWithPassword(t.Context(), e.city, "admin@test.org", "dogru-uzun-sifre"); err != nil {
		t.Fatal(err)
	}
	e.admin = &auth.User{ID: ids.New(), CityID: e.city, Email: "admin@test.org", Role: auth.RoleAdmin}
	e.busEd = &auth.User{ID: ids.New(), CityID: e.city, Email: "bus@test.org", Role: auth.RoleEditor, FeedIDs: []string{e.bus.ID}}
	e.tramEd = &auth.User{ID: ids.New(), CityID: e.city, Email: "tram@test.org", Role: auth.RoleEditor, FeedIDs: []string{e.tram.ID}}
	return e
}

func (e *env) serve(u *auth.User, method, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	e.mod.Routes(mux, as(u), open)
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func requestID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var row requestRow
	if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil || w.Code != http.StatusOK {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	return row.ID
}

func TestRequestNeedsUnpublishedChangesAndNoteLimit(t *testing.T) {
	e := setup(t)
	if w := e.serve(e.tramEd, "POST", "/admin/v1/publish-requests", `{"note":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("no changes for tram: %d %s", w.Code, w.Body)
	}
	long := strings.Repeat("a", 501)
	if w := e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{"note":"`+long+`"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("long note: %d", w.Code)
	}

	w := e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{"note":"Kış tarifesi hazır"}`)
	id := requestID(t, w)
	var row requestRow
	_ = json.Unmarshal(w.Body.Bytes(), &row)
	if row.Status != "pending" || len(row.Feeds) != 1 || row.Feeds[0] != "bus" {
		t.Fatalf("row: %+v", row)
	}
	if requestID(t, e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{"note":"Düzeltildi"}`)) != id {
		t.Fatal("a second request should replace the open one")
	}
}

func TestListShowsEditorsTheirOwnAndAdminsAll(t *testing.T) {
	e := setup(t)
	e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{"note":"x"}`)

	var busRows, tramRows, adminRows []requestRow
	_ = json.Unmarshal(e.serve(e.busEd, "GET", "/admin/v1/publish-requests", "").Body.Bytes(), &busRows)
	_ = json.Unmarshal(e.serve(e.tramEd, "GET", "/admin/v1/publish-requests", "").Body.Bytes(), &tramRows)
	_ = json.Unmarshal(e.serve(e.admin, "GET", "/admin/v1/publish-requests", "").Body.Bytes(), &adminRows)
	if len(busRows) != 1 || len(tramRows) != 0 || len(adminRows) != 1 {
		t.Fatalf("bus %d, tram %d, admin %d", len(busRows), len(tramRows), len(adminRows))
	}
}

func TestEditorsCannotDecideAndAdminReturnsThenApproves(t *testing.T) {
	e := setup(t)
	id := requestID(t, e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{"note":"Erken"}`))

	if w := e.serve(e.busEd, "POST", "/admin/v1/publish-requests/"+id+"/approve", ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor approve: %d", w.Code)
	}
	if w := e.serve(e.busEd, "POST", "/admin/v1/publish-requests/"+id+"/reject", `{"note":"Hayır"}`); w.Code != http.StatusForbidden {
		t.Fatalf("editor reject: %d", w.Code)
	}
	if w := e.serve(e.admin, "POST", "/admin/v1/publish-requests/"+id+"/reject", `{"note":" "}`); w.Code != http.StatusBadRequest {
		t.Fatalf("blank note: %d", w.Code)
	}
	if w := e.serve(e.admin, "POST", "/admin/v1/publish-requests/"+id+"/reject", `{"note":"Durak adını kontrol edin"}`); w.Code != http.StatusNoContent {
		t.Fatalf("reject: %d %s", w.Code, w.Body)
	}
	var rows []requestRow
	_ = json.Unmarshal(e.serve(e.busEd, "GET", "/admin/v1/publish-requests", "").Body.Bytes(), &rows)
	if len(rows) != 1 || rows[0].Status != "rejected" || rows[0].ReviewNote == nil || *rows[0].ReviewNote != "Durak adını kontrol edin" {
		t.Fatalf("after reject: %+v", rows)
	}

	id = requestID(t, e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{"note":"Düzeltildi"}`))
	w := e.serve(e.admin, "POST", "/admin/v1/publish-requests/"+id+"/approve", "")
	var result publishing.PanelResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK || result.Status != "active" || len(result.Feeds) != 1 || result.Feeds[0] != "bus" {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	if e.editing.published != 1 {
		t.Fatalf("publishes = %d", e.editing.published)
	}
	if w := e.serve(e.admin, "POST", "/admin/v1/publish-requests/"+id+"/approve", ""); w.Code != http.StatusConflict {
		t.Fatalf("second approve: %d", w.Code)
	}
	if w := e.serve(e.admin, "POST", "/admin/v1/publish-requests/"+ids.New()+"/reject", `{"note":"x"}`); w.Code != http.StatusNotFound {
		t.Fatalf("unknown request: %d", w.Code)
	}

	audit, _ := e.acc.AccountHistory(t.Context(), e.city, 50)
	actions := map[string]bool{}
	for _, a := range audit {
		actions[a.Action] = true
	}
	for _, want := range []string{"publish_requested", "publish_rejected", "publish_approved"} {
		if !actions[want] {
			t.Fatalf("missing audit %s: %v", want, actions)
		}
	}
}

func TestApproveWithoutMapFileConflicts(t *testing.T) {
	e := setup(t)
	id := requestID(t, e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{"note":"x"}`))
	e.editing.mapPath = ""
	if w := e.serve(e.admin, "POST", "/admin/v1/publish-requests/"+id+"/approve", ""); w.Code != http.StatusConflict {
		t.Fatalf("no map: %d %s", w.Code, w.Body)
	}
}

func TestFallbackFileDoesNotApprovePendingChanges(t *testing.T) {
	e := setup(t)
	id := requestID(t, e.serve(e.busEd, "POST", "/admin/v1/publish-requests", `{}`))
	e.editing.keepDraft = true
	w := e.serve(e.admin, "POST", "/admin/v1/publish-requests/"+id+"/approve", "")
	if w.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	row, err := e.mod.get(t.Context(), e.city, id)
	if err != nil || row.Status != pending {
		t.Fatalf("request %+v, %v", row, err)
	}
	history, err := e.acc.AccountHistory(t.Context(), e.city, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range history {
		if entry.Action == "publish_approved" {
			t.Fatal("logged approval for an unpublished draft")
		}
	}
}
