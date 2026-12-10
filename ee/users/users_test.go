// Transitloom Enterprise License: see ee/LICENSE.
package users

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

func (f fakeFeeds) ByCity(_ context.Context, cityID string) ([]*feeds.Feed, error) {
	var out []*feeds.Feed
	for _, x := range f.list {
		if x.CityID == cityID {
			out = append(out, x)
		}
	}
	return out, nil
}

// as signs every request in as u, in place of the accounts module's RequireUser.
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

type env struct {
	acc   *accounts.Module
	city  string
	admin *auth.User
	bus   *feeds.Feed
	tram  *feeds.Feed
	mux   *http.ServeMux
}

func setup(t *testing.T, gate httpx.Middleware, actor func(*env) *auth.User) *env {
	t.Helper()
	acc := accounts.New(dbtest.New(t, accounts.Migrations()), nil, nil, config.Config{})
	e := &env{acc: acc, city: ids.New()}
	e.bus = &feeds.Feed{ID: ids.New(), CityID: e.city, Name: "bus"}
	e.tram = &feeds.Feed{ID: ids.New(), CityID: e.city, Name: "tram"}
	if err := acc.CreateUserWithPassword(t.Context(), e.city, "admin@test.org", "dogru-uzun-sifre"); err != nil {
		t.Fatal(err)
	}
	list, _ := acc.Users(t.Context(), e.city)
	e.admin = &auth.User{ID: list[0].ID, CityID: e.city, Email: "admin@test.org", Role: auth.RoleAdmin}
	mod := New(acc, fakeFeeds{list: []*feeds.Feed{e.bus, e.tram}})
	e.mux = http.NewServeMux()
	mod.Routes(e.mux, as(actor(e)), gate)
	return e
}

func (e *env) do(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	return w
}

// audited tells whether the city's account history has an entry for action.
func (e *env) audited(t *testing.T, action string) bool {
	t.Helper()
	rows, err := e.acc.AccountHistory(t.Context(), e.city, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Action == action {
			return true
		}
	}
	return false
}

func adminActor(e *env) *auth.User { return e.admin }

func TestListShowsNamesAndSelf(t *testing.T) {
	e := setup(t, open, adminActor)
	if _, err := e.acc.CreateUser(t.Context(), e.city, "ed@test.org", "editor", []string{e.bus.ID}); err != nil {
		t.Fatal(err)
	}
	w := e.do("GET", "/admin/v1/users", "")
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	var rows []userRow
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Email != "admin@test.org" || !rows[0].Self || rows[1].FeedNames[0] != "bus" || rows[1].Self {
		t.Fatalf("rows: %+v", rows)
	}
}

func TestCreateEditorAndRefusals(t *testing.T) {
	e := setup(t, open, adminActor)

	w := e.do("POST", "/admin/v1/users", `{"email":" Yeni@Test.org ","role":"editor","feedNames":["bus","bus"]}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"password"`) {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if !e.audited(t, "user_created") {
		t.Fatal("creation not recorded")
	}

	for _, tc := range []struct {
		body string
		code int
	}{
		{`{"email":"not-an-email","role":"editor","feedNames":["bus"]}`, http.StatusBadRequest},
		{`{"email":"ok@test.org","role":"owner","feedNames":["bus"]}`, http.StatusBadRequest},
		{`{"email":"ok@test.org","role":"editor","feedNames":[]}`, http.StatusBadRequest},
		{`{"email":"ok@test.org","role":"editor","feedNames":["unknown"]}`, http.StatusBadRequest},
		{`{"email":"yeni@test.org","role":"admin","feedNames":[]}`, http.StatusConflict},
	} {
		if w := e.do("POST", "/admin/v1/users", tc.body); w.Code != tc.code {
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body)
		}
	}
}

func TestEditorIsForbiddenAndNoLicenseIsRequired(t *testing.T) {
	editor := func(e *env) *auth.User {
		return &auth.User{ID: ids.New(), CityID: e.city, Email: "x@test.org", Role: auth.RoleEditor, FeedIDs: []string{e.bus.ID}}
	}
	e := setup(t, open, editor)
	if w := e.do("GET", "/admin/v1/users", ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor list: %d", w.Code)
	}

	unlicensed := setup(t, closed, adminActor)
	w := unlicensed.do("GET", "/admin/v1/users", "")
	if w.Code != http.StatusForbidden || w.Body.String() != "{\"error\":\"license_required\"}\n" {
		t.Fatalf("unlicensed: %d %s", w.Code, w.Body)
	}
}

func TestChangeAndResetRules(t *testing.T) {
	e := setup(t, open, adminActor)
	created, err := e.acc.CreateUser(t.Context(), e.city, "deg@test.org", "admin", nil)
	if err != nil || created == "" {
		t.Fatal(err)
	}
	list, _ := e.acc.Users(t.Context(), e.city)
	var other string
	for _, a := range list {
		if a.Email == "deg@test.org" {
			other = a.ID
		}
	}

	if w := e.do("PUT", "/admin/v1/users/"+e.admin.ID, `{"role":"admin","feedNames":[],"disabled":true}`); w.Code != http.StatusBadRequest {
		t.Fatalf("self change: %d", w.Code)
	}
	if w := e.do("POST", "/admin/v1/users/"+e.admin.ID+"/password", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("self reset: %d", w.Code)
	}
	if w := e.do("PUT", "/admin/v1/users/"+other, `{"role":"editor","feedNames":["tram"],"disabled":false}`); w.Code != http.StatusNoContent {
		t.Fatalf("demote: %d %s", w.Code, w.Body)
	}
	if w := e.do("PUT", "/admin/v1/users/"+other, `{"role":"editor","feedNames":["tram"],"disabled":true}`); w.Code != http.StatusNoContent {
		t.Fatalf("close: %d %s", w.Code, w.Body)
	}
	for _, action := range []string{"user_changed", "user_disabled"} {
		if !e.audited(t, action) {
			t.Fatalf("missing %s", action)
		}
	}
	if w := e.do("PUT", "/admin/v1/users/"+ids.New(), `{"role":"admin","feedNames":[],"disabled":false}`); w.Code != http.StatusNotFound {
		t.Fatalf("unknown user: %d", w.Code)
	}
	if w := e.do("POST", "/admin/v1/users/"+other+"/password", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "password") {
		t.Fatalf("reset: %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/admin/v1/users/not-a-uuid/password", ""); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
}
