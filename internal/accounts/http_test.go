package accounts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

const password = "dogru-uzun-sifre"

func routes(m *Module) *http.ServeMux {
	mux := http.NewServeMux()
	m.Routes(mux)
	return mux
}

func call(mux http.Handler, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

// sessionOf signs in and returns the session cookie the login answered with.
func sessionOf(t *testing.T, mux http.Handler, email, pw string) *http.Cookie {
	t.Helper()
	w := call(mux, "POST", "/admin/v1/login", `{"email":"`+email+`","password":"`+pw+`"}`)
	if w.Code != http.StatusNoContent {
		t.Fatalf("login %s: %d %s", email, w.Code, w.Body)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == CookieName {
			return c
		}
	}
	t.Fatal("login set no session cookie")
	return nil
}

func TestSignInCookieAndSignOut(t *testing.T) {
	m, _ := newModule(t)
	mux := routes(m)
	if err := m.CreateUserWithPassword(t.Context(), ids.New(), "a@test.org", password); err != nil {
		t.Fatal(err)
	}

	w := call(mux, "POST", "/admin/v1/login", `{"email":"A@test.org","password":"`+password+`"}`)
	c := w.Result().Cookies()[0]
	if w.Code != http.StatusNoContent || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge != 43200 {
		t.Fatalf("login answer %d, cookie %+v", w.Code, c)
	}

	me := call(mux, "GET", "/admin/v1/me", "", c)
	var body struct {
		Email     string   `json:"email"`
		Role      string   `json:"role"`
		CityName  string   `json:"cityName"`
		FeedNames []string `json:"feedNames"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &body); err != nil || me.Code != http.StatusOK || body.Email != "a@test.org" || body.Role != auth.RoleAdmin || body.CityName != "Örnekşehir" || body.FeedNames == nil {
		t.Fatalf("me: %d %s", me.Code, me.Body)
	}

	if w := call(mux, "POST", "/admin/v1/logout", "", c); w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", w.Code)
	}
	if w := call(mux, "GET", "/admin/v1/me", "", c); w.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", w.Code)
	}
}

func TestWrongPasswordAnswers401WithMessage(t *testing.T) {
	m, _ := newModule(t)
	mux := routes(m)
	if err := m.CreateUserWithPassword(t.Context(), ids.New(), "b@test.org", password); err != nil {
		t.Fatal(err)
	}
	w := call(mux, "POST", "/admin/v1/login", `{"email":"b@test.org","password":"yanlis-sifre-x"}`)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Wrong email or password") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := call(mux, "POST", "/admin/v1/login", `not json`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad body: %d", w.Code)
	}
}

func TestRequireUserAnswers401WithoutSession(t *testing.T) {
	m, _ := newModule(t)
	mux := routes(m)
	bogus := &http.Cookie{Name: CookieName, Value: "not-a-session"}
	for _, route := range []string{"GET /admin/v1/me", "POST /admin/v1/logout", "POST /admin/v1/password", "GET /admin/v1/domain", "PUT /admin/v1/domain"} {
		parts := strings.SplitN(route, " ", 2)
		if w := call(mux, parts[0], parts[1], ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s without session: %d", route, w.Code)
		}
		if w := call(mux, parts[0], parts[1], "", bogus); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s with unknown token: %d", route, w.Code)
		}
	}
}

func TestPasswordChange(t *testing.T) {
	m, _ := newModule(t)
	mux := routes(m)
	if err := m.CreateUserWithPassword(t.Context(), ids.New(), "c@test.org", password); err != nil {
		t.Fatal(err)
	}
	c := sessionOf(t, mux, "c@test.org", password)

	if w := call(mux, "POST", "/admin/v1/password", `{"current":"`+password+`","replacement":"kisa"}`, c); w.Code != http.StatusBadRequest {
		t.Fatalf("short replacement: %d", w.Code)
	}
	if w := call(mux, "POST", "/admin/v1/password", `{"current":"yanlis-sifre-x","replacement":"yeni-uzun-sifre"}`, c); w.Code != http.StatusBadRequest {
		t.Fatalf("wrong current: %d", w.Code)
	}
	if w := call(mux, "POST", "/admin/v1/password", `{"current":"`+password+`","replacement":"yeni-uzun-sifre"}`, c); w.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", w.Code, w.Body)
	}
	if w := call(mux, "GET", "/admin/v1/me", "", c); w.Code != http.StatusUnauthorized {
		t.Fatalf("old session after change: %d", w.Code)
	}
	if w := call(mux, "POST", "/admin/v1/login", `{"email":"c@test.org","password":"`+password+`"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("old password after change: %d", w.Code)
	}
	sessionOf(t, mux, "c@test.org", "yeni-uzun-sifre")

	var n int
	if err := m.pool.QueryRow(t.Context(), `SELECT count(*) FROM accounts.audit WHERE action = 'password_changed'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows %d, %v", n, err)
	}
}

func TestEditorCannotBindADomain(t *testing.T) {
	m, _ := newModule(t)
	mux := routes(m)
	city := ids.New()
	if _, err := m.CreateUser(t.Context(), city, "ed@test.org", auth.RoleEditor, []string{ids.New()}); err != nil {
		t.Fatal(err)
	}
	pw, err := m.ResetPassword(t.Context(), "ed@test.org")
	if err != nil {
		t.Fatal(err)
	}
	c := sessionOf(t, mux, "ed@test.org", pw)
	for _, method := range []string{"GET", "PUT"} {
		w := call(mux, method, "/admin/v1/domain", `{"host":"harita.example.org"}`, c)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "city administrator") {
			t.Fatalf("editor %s: %d %s", method, w.Code, w.Body)
		}
	}
}

func TestDomainValidationAndBinding(t *testing.T) {
	m, fc := newModule(t)
	mux := routes(m)
	city := ids.New()
	if err := m.CreateUserWithPassword(t.Context(), city, "admin@test.org", password); err != nil {
		t.Fatal(err)
	}
	c := sessionOf(t, mux, "admin@test.org", password)

	show := func() string {
		w := call(mux, "GET", "/admin/v1/domain", "", c)
		var st struct {
			Host *string `json:"host"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK {
			t.Fatalf("show domain: %d %s", w.Code, w.Body)
		}
		if st.Host == nil {
			return ""
		}
		return *st.Host
	}
	if show() != "" {
		t.Fatal("a new city has a domain")
	}

	for _, host := range []string{"10.0.0.1", "", "localhost"} {
		if w := call(mux, "PUT", "/admin/v1/domain", `{"host":"`+host+`"}`, c); w.Code != http.StatusBadRequest {
			t.Fatalf("host %q: %d", host, w.Code)
		}
	}
	if w := call(mux, "PUT", "/admin/v1/domain", `{"host":"nodns.example.org"}`, c); w.Code != http.StatusBadRequest {
		t.Fatalf("no DNS record: %d", w.Code)
	}
	// A failed first bind leaves no host behind.
	if w := call(mux, "PUT", "/admin/v1/domain", `{"host":"kapali.example.org"}`, c); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unreachable first bind: %d", w.Code)
	}
	if show() != "" || fc.hosts[city] != "" {
		t.Fatal("a failed first bind left a host")
	}

	w := call(mux, "PUT", "/admin/v1/domain", `{"host":"Harita.Example.org"}`, c)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"host":"harita.example.org"`) {
		t.Fatalf("bind: %d %s", w.Code, w.Body)
	}
	if show() != "harita.example.org" || fc.hosts[city] != "harita.example.org" {
		t.Fatal("the bound domain is not stored")
	}
	// A change that does not answer leaves the bound host in place.
	if w := call(mux, "PUT", "/admin/v1/domain", `{"host":"kapali.example.org"}`, c); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unreachable: %d", w.Code)
	}
	if show() != "harita.example.org" {
		t.Fatal("an unreachable domain replaced the bound one")
	}
	// The institution's own certificate skips the reachability check.
	if w := call(mux, "PUT", "/admin/v1/domain", `{"host":"kapali.example.org","ownCertificate":true}`, c); w.Code != http.StatusOK {
		t.Fatalf("own certificate: %d %s", w.Code, w.Body)
	}
	var details string
	if err := m.pool.QueryRow(t.Context(), `SELECT details::text FROM accounts.audit WHERE action = 'domain_changed'`).Scan(&details); err != nil || !strings.Contains(details, `"previous"`) {
		t.Fatalf("audit %q, %v", details, err)
	}
}

type fakeFeeds map[string]string

func (f fakeFeeds) Names(_ context.Context, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		out = append(out, f[id])
	}
	return out, nil
}

func TestMeShowsFeedNames(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	feed := ids.New()
	m.feeds = fakeFeeds{feed: "Otobüs"}
	mux := routes(m)
	if _, err := m.CreateUser(ctx, ids.New(), "ed2@test.org", auth.RoleEditor, []string{feed}); err != nil {
		t.Fatal(err)
	}
	pw, err := m.ResetPassword(ctx, "ed2@test.org")
	if err != nil {
		t.Fatal(err)
	}
	c := sessionOf(t, mux, "ed2@test.org", pw)
	w := call(mux, "GET", "/admin/v1/me", "", c)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"feedNames":["Otobüs"]`) {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
}
