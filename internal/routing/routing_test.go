package routing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
)

const trip = "/v1/plan?from=38.4189,27.1287&to=38.462,27.216&time=2026-11-03T05:00:00Z"

// fakeEngine is a MOTIS stand-in that records the last request and answers a set body and status.
type fakeEngine struct {
	mu     sync.Mutex
	body   string
	status int
	path   string
	query  url.Values
	calls  int
}

func (f *fakeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls++
	f.path = r.URL.Path
	f.query = r.URL.Query()
	body, status := f.body, f.status
	f.mu.Unlock()
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (f *fakeEngine) last() (string, url.Values) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.path, f.query
}

func (f *fakeEngine) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeStopCodes struct {
	stops []CodedStop
	err   error
}

func (f *fakeStopCodes) Find(context.Context, string, string, string) ([]CodedStop, error) {
	return f.stops, f.err
}

type fakeAlerts struct {
	list  []EngineBoundAlert
	err   error
	calls int
}

func (f *fakeAlerts) ForCity(context.Context, string) ([]EngineBoundAlert, error) {
	f.calls++
	return f.list, f.err
}

type harness struct {
	t      *testing.T
	engine *fakeEngine
	city   *cities.City
	mux    *http.ServeMux
}

// newHarness runs the module against a fake engine, with the city on every request as the gatekeeper would put it.
func newHarness(t *testing.T, stopCodes StopCodes, alerts Alerts, modes ...cities.Mode) *harness {
	t.Helper()
	engine := &fakeEngine{body: `{"itineraries":[]}`, status: http.StatusOK}
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	h := &harness{
		t:      t,
		engine: engine,
		city:   &cities.City{ID: "city-1", Name: "Şehir", EngineURL: srv.URL, AllowedModes: modes, RequestsPerMinute: 50},
		mux:    http.NewServeMux(),
	}
	New(stopCodes, alerts).Routes(h.mux, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(cities.WithCity(r.Context(), h.city)))
		})
	})
	return h
}

func (h *harness) get(path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func (h *harness) plan(path string) planResponse {
	h.t.Helper()
	rec := h.get(path)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("%s: status %d: %s", path, rec.Code, rec.Body)
	}
	var got planResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		h.t.Fatal(err)
	}
	return got
}

func (h *harness) status(path string) int { return h.get(path).Code }

// sameJSON compares decoded JSON, so key order and spacing do not matter.
func sameJSON(t *testing.T, want string, rec *httptest.ResponseRecorder) {
	t.Helper()
	var w, g any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	if !reflect.DeepEqual(w, g) {
		t.Fatalf("got %s", rec.Body)
	}
}

func TestPlanSendsThePackageModesAndReturnsOurFormat(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus, cities.Tram)

	rec := h.get(trip)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	sameJSON(t, `{"itineraries":[],"direct":[]}`, rec)
	path, q := h.engine.last()
	if path != "/api/v5/plan" {
		t.Fatalf("path %s", path)
	}
	want := map[string]string{
		"fromPlace":          "38.4189,27.1287",
		"toPlace":            "38.462,27.216",
		"time":               "2026-11-03T05:00:00Z",
		"transitModes":       "BUS,COACH,TRAM",
		"maxPreTransitTime":  "2700",
		"maxPostTransitTime": "2700",
	}
	for k, v := range want {
		if got := q.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestRailPackageDoesNotIncludeSubway(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Rail)

	h.get(trip)

	_, q := h.engine.last()
	modes := q.Get("transitModes")
	if !strings.Contains(modes, "REGIONAL_RAIL") || strings.Contains(modes, "SUBWAY") {
		t.Fatalf("transitModes %q", modes)
	}
}

func TestRequestedModesNarrowThePackage(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus, cities.Subway)

	if h.status(trip+"&modes=subway") != http.StatusOK {
		t.Fatal("not OK")
	}

	_, q := h.engine.last()
	if got := q.Get("transitModes"); got != "SUBWAY" {
		t.Fatalf("transitModes %q", got)
	}
}

func TestModeOutsidePackageIsForbiddenWithoutCallingTheEngine(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus)

	if got := h.status(trip + "&modes=bus,subway"); got != http.StatusForbidden {
		t.Fatalf("status %d", got)
	}
	if h.engine.count() != 0 {
		t.Fatal("engine was called")
	}
}

func TestUnknownModeIsBadRequest(t *testing.T) {
	for _, suffix := range []string{"&modes=plane", "&modes=0", "&modes=bus,plane", "&modes=bus,"} {
		h := newHarness(t, nil, nil, cities.Bus)
		if got := h.status(trip + suffix); got != http.StatusBadRequest {
			t.Errorf("%s: status %d", suffix, got)
		}
		if h.engine.count() != 0 {
			t.Errorf("%s: engine was called", suffix)
		}
	}
}

func TestInvalidCoordinatesAreBadRequest(t *testing.T) {
	for _, query := range []string{
		"from=abc&to=38.4,27.1",
		"from=38.4&to=38.4,27.1",
		"from=91,27.1&to=38.4,27.1",
		"from=38.4,181&to=38.4,27.1",
		"from=NaN,27.1&to=38.4,27.1",
		"from=38.4,27.1",
	} {
		h := newHarness(t, nil, nil, cities.Bus)
		if got := h.status("/v1/plan?" + query); got != http.StatusBadRequest {
			t.Errorf("%s: status %d", query, got)
		}
		if h.engine.count() != 0 {
			t.Errorf("%s: engine was called", query)
		}
	}
}

func TestInvalidTimeIsBadRequest(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus)

	if got := h.status("/v1/plan?from=38.4,27.1&to=38.4,27.2&time=yesterday"); got != http.StatusBadRequest {
		t.Fatalf("status %d", got)
	}
}

func TestEngineErrorIsBadGateway(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus)
	h.engine.status = http.StatusInternalServerError

	if got := h.status(trip); got != http.StatusBadGateway {
		t.Fatalf("status %d", got)
	}
}

func TestUnreachableEngineIsBadGatewayWithoutDetails(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus)
	h.city.EngineURL = "http://127.0.0.1:1"

	rec := h.get(trip)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Fatalf("body leaks the engine address: %s", rec.Body)
	}
}

func TestResponseIsOurOwnFormatWithNothingFromTheEngineExposed(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Subway)
	h.engine.body = engineResponse

	rec := h.get(trip)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	sameJSON(t, `{
	  "itineraries": [{
	    "departure": "2026-11-03T05:04:00Z",
	    "arrival": "2026-11-03T05:28:00Z",
	    "durationSeconds": 1440,
	    "transfers": 0,
	    "legs": [
	      {
	        "mode": "walk",
	        "departure": "2026-11-03T05:04:00Z",
	        "arrival": "2026-11-03T05:08:00Z",
	        "durationSeconds": 240,
	        "distanceMeters": 217,
	        "from": { "name": null, "latitude": 38.3966, "longitude": 27.0704 },
	        "to": { "name": "Fahrettin Altay", "latitude": 38.3953, "longitude": 27.0698 },
	        "line": null,
	        "intermediateStops": [],
	        "geometry": { "polyline": "aipfhA", "precision": 6 },
	        "realtime": false, "scheduledDeparture": "2026-11-03T05:04:00Z", "scheduledArrival": "2026-11-03T05:08:00Z", "cancelled": false, "alerts": []
	      },
	      {
	        "mode": "subway",
	        "departure": "2026-11-03T05:08:00Z",
	        "arrival": "2026-11-03T05:28:00Z",
	        "durationSeconds": 1200,
	        "distanceMeters": null,
	        "from": { "name": "Fahrettin Altay", "latitude": 38.3953, "longitude": 27.0698 },
	        "to": { "name": "Halkapınar", "latitude": 38.435, "longitude": 27.1686 },
	        "line": { "name": "M1", "longName": "Kaymakamlık - Evka 3", "headsign": "Evka - 3", "agency": "METRO", "carriesCars": false, "approximate": false },
	        "intermediateStops": [
	          { "name": "Konak", "latitude": 38.4189, "longitude": 27.1287, "arrival": "2026-11-03T05:18:00Z", "departure": "2026-11-03T05:19:00Z" }
	        ],
	        "geometry": { "polyline": "abc", "precision": 7 },
	        "realtime": false, "scheduledDeparture": "2026-11-03T05:08:00Z", "scheduledArrival": "2026-11-03T05:28:00Z", "cancelled": false, "alerts": []
	      }
	    ]
	  }],
	  "direct": [{
	    "departure": "2026-11-03T05:00:00Z",
	    "arrival": "2026-11-03T06:00:00Z",
	    "durationSeconds": 3600,
	    "transfers": 0,
	    "legs": [{
	      "mode": "walk",
	      "departure": "2026-11-03T05:00:00Z",
	      "arrival": "2026-11-03T06:00:00Z",
	      "durationSeconds": 3600,
	      "distanceMeters": 4000,
	      "from": { "name": null, "latitude": 38.3966, "longitude": 27.0704 },
	      "to": { "name": null, "latitude": 38.4312, "longitude": 27.1612 },
	      "line": null,
	      "intermediateStops": [],
	      "geometry": { "polyline": "w", "precision": 6 },
	      "realtime": false, "scheduledDeparture": "2026-11-03T05:00:00Z", "scheduledArrival": "2026-11-03T06:00:00Z", "cancelled": false, "alerts": []
	    }]
	  }]
	}`, rec)
	for _, internal := range []string{"feed0", "START", "END", "itinerary-id", "requestParameters", "000000"} {
		if strings.Contains(rec.Body.String(), internal) {
			t.Errorf("body contains %q", internal)
		}
	}
}

func TestInfoDescribesTheCityAndWhereItsMapOpens(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus, cities.Rail)
	h.city.RequestsPerMinute = 50
	h.engine.body = `{"lat":38.5,"lon":27.25,"zoom":12.0,"serverConfig":{"motisVersion":"x"}}`

	rec := h.get("/v1/info")

	if path, _ := h.engine.last(); path != "/api/v1/map/initial" {
		t.Fatalf("path %s", path)
	}
	sameJSON(t, `{ "name": "Şehir", "modes": ["bus", "rail"], "availableModes": ["bus", "rail"], "requestsPerMinute": 50, "map": { "latitude": 38.5, "longitude": 27.25, "zoom": 12 } }`, rec)
}

func TestInfoListsOnlyAllowedModesTheEngineHasDataFor(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus, cities.Rail)
	h.engine.body = `{"lat":38.5,"lon":27.25,"zoom":12.0}`
	// Tram is published but not in the package; rail is in the package but has no data.
	h.city.PublishedModes = []cities.Mode{cities.Bus, cities.Tram}

	var info infoResponse
	if err := json.Unmarshal(h.get("/v1/info").Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(info.Modes, []string{"bus", "rail"}) || !reflect.DeepEqual(info.AvailableModes, []string{"bus"}) {
		t.Fatalf("modes %v available %v", info.Modes, info.AvailableModes)
	}
}

func TestInfoNeedsAWorkingEngine(t *testing.T) {
	for _, body := range []string{"not json", "null"} {
		h := newHarness(t, nil, nil, cities.Bus)
		h.engine.body = body
		if got := h.status("/v1/info"); got != http.StatusBadGateway {
			t.Errorf("%q: status %d", body, got)
		}
	}
}

func TestPlacesAreOurOwnFormatWithoutEngineIdentifiersOrRepeats(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Subway, cities.Tram)
	h.engine.body = engineMatches

	rec := h.get("/v1/places?q=" + url.QueryEscape(" Konak İskele "))

	if path, q := h.engine.last(); path != "/api/v1/geocode" || q.Get("text") != "Konak İskele" {
		t.Fatalf("path %s text %q", path, q.Get("text"))
	}
	sameJSON(t, `{
	  "places": [
	    { "type": "stop", "name": "Konak", "area": "Konak Mahallesi", "modes": ["subway"], "latitude": 38.4175, "longitude": 27.128301 },
	    { "type": "place", "name": "Konak", "area": "Konak Mahallesi", "modes": [], "latitude": 38.4187, "longitude": 27.1283 },
	    { "type": "address", "name": "Cumhuriyet Bulvarı 5", "area": null, "modes": [], "latitude": 38.42, "longitude": 27.13 }
	  ]
	}`, rec)
	if strings.Contains(rec.Body.String(), "feed0") {
		t.Fatal("engine id in response")
	}
}

func TestStopFoundByCodeOrSignComesFirst(t *testing.T) {
	for _, text := range []string{"10368", "t-9"} {
		stops := &fakeStopCodes{stops: []CodedStop{{Code: "10368", Sign: "T-9", Name: "Yenişehir", EngineID: "feed0_10368"}}}
		h := newHarness(t, stops, nil, cities.Bus)
		h.engine.body = `[
		  { "type": "ADDRESS", "name": "10368. Sokak", "id": "", "lat": 38, "lon": 27, "tokens": [], "score": 0, "areas": [] },
		  { "type": "STOP", "name": "Yenişehir", "id": "feed0_10368", "lat": 38.42, "lon": 27.16, "tokens": [], "score": 0, "areas": [], "modes": ["BUS"] }
		]`

		var got struct {
			Places []placeMatch `json:"places"`
		}
		if err := json.Unmarshal(h.get("/v1/places?q="+text).Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}

		if len(got.Places) != 2 || got.Places[0].Code != "10368" || got.Places[0].Sign != "T-9" || got.Places[1].Name != "10368. Sokak" {
			t.Fatalf("%s: %+v", text, got.Places)
		}
	}
}

func TestCodeDoesNotRevealStopOutsidePackageAndPanelIDIsNoCode(t *testing.T) {
	stops := &fakeStopCodes{stops: []CodedStop{{Code: "77", Name: "Metro Only", EngineID: "feed0_77"}}}
	h := newHarness(t, stops, nil, cities.Tram)
	h.engine.body = `[{ "type": "STOP", "name": "Metro Only", "id": "feed0_77", "lat": 38.42, "lon": 27.16, "tokens": [], "score": 0, "areas": [], "modes": ["SUBWAY"] }]`

	var got struct {
		Places []placeMatch `json:"places"`
	}
	_ = json.Unmarshal(h.get("/v1/places?q=77").Body.Bytes(), &got)
	if len(got.Places) != 0 {
		t.Fatalf("stop outside the package shown: %+v", got.Places)
	}

	stops.stops = []CodedStop{{Name: "Panel", EngineID: "feed0_tl-abc"}}
	h.engine.body = `[{ "type": "STOP", "name": "Panel", "id": "feed0_tl-abc", "lat": 38.43, "lon": 27.17, "tokens": [], "score": 0, "areas": [], "modes": ["TRAM"] }]`
	rec := h.get("/v1/places?q=tl-abc")
	if strings.Contains(rec.Body.String(), "code") {
		t.Fatalf("panel stop has a code: %s", rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "Panel") {
		t.Fatalf("panel stop missing: %s", rec.Body)
	}
}

func TestLegOnApproximateLineSaysSo(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Subway)
	h.city.ApproximateRoutes = []string{"feed0_M1"}
	h.engine.body = engineResponse

	got := h.plan(trip)

	if !got.Itineraries[0].Legs[1].Line.Approximate {
		t.Fatal("leg on an approximate line is not marked")
	}
}

func TestCarRouteIsMarked(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Subway)
	h.city.CarRoutes = []string{"feed0_M1"}
	h.engine.body = engineResponse

	got := h.plan(trip)

	if !got.Itineraries[0].Legs[1].Line.CarriesCars {
		t.Fatal("car route is not marked")
	}
}

func TestStopsAndModesOutsidePackageAreHidden(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Tram)
	h.engine.body = `[
	  { "type": "STOP", "name": "Metro Only", "id": "a", "lat": 38, "lon": 27, "tokens": [], "score": 0, "areas": [], "modes": ["SUBWAY"] },
	  { "type": "STOP", "name": "Shared", "id": "b", "lat": 38, "lon": 27, "tokens": [], "score": 0, "areas": [], "modes": ["SUBWAY", "TRAM"] }
	]`

	var got struct {
		Places []placeMatch `json:"places"`
	}
	if err := json.Unmarshal(h.get("/v1/places?q=stop").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if len(got.Places) != 1 || got.Places[0].Name != "Shared" || !reflect.DeepEqual(got.Places[0].Modes, []string{"tram"}) {
		t.Fatalf("places %+v", got.Places)
	}
}

func TestPlacesAreLimitedAndEmptyResultsAreNotAnError(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus)
	var items []string
	for i := 0; i < 20; i++ {
		items = append(items, `{ "type": "PLACE", "name": "Yer `+string(rune('A'+i))+`", "id": "x", "lat": 38, "lon": 27, "tokens": [], "score": 0, "areas": [] }`)
	}
	h.engine.body = "[" + strings.Join(items, ",") + "]"
	var got struct {
		Places []placeMatch `json:"places"`
	}
	if err := json.Unmarshal(h.get("/v1/places?q=yer").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Places) != maxPlaces {
		t.Fatalf("%d places", len(got.Places))
	}

	h.engine.body = "[]"
	rec := h.get("/v1/places?q=yok")
	sameJSON(t, `{"places":[]}`, rec)
}

func TestShortOrLongPlaceSearchIsBadRequestWithoutCallingTheEngine(t *testing.T) {
	for _, path := range []string{"/v1/places", "/v1/places?q=", "/v1/places?q=%20a%20", "/v1/places?q=" + strings.Repeat("a", 201)} {
		h := newHarness(t, nil, nil, cities.Bus)
		if got := h.status(path); got != http.StatusBadRequest {
			t.Errorf("%s: status %d", path, got)
		}
		if h.engine.count() != 0 {
			t.Errorf("%s: engine was called", path)
		}
	}
}

func TestPlaceSearchWithUnusableEngineIsBadGateway(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Bus)
	h.engine.body = "not json"

	if got := h.status("/v1/places?q=konak"); got != http.StatusBadGateway {
		t.Fatalf("status %d", got)
	}
}

func TestRealtimeLegHasLiveTimesBesideTheScheduledOnesAndItsAlerts(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Subway)
	h.engine.body = strings.Replace(engineResponse, `"tripId": "feed0_WEEKDAY_1_0186",`, `"tripId": "feed0_WEEKDAY_1_0186", "realTime": true,
	    "scheduledStartTime": "2026-11-03T05:06:00Z", "scheduledEndTime": "2026-11-03T05:26:00Z",
	    "alerts": [{ "headerText": "Yol çalışması", "descriptionText": "Durak değişti." }],`, 1)

	leg := h.plan(trip).Itineraries[0].Legs[1]

	if !leg.Realtime {
		t.Fatal("not realtime")
	}
	if got := leg.Departure.Format(time.RFC3339); got != "2026-11-03T05:08:00Z" {
		t.Errorf("departure %s", got)
	}
	if got := leg.ScheduledDeparture.Format(time.RFC3339); got != "2026-11-03T05:06:00Z" {
		t.Errorf("scheduled departure %s", got)
	}
	if got := leg.ScheduledArrival.Format(time.RFC3339); got != "2026-11-03T05:26:00Z" {
		t.Errorf("scheduled arrival %s", got)
	}
	if len(leg.Alerts) != 1 || *leg.Alerts[0].Title != "Yol çalışması" || *leg.Alerts[0].Description != "Durak değişti." {
		t.Fatalf("alerts %+v", leg.Alerts)
	}
}

func TestLegWithoutRealtimeFieldsIsScheduledWithNoAlerts(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Subway)
	h.engine.body = engineResponse

	leg := h.plan(trip).Itineraries[0].Legs[1]

	if leg.Realtime || leg.Cancelled || len(leg.Alerts) != 0 {
		t.Fatalf("realtime %v cancelled %v alerts %v", leg.Realtime, leg.Cancelled, leg.Alerts)
	}
	if !leg.ScheduledDeparture.Equal(leg.Departure) || !leg.ScheduledArrival.Equal(leg.Arrival) {
		t.Fatal("scheduled times differ from live ones")
	}
}

func TestServiceAlertsAppearOnMatchingLegs(t *testing.T) {
	alerts := &fakeAlerts{list: []EngineBoundAlert{
		{FeedPrefix: "feed0_", RouteID: "feed0_M1", Title: "M1 çalışması", Description: "Sefer aralığı uzadı."},
		{FeedPrefix: "feed0_", RouteID: "feed0_M2", Title: "Başka hat duyurusu"},
	}}
	h := newHarness(t, nil, alerts, cities.Subway)
	h.engine.body = engineResponse

	leg := h.plan(trip).Itineraries[0].Legs[1]

	if len(leg.Alerts) != 1 || *leg.Alerts[0].Title != "M1 çalışması" || *leg.Alerts[0].Description != "Sefer aralığı uzadı." {
		t.Fatalf("alerts %+v", leg.Alerts)
	}
}

func TestServiceAlertsAreCachedAndAFailureMeansNoAlerts(t *testing.T) {
	alerts := &fakeAlerts{list: []EngineBoundAlert{{FeedPrefix: "feed0_", RouteID: "feed0_M1", Title: "Duyuru"}}}
	h := newHarness(t, nil, alerts, cities.Subway)
	h.engine.body = engineResponse
	h.plan(trip)
	h.plan(trip)
	if alerts.calls != 1 {
		t.Fatalf("alerts asked %d times, want 1 (cached)", alerts.calls)
	}

	failing := &fakeAlerts{err: errors.New("database is away")}
	h = newHarness(t, nil, failing, cities.Subway)
	h.engine.body = engineResponse
	leg := h.plan(trip).Itineraries[0].Legs[1]
	if len(leg.Alerts) != 0 {
		t.Fatalf("alerts %+v", leg.Alerts)
	}
	h.plan(trip)
	if failing.calls != 2 {
		t.Fatalf("failure was cached: asked %d times", failing.calls)
	}
}

func TestEmptyLineNamesBecomeNull(t *testing.T) {
	h := newHarness(t, nil, nil, cities.Subway)
	h.engine.body = strings.Replace(engineResponse, `"routeShortName": "M1"`, `"routeShortName": ""`, 1)

	if name := h.plan(trip).Itineraries[0].Legs[1].Line.Name; name != nil {
		t.Fatalf("name %q", *name)
	}
}

func TestUnusableEngineAnswerIsBadGateway(t *testing.T) {
	for _, body := range []string{"not json", "null", `{"itineraries":[{"duration":1}]}`} {
		h := newHarness(t, nil, nil, cities.Bus)
		h.engine.body = body
		if got := h.status(trip); got != http.StatusBadGateway {
			t.Errorf("%q: status %d", body, got)
		}
	}
}

func TestEngineModesBecomePublicModes(t *testing.T) {
	for engineMode, publicMode := range map[string]string{
		"WALK": "walk", "BUS": "bus", "SUBWAY": "subway", "TRAM": "tram", "FERRY": "ferry",
		"REGIONAL_RAIL": "rail", "SUBURBAN": "rail", "HIGHSPEED_RAIL": "rail", "AERIAL_LIFT": "aeriallift",
		"FUNICULAR": "funicular", "COACH": "bus", "CABLE_CAR": "funicular", "GONDOLA": "other",
	} {
		h := newHarness(t, nil, nil, cities.Bus)
		h.engine.body = strings.Replace(engineResponse, `"mode": "SUBWAY"`, `"mode": "`+engineMode+`"`, 1)

		if got := h.plan(trip).Itineraries[0].Legs[1].Mode; got != publicMode {
			t.Errorf("%s: mode %s, want %s", engineMode, got, publicMode)
		}
	}
}

func TestEngineClientKeepsNoConnectionsAndTimesOut(t *testing.T) {
	client := newEngineClient()

	if client.Timeout != 30*time.Second {
		t.Fatalf("timeout %v", client.Timeout)
	}
	tr := client.Transport.(retryConnection).next.(*http.Transport)
	if !tr.DisableKeepAlives {
		t.Fatal("connections are kept")
	}
}

// flakyTransport fails its first request as a lost connection would.
type flakyTransport struct{ calls int }

func (f *flakyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls++
	if f.calls == 1 {
		return nil, errors.New("connection reset")
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestLostGetIsRetriedOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "{}") }))
	defer srv.Close()
	flaky := &flakyTransport{}
	client := &http.Client{Transport: retryConnection{next: flaky}}

	resp, err := client.Get(srv.URL)

	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if flaky.calls != 2 {
		t.Fatalf("calls %d", flaky.calls)
	}
}

func TestRoutingCORSAndPreflight(t *testing.T) {
	mux := http.NewServeMux()
	New(nil, nil).Routes(mux, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/v1/plan", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status %d, want 204", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "X-Api-Key") {
		t.Fatalf("unexpected CORS headers: %v", rec.Header())
	}
}

const engineResponse = `{
  "requestParameters": {},
  "debugOutput": {},
  "from": {},
  "to": {},
  "direct": [{
    "id": "direct-id", "duration": 3600, "transfers": 0,
    "startTime": "2026-11-03T05:00:00Z", "endTime": "2026-11-03T06:00:00Z",
    "legs": [{
      "mode": "WALK", "duration": 3600, "distance": 3999.6,
      "startTime": "2026-11-03T05:00:00Z", "endTime": "2026-11-03T06:00:00Z",
      "from": { "name": "START", "lat": 38.3966, "lon": 27.0704 },
      "to": { "name": "END", "lat": 38.4312, "lon": 27.1612 },
      "legGeometry": { "points": "w", "precision": 6, "length": 1 }
    }]
  }],
  "itineraries": [{
    "id": "itinerary-id", "duration": 1440, "transfers": 0,
    "startTime": "2026-11-03T05:04:00Z", "endTime": "2026-11-03T05:28:00Z",
    "legs": [
      {
        "mode": "WALK", "duration": 240, "distance": 217.0,
        "startTime": "2026-11-03T05:04:00Z", "endTime": "2026-11-03T05:08:00Z",
        "from": { "name": "START", "lat": 38.3966, "lon": 27.0704, "vertexType": "NORMAL" },
        "to": { "name": "Fahrettin Altay", "stopId": "feed0_17", "lat": 38.395300000000006, "lon": 27.0698 },
        "legGeometry": { "points": "aipfhA", "precision": 6, "length": 13 },
        "intermediateStops": []
      },
      {
        "mode": "SUBWAY", "duration": 1200,
        "startTime": "2026-11-03T05:08:00Z", "endTime": "2026-11-03T05:28:00Z",
        "tripId": "feed0_WEEKDAY_1_0186", "routeId": "feed0_M1",
        "routeShortName": "M1", "routeLongName": "Kaymakamlık - Evka 3", "headsign": "Evka - 3", "agencyName": "METRO",
        "from": { "name": "Fahrettin Altay", "stopId": "feed0_17", "lat": 38.395300000000006, "lon": 27.0698 },
        "to": { "name": "Halkapınar", "stopId": "feed0_6", "lat": 38.435, "lon": 27.168599999999998 },
        "legGeometry": { "points": "abc", "precision": 7, "length": 3 },
        "intermediateStops": [
          { "name": "Konak", "stopId": "feed0_9", "lat": 38.4189, "lon": 27.1287, "arrival": "2026-11-03T05:18:00Z", "departure": "2026-11-03T05:19:00Z" }
        ]
      }
    ]
  }]
}`

const engineMatches = `[
  { "type": "STOP", "name": "Konak", "id": "feed0_2", "lat": 38.4175, "lon": 27.1283009999, "tokens": [], "score": -19, "importance": 1,
    "areas": [ { "name": "Konak", "adminLevel": 6, "matched": false }, { "name": "Konak Mahallesi", "adminLevel": 8, "matched": false, "default": true } ],
    "modes": ["SUBWAY"] },
  { "type": "PLACE", "name": "Konak", "id": "n1", "lat": 38.4187, "lon": 27.1283, "tokens": [], "score": -17,
    "areas": [ { "name": "Konak Mahallesi", "adminLevel": 8, "matched": false, "default": true } ] },
  { "type": "PLACE", "name": "Konak", "id": "n2", "lat": 38.4205, "lon": 27.13, "tokens": [], "score": -13,
    "areas": [ { "name": "Konak Mahallesi", "adminLevel": 8, "matched": false, "default": true } ] },
  { "type": "ADDRESS", "name": "Cumhuriyet Bulvarı", "houseNumber": "5", "id": "a1", "lat": 38.42, "lon": 27.13, "tokens": [], "score": -12, "areas": [] }
]`
