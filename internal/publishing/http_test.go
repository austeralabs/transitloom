package publishing

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/transitloom/transitloom/internal/feeds"
	"github.com/transitloom/transitloom/internal/platform/auth"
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
