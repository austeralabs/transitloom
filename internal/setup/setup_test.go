package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
)

const (
	testToken = "test-setup-token"
	testHost  = "harita.test"
	testMap   = "https://maps.test/turkey.osm.pbf"
)

const testIndex = `{"features":[
  {"properties":{"id":"europe","urls":{"pbf":"https://x/europe.pbf"}},"geometry":{"type":"MultiPolygon","coordinates":[[[[0,0],[40,0],[40,60],[0,60],[0,0]]]]}},
  {"properties":{"id":"germany","parent":"europe","urls":{"pbf":"https://x/germany.pbf"}},"geometry":{"type":"MultiPolygon","coordinates":[[[[5,45],[15,45],[15,55],[5,55],[5,45]]]]}},
  {"properties":{"id":"bayern","parent":"germany","urls":{"pbf":"https://x/bayern.pbf"}},"geometry":{"type":"MultiPolygon","coordinates":[[[[9,47],[14,47],[14,50],[9,50],[9,47]],[[11,48],[12,48],[12,49],[11,49],[11,48]]]]}},
  {"properties":{"id":"no-geometry","urls":{"pbf":"https://x/none.pbf"}},"geometry":null}
]}`

// fakeWorld is the internet the wizard talks to: place search, the region index and the map file.
type fakeWorld struct {
	srv *httptest.Server
	mu  sync.Mutex
	// mapCode is what the map file answers; searchQuery is the last place search's query string.
	mapCode     int
	searchQuery string
}

func newFakeWorld(t *testing.T) *fakeWorld {
	w := &fakeWorld{mapCode: http.StatusOK}
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.searchQuery = r.URL.RawQuery
		w.mu.Unlock()
		io.WriteString(rw, `[{"name":"Berlin","display_name":"Berlin, Deutschland","lat":"52.5","lon":"13.4"}]`)
	})
	mux.HandleFunc("/index-v1.json", func(rw http.ResponseWriter, r *http.Request) { io.WriteString(rw, testIndex) })
	mux.HandleFunc("/turkey.osm.pbf", func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		code := w.mapCode
		w.mu.Unlock()
		rw.WriteHeader(code)
		if code == http.StatusOK {
			io.WriteString(rw, "map")
		}
	})
	w.srv = httptest.NewServer(mux)
	t.Cleanup(w.srv.Close)
	return w
}

func (w *fakeWorld) setMapCode(code int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.mapCode = code
}

func (w *fakeWorld) lastSearch() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.searchQuery
}

// routeTo sends requests for maps.test to the fake world, which speaks plain HTTP.
type routeTo struct{ host string }

func (r routeTo) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "maps.test" {
		req = req.Clone(req.Context())
		req.URL.Scheme = "http"
		req.URL.Host = r.host
		req.Host = r.host
	}
	return http.DefaultTransport.RoundTrip(req)
}

type fakeAccounts struct {
	mu    sync.Mutex
	users []fakeUser
}

type fakeUser struct{ cityID, email, password string }

func (a *fakeAccounts) AnyUsers(_ context.Context, cityID string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, u := range a.users {
		if u.cityID == cityID {
			return true, nil
		}
	}
	return false, nil
}

func (a *fakeAccounts) CreateUserWithPassword(_ context.Context, cityID, email, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.users = append(a.users, fakeUser{cityID, email, password})
	return nil
}

func (a *fakeAccounts) list() []fakeUser {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]fakeUser(nil), a.users...)
}

// fakeOsmium is a script that writes "extracted" to the -o file, as osmium would write its output.
func fakeOsmium(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "osmium.sh")
	script := "#!/bin/sh\nout=\"\"\nwhile [ \"$#\" -gt 0 ]; do\n  if [ \"$1\" = \"-o\" ]; then out=\"$2\"; fi\n  shift\ndone\nprintf 'extracted' > \"$out\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

type fixture struct {
	t        *testing.T
	cfg      config.Config
	cities   *cities.Store
	accounts *fakeAccounts
	world    *fakeWorld
	server   *httptest.Server
	token    string // sent as the setup token; empty sends none
}

// newFixture starts the wizard with a fresh database; edit may change the config first.
func newFixture(t *testing.T, edit func(*config.Config)) *fixture {
	t.Helper()
	store := cities.NewStore(dbtest.New(t, cities.Migrations()), nil)
	world := newFakeWorld(t)
	cfg := config.Config{SetupToken: testToken, SiteHost: testHost, DataDir: t.TempDir()}
	if edit != nil {
		edit(&cfg)
	}
	accounts := &fakeAccounts{}
	m := New(cfg, store, accounts)
	m.HTTP = &http.Client{Transport: routeTo{host: strings.TrimPrefix(world.srv.URL, "http://")}}
	m.IndexURL = world.srv.URL + "/index-v1.json"
	m.SearchURL = world.srv.URL + "/search"
	m.OsmiumPath = fakeOsmium(t)
	mux := http.NewServeMux()
	m.Routes(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &fixture{t: t, cfg: cfg, cities: store, accounts: accounts, world: world, server: server, token: testToken}
}

func (f *fixture) send(method, path string, body any) (int, []byte) {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, f.server.URL+path, reader)
	if err != nil {
		f.t.Fatal(err)
	}
	if f.token != "" {
		req.Header.Set(tokenHeader, f.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func (f *fixture) status() setupStatus {
	f.t.Helper()
	code, body := f.send(http.MethodGet, "/setup/v1/status", nil)
	if code != http.StatusOK {
		f.t.Fatalf("status: %d %s", code, body)
	}
	var st setupStatus
	if err := json.Unmarshal(body, &st); err != nil {
		f.t.Fatal(err)
	}
	return st
}

// waitFor polls the status until the map reaches want.
func (f *fixture) waitFor(want mapState) setupStatus {
	f.t.Helper()
	for range 300 {
		st := f.status()
		if st.Map.State == want {
			return st
		}
		time.Sleep(100 * time.Millisecond)
	}
	f.t.Fatalf("the map did not reach %q", want)
	return setupStatus{}
}

func (f *fixture) cityList() []*cities.City {
	f.t.Helper()
	list, err := f.cities.List(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return list
}

func (f *fixture) marker() string { return filepath.Join(f.cfg.MapsDir(), finishedMarker) }

func validCity(name string) map[string]any {
	if name == "" {
		name = "Örnekşehir"
	}
	return map[string]any{"city": name, "latitude": 45.6789, "longitude": 12.3456, "mapUrl": testMap}
}

// readyInstall creates the city, the administrator and waits for the map.
func (f *fixture) readyInstall() {
	f.t.Helper()
	if code, body := f.send(http.MethodPost, "/setup/v1/city", validCity("")); code != http.StatusNoContent {
		f.t.Fatalf("city: %d %s", code, body)
	}
	if code, body := f.send(http.MethodPost, "/setup/v1/account", map[string]any{"email": "ayse@kent.gov.tr", "password": "yeterince-uzun-sifre"}); code != http.StatusNoContent {
		f.t.Fatalf("account: %d %s", code, body)
	}
	f.waitFor(stateReady)
}

func TestMissingOrWrongTokenIsUnauthorized(t *testing.T) {
	f := newFixture(t, nil)
	f.token = ""
	if code, _ := f.send(http.MethodGet, "/setup/v1/status", nil); code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", code)
	}
	f.token = "guess"
	if code, _ := f.send(http.MethodGet, "/setup/v1/status", nil); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", code)
	}
	if code, _ := f.send(http.MethodPost, "/setup/v1/finish", nil); code != http.StatusUnauthorized {
		t.Fatalf("finish with wrong token: %d", code)
	}
	if exists(f.marker()) {
		t.Fatal("finished marker written without the token")
	}
}

func TestUnsetTokenClosesTheWizard(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.SetupToken = "" })
	if code, _ := f.send(http.MethodGet, "/setup/v1/status", nil); code != http.StatusNotFound {
		t.Fatalf("unset token: %d", code)
	}
}

func TestFinishedWizardIsClosedForGood(t *testing.T) {
	f := newFixture(t, nil)
	f.readyInstall()

	if code, body := f.send(http.MethodPost, "/setup/v1/finish", nil); code != http.StatusNoContent {
		t.Fatalf("finish: %d %s", code, body)
	}
	if code, _ := f.send(http.MethodGet, "/setup/v1/status", nil); code != http.StatusNotFound {
		t.Fatalf("status after finish: %d", code)
	}
	if code, _ := f.send(http.MethodPost, "/setup/v1/city", validCity("Bursa")); code != http.StatusNotFound {
		t.Fatalf("city after finish: %d", code)
	}
}

func TestBadCityInputIsRefusedAndNothingIsCreated(t *testing.T) {
	f := newFixture(t, nil)
	bad := []map[string]any{
		{"city": "", "latitude": 45.6, "longitude": 12.3, "mapUrl": testMap},
		{"city": strings.Repeat("k", 201), "latitude": 45.6, "longitude": 12.3, "mapUrl": testMap},
		{"city": "Örnekşehir", "latitude": 91.0, "longitude": 12.3, "mapUrl": testMap},
		{"city": "Örnekşehir", "latitude": 45.6, "longitude": 181.0, "mapUrl": testMap},
		{"city": "Örnekşehir", "latitude": 45.6, "mapUrl": testMap},
		{"city": "Örnekşehir", "latitude": 45.6, "longitude": 12.3, "mapUrl": "http://maps.test/turkey.osm.pbf"},
		{"city": "Örnekşehir", "latitude": 45.6, "longitude": 12.3, "mapUrl": "https://localhost/turkey.osm.pbf"},
	}
	for _, body := range bad {
		if code, _ := f.send(http.MethodPost, "/setup/v1/city", body); code != http.StatusBadRequest {
			t.Fatalf("%v: %d", body, code)
		}
	}
	if n := len(f.cityList()); n != 0 {
		t.Fatalf("%d cities after refusals", n)
	}
	if len(f.accounts.list()) != 0 {
		t.Fatal("an account was made")
	}
	if exists(filepath.Join(f.cfg.MapsDir(), cityFile)) {
		t.Fatal("city file written for a refused city")
	}
}

func TestCityIsCreatedWithItsHostAndItsMapIsPrepared(t *testing.T) {
	f := newFixture(t, nil)

	if code, body := f.send(http.MethodPost, "/setup/v1/city", validCity("")); code != http.StatusNoContent {
		t.Fatalf("city: %d %s", code, body)
	}
	st := f.waitFor(stateReady)
	if !st.CityCreated || st.AccountCreated {
		t.Fatalf("status %+v", st)
	}

	list := f.cityList()
	if len(list) != 1 {
		t.Fatalf("%d cities", len(list))
	}
	c := list[0]
	if c.Name != "Örnekşehir" || c.SiteHost != testHost {
		t.Fatalf("city %+v", c)
	}
	if len(c.AllowedModes) != 7 || c.Allows(cities.Other) {
		t.Fatalf("modes %v", c.AllowedModes)
	}
	wantMap := filepath.Join(f.cfg.MapsDir(), c.ID+".osm.pbf")
	if c.MapPath != wantMap {
		t.Fatalf("map path %q, want %q", c.MapPath, wantMap)
	}
	if data, _ := os.ReadFile(wantMap); string(data) != "extracted" {
		t.Fatalf("map file %q", data)
	}

	// A second city is refused, and so is a map request, as the map is ready.
	if code, _ := f.send(http.MethodPost, "/setup/v1/city", validCity("Bursa")); code != http.StatusConflict {
		t.Fatalf("second city: %d", code)
	}
	if code, _ := f.send(http.MethodPost, "/setup/v1/map", map[string]any{"mapUrl": testMap}); code != http.StatusConflict {
		t.Fatalf("map when ready: %d", code)
	}
}

func TestAdministratorChoosesThePasswordAndOnlyOneCanBeMade(t *testing.T) {
	f := newFixture(t, nil)
	account := map[string]any{"email": " Ayse@Kent.gov.tr ", "password": "yeterince-uzun-sifre"}
	if code, _ := f.send(http.MethodPost, "/setup/v1/account", account); code != http.StatusConflict {
		t.Fatalf("account before city: %d", code)
	}
	if code, _ := f.send(http.MethodPost, "/setup/v1/city", validCity("")); code != http.StatusNoContent {
		t.Fatalf("city: %d", code)
	}

	if code, _ := f.send(http.MethodPost, "/setup/v1/account", map[string]any{"email": account["email"], "password": "kisa"}); code != http.StatusBadRequest {
		t.Fatalf("short password: %d", code)
	}
	if code, _ := f.send(http.MethodPost, "/setup/v1/account", account); code != http.StatusNoContent {
		t.Fatalf("account: %d", code)
	}
	if code, _ := f.send(http.MethodPost, "/setup/v1/account", map[string]any{"email": "baska@kent.gov.tr", "password": "yeterince-uzun-sifre"}); code != http.StatusConflict {
		t.Fatalf("second account: %d", code)
	}

	users := f.accounts.list()
	if len(users) != 1 {
		t.Fatalf("%d accounts", len(users))
	}
	if users[0].email != "ayse@kent.gov.tr" || users[0].password != "yeterince-uzun-sifre" || users[0].cityID != f.cityList()[0].ID {
		t.Fatalf("account %+v", users[0])
	}
	if !f.status().AccountCreated {
		t.Fatal("status does not show the account")
	}
	f.waitFor(stateReady)
}

func TestWizardCannotFinishBeforeAccountAndMap(t *testing.T) {
	f := newFixture(t, nil)
	if code, _ := f.send(http.MethodPost, "/setup/v1/finish", nil); code != http.StatusConflict {
		t.Fatalf("finish before anything: %d", code)
	}
	if code, _ := f.send(http.MethodPost, "/setup/v1/city", validCity("")); code != http.StatusNoContent {
		t.Fatalf("city: %d", code)
	}
	f.waitFor(stateReady)
	if code, _ := f.send(http.MethodPost, "/setup/v1/finish", nil); code != http.StatusConflict {
		t.Fatalf("finish without account: %d", code)
	}
	if exists(f.marker()) {
		t.Fatal("finished marker written too early")
	}
}

func TestInstallWithoutDomainStartsOnItsIPAddress(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.SiteHost = "" })
	if code, _ := f.send(http.MethodPost, "/setup/v1/city", validCity("")); code != http.StatusNoContent {
		t.Fatalf("city: %d", code)
	}
	f.waitFor(stateReady)
	if list := f.cityList(); len(list) != 1 || list[0].SiteHost != "" {
		t.Fatalf("cities %+v", list)
	}
}

func TestCityIsFoundByCountryAndName(t *testing.T) {
	f := newFixture(t, nil)
	code, body := f.send(http.MethodGet, "/setup/v1/places?country=DE&q=Berlin", nil)
	if code != http.StatusOK {
		t.Fatalf("places: %d %s", code, body)
	}
	var found []place
	if err := json.Unmarshal(body, &found); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Name != "Berlin" || found[0].Latitude != 52.5 || found[0].Label != "Berlin, Deutschland" {
		t.Fatalf("found %+v", found)
	}
	if !strings.Contains(f.world.lastSearch(), "countrycodes=de") {
		t.Fatalf("search query %q", f.world.lastSearch())
	}
	if code, _ := f.send(http.MethodGet, "/setup/v1/places?country=Almanya&q=Berlin", nil); code != http.StatusBadRequest {
		t.Fatalf("country name: %d", code)
	}
}

func TestFailedDownloadIsReportedAndTheMapCanBeRetried(t *testing.T) {
	f := newFixture(t, nil)
	f.world.setMapCode(http.StatusInternalServerError)
	if code, _ := f.send(http.MethodPost, "/setup/v1/city", validCity("")); code != http.StatusNoContent {
		t.Fatalf("city: %d", code)
	}

	failed := f.waitFor(stateFailed)
	if failed.Map.Error == nil || !strings.Contains(*failed.Map.Error, "HTTP 500") {
		t.Fatalf("error %+v", failed.Map.Error)
	}

	f.world.setMapCode(http.StatusOK)
	if code, _ := f.send(http.MethodPost, "/setup/v1/map", map[string]any{"mapUrl": testMap}); code != http.StatusAccepted {
		t.Fatalf("retry: %d", code)
	}
	f.waitFor(stateReady)
}

func TestSiteHostIsAllowedBeforeAnyCityExists(t *testing.T) {
	store := cities.NewStore(dbtest.New(t, cities.Migrations()), nil)
	for domain, want := range map[string]bool{strings.ToUpper(testHost): true, "other.test": false, "": false} {
		if got := store.HostAllowed(t.Context(), testHost, domain); got != want {
			t.Fatalf("%q: %v, want %v", domain, got, want)
		}
	}
}

func TestMostSpecificRegionHoldingThePoint(t *testing.T) {
	var index regionIndex
	if err := json.Unmarshal([]byte(testIndex), &index); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		lat, lon float64
		want     string
	}{
		{48.0, 10.0, "https://x/bayern.pbf"},
		{52.5, 13.4, "https://x/germany.pbf"},
		{48.5, 11.5, "https://x/germany.pbf"}, // inside a hole of the smaller region
		{41.0, 22.0, "https://x/europe.pbf"},
		{-30.0, 100.0, ""},
	}
	for _, c := range cases {
		if got := regionURL(index, c.lat, c.lon); got != c.want {
			t.Fatalf("(%v, %v): %q, want %q", c.lat, c.lon, got, c.want)
		}
	}
}

func TestBoundingBoxIsAboutFiftyKilometresEachWayAndWidenedForLatitude(t *testing.T) {
	parts := strings.Split(boundingBox(45.6, 12.3), ",")
	var box [4]float64
	for i, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			t.Fatal(err)
		}
		box[i] = v
	}
	halfWidth := 0.45 / math.Cos(45.6*math.Pi/180)
	check := func(got, want float64) {
		if d := got - want; d > 1e-9 || d < -1e-9 {
			t.Fatalf("box %v", box)
		}
	}
	check(box[0], 12.3-halfWidth)
	check(box[1], 45.6-0.45)
	check(box[2], 12.3+halfWidth)
	check(box[3], 45.6+0.45)
	if halfWidth <= 0.45 {
		t.Fatal("longitude is not widened")
	}
}

func TestMapAddressMustBeHTTPSAndPublic(t *testing.T) {
	good := []string{"https://maps.test/a.osm.pbf", "https://downloads.example.org/x.pbf?v=1"}
	bad := []string{"http://maps.test/a.pbf", "https://localhost/a.pbf", "https://127.0.0.1/a.pbf", "https://10.0.0.1/a.pbf", "https://user@maps.test/a.pbf", "https://maps.test/a b.pbf", "https://nodot/a.pbf"}
	for _, u := range good {
		if !isMapURL(u) {
			t.Fatalf("%s refused", u)
		}
	}
	for _, u := range bad {
		if isMapURL(u) {
			t.Fatalf("%s accepted", u)
		}
	}
}
