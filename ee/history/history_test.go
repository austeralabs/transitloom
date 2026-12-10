// Transitloom Enterprise License: see ee/LICENSE.
package history

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/austeralabs/transitloom/internal/accounts"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/license"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

type fakeFeeds struct{ list []*feeds.Feed }

func (f fakeFeeds) ByID(_ context.Context, id string) (*feeds.Feed, error) {
	for _, x := range f.list {
		if x.ID == id {
			return x, nil
		}
	}
	return nil, feeds.ErrNotFound
}

func as(u *auth.User) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		})
	}
}

func open(next http.Handler) http.Handler { return next }

func closed(http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { license.Required(w) })
}

func TestHistoryVisibility(t *testing.T) {
	acc := accounts.New(dbtest.New(t, accounts.Migrations()), nil, nil, config.Config{})
	city, otherCity := ids.New(), ids.New()
	bus := &feeds.Feed{ID: ids.New(), CityID: city, Name: "bus"}
	tram := &feeds.Feed{ID: ids.New(), CityID: city, Name: "tram"}
	foreign := &feeds.Feed{ID: ids.New(), CityID: otherCity, Name: "foreign"}
	ctx := t.Context()
	if err := acc.Record(ctx, city, "bus@test.org", &bus.ID, "edit_stops", "s2", map[string]string{"name": "Yeni"}); err != nil {
		t.Fatal(err)
	}
	if err := acc.Record(ctx, city, "bus@test.org", &tram.ID, "edit_stops", "s9", nil); err != nil {
		t.Fatal(err)
	}
	if err := acc.Record(ctx, city, "admin@test.org", nil, "user_created", "x@test.org", nil); err != nil {
		t.Fatal(err)
	}
	if err := acc.Record(ctx, otherCity, "z@test.org", &foreign.ID, "edit_stops", "s1", nil); err != nil {
		t.Fatal(err)
	}

	store := fakeFeeds{list: []*feeds.Feed{bus, tram, foreign}}
	editor := &auth.User{ID: ids.New(), CityID: city, Email: "bus@test.org", Role: auth.RoleEditor, FeedIDs: []string{bus.ID}}
	admin := &auth.User{ID: ids.New(), CityID: city, Email: "admin@test.org", Role: auth.RoleAdmin}

	serve := func(u *auth.User, gate httpx.Middleware, path string) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		New(acc, store).Routes(mux, as(u), gate)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}

	w := serve(editor, open, "/admin/v1/feeds/"+bus.ID+"/history")
	var rows []struct {
		User    string  `json:"user"`
		Action  string  `json:"action"`
		Target  *string `json:"target"`
		Details *string `json:"details"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || w.Code != http.StatusOK || len(rows) != 1 {
		t.Fatalf("own feed: %d %s", w.Code, w.Body)
	}
	if rows[0].User != "bus@test.org" || rows[0].Action != "edit_stops" || *rows[0].Target != "s2" || rows[0].Details == nil {
		t.Fatalf("row: %+v", rows[0])
	}

	for _, id := range []string{tram.ID, foreign.ID, ids.New(), "not-a-uuid"} {
		if w := serve(editor, open, "/admin/v1/feeds/"+id+"/history"); w.Code != http.StatusNotFound {
			t.Fatalf("feed %s for editor: %d", id, w.Code)
		}
	}
	if w := serve(admin, open, "/admin/v1/feeds/"+tram.ID+"/history"); w.Code != http.StatusOK {
		t.Fatalf("admin feed: %d", w.Code)
	}
	if w := serve(admin, open, "/admin/v1/feeds/"+foreign.ID+"/history"); w.Code != http.StatusNotFound {
		t.Fatalf("admin reading another city's feed: %d", w.Code)
	}

	if w := serve(admin, open, "/admin/v1/users/history"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "user_created") {
		t.Fatalf("account history: %d %s", w.Code, w.Body)
	}
	if w := serve(editor, open, "/admin/v1/users/history"); w.Code != http.StatusForbidden {
		t.Fatalf("editor account history: %d", w.Code)
	}
	if w := serve(admin, closed, "/admin/v1/users/history"); w.Code != http.StatusForbidden || w.Body.String() != "{\"error\":\"license_required\"}\n" {
		t.Fatalf("unlicensed: %d %s", w.Code, w.Body)
	}
}
