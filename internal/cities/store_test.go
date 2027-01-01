package cities

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/austeralabs/transitloom/internal/platform/dbtest"
)

func TestStoreAndKeys(t *testing.T) {
	ctx := context.Background()
	licensed := false
	s := NewStore(dbtest.New(t, Migrations()), func(context.Context) bool { return licensed })

	c, key, err := s.Create(ctx, " Örnekşehir ", "http://engine:8080/", []Mode{Bus, Subway})
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Örnekşehir" || c.EngineURL != "http://engine:8080" || len(c.AllowedModes) != 2 || c.PublishedModes != nil || c.RequestsPerMinute != DefaultRequestsPerMinute {
		t.Fatalf("created %+v", c)
	}
	if _, _, err := s.Create(ctx, "Ankara", "http://e", []Mode{Bus}); !errors.Is(err, ErrLicense) {
		t.Fatalf("second city without license: %v", err)
	}
	licensed = true
	if _, _, err := s.Create(ctx, "Örnekşehir", "http://e", []Mode{Bus}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("same name: %v", err)
	}
	other, _, err := s.Create(ctx, "Ankara", "http://e", []Mode{Bus})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetHost(ctx, c.ID, "Harita.Example.org"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHost(ctx, other.ID, "harita.example.org"); !errors.Is(err, ErrHostTaken) {
		t.Fatalf("taken host: %v", err)
	}

	if err := s.SetHost(ctx, other.ID, ""); err != nil {
		t.Fatal(err)
	}
	if o, _ := s.ByID(ctx, other.ID); o.SiteHost != "" {
		t.Fatalf("host not cleared: %q", o.SiteHost)
	}

	g := NewGatekeeper(s, nil)
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(From(r.Context()).Name)) })
	call := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/v1/info", nil)
		r.Host = "harita.example.org"
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		w := httptest.NewRecorder()
		g.RequireKey(ok).ServeHTTP(w, r)
		return w
	}
	if w := call(key); w.Code != 200 || w.Body.String() != "Örnekşehir" {
		t.Fatalf("valid key: %d %s", w.Code, w.Body)
	}
	if w := call(""); w.Code != 401 {
		t.Fatalf("no key on the city's host: %d", w.Code)
	}
	if w := call(GenerateKey()); w.Code != 401 {
		t.Fatalf("unknown key: %d", w.Code)
	}
	newKey, err := s.RotateKey(ctx, "Örnekşehir")
	if err != nil {
		t.Fatal(err)
	}
	if w := call(key); w.Code != 401 {
		t.Fatalf("old key after rotation: %d", w.Code)
	}
	if w := call(newKey); w.Code != 200 {
		t.Fatalf("new key: %d", w.Code)
	}

	if err := s.SetEngine(ctx, c.ID, "http://engine-2:8080/", []Mode{Bus}, nil, []string{"feed0_R1"}); err != nil {
		t.Fatal(err)
	}
	c, _ = s.ByHost(ctx, "HARITA.example.org")
	if c.EngineURL != "http://engine-2:8080" || len(c.PublishedModes) != 1 || len(c.ApproximateRoutes) != 1 || c.CarRoutes == nil {
		t.Fatalf("after SetEngine %+v", c)
	}
	if err := s.SetLimit(ctx, "Yok", 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown city: %v", err)
	}
}
