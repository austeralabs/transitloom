package publicfeeds

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/realtime"
)

// sampleGTFS is the schedule the tests publish: trip T1 of route R1 at 09:10 to 09:20 local, every day.
var sampleGTFS = map[string]string{
	"agency.txt":     "agency_id,agency_name,agency_url,agency_timezone\n1,Metro,https://example.org,Europe/Istanbul\n",
	"stops.txt":      "stop_id,stop_name,stop_lat,stop_lon\nS1,Konak,38.4189,27.1287\nS2,Halkapinar,38.4350,27.1686\n",
	"routes.txt":     "route_id,route_short_name,route_long_name,route_type\nR1,M1,Konak - Halkapinar,1\n",
	"calendar.txt":   "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nW,1,1,1,1,1,1,1,20200101,20301231\n",
	"trips.txt":      "route_id,service_id,trip_id\nR1,W,T1\n",
	"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1,09:10:00,09:10:00,S1,1\nT1,09:20:00,09:20:00,S2,2\n",
}

// now is 09:12 in Istanbul, inside T1.
var now = time.Date(2026, 11, 25, 6, 12, 0, 0, time.UTC)

// upstreamMessage is what the live-data source answers.
var upstreamMessage = []byte{0x0A, 0x02, 0x08, 0x01}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

type fakeCities map[string]*cities.City

func (f fakeCities) ByHost(_ context.Context, host string) (*cities.City, error) {
	if c, ok := f[host]; ok {
		return c, nil
	}
	return nil, cities.ErrNotFound
}

type fakeFeeds struct {
	list   []*feeds.Feed
	alerts map[string][]feeds.Alert
	keys   map[string]string
}

func (f *fakeFeeds) ByID(_ context.Context, id string) (*feeds.Feed, error) {
	for _, x := range f.list {
		if x.ID == id {
			return x, nil
		}
	}
	return nil, feeds.ErrNotFound
}

func (f *fakeFeeds) ByCity(_ context.Context, cityID string) ([]*feeds.Feed, error) {
	var out []*feeds.Feed
	for _, x := range f.list {
		if x.CityID == cityID {
			out = append(out, x)
		}
	}
	return out, nil
}

func (f *fakeFeeds) ActiveAlerts(_ context.Context, feedID string, _ time.Time) ([]feeds.Alert, error) {
	return f.alerts[feedID], nil
}

func (f *fakeFeeds) ActiveAlertsForCity(ctx context.Context, cityID string, _ time.Time) ([]feeds.Alert, error) {
	var out []feeds.Alert
	for _, x := range f.list {
		if x.CityID == cityID {
			out = append(out, f.alerts[x.ID]...)
		}
	}
	return out, nil
}

func (f *fakeFeeds) FeedForVehicleKey(ctx context.Context, feedID, key string) (*feeds.Feed, error) {
	if key == "" || f.keys[feedID] != key {
		return nil, feeds.ErrNotFound
	}
	return f.ByID(ctx, feedID)
}

type fakeReleases map[string][]NamedFeed

func (f fakeReleases) ActiveFeeds(_ context.Context, cityID string) ([]NamedFeed, error) {
	return f[cityID], nil
}

type fixture struct {
	t        *testing.T
	mux      *http.ServeMux
	feeds    *fakeFeeds
	vehicles *realtime.Store
	mod      *Module
	clock    time.Time
	city     *cities.City
	other    *cities.City
	bus      *feeds.Feed
	ferry    *feeds.Feed
	foreign  *feeds.Feed
	busZip   string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, clock: now}
	f.city = &cities.City{ID: ids.New(), Name: "Test", SiteHost: "harita.test"}
	f.other = &cities.City{ID: ids.New(), Name: "Other", SiteHost: "baska.test"}
	f.bus = &feeds.Feed{ID: ids.New(), CityID: f.city.ID, Name: "Bus"}
	f.ferry = &feeds.Feed{ID: ids.New(), CityID: f.city.ID, Name: "Ferry"}
	f.foreign = &feeds.Feed{ID: ids.New(), CityID: f.other.ID, Name: "Bus"}
	f.feeds = &fakeFeeds{list: []*feeds.Feed{f.bus, f.ferry, f.foreign}, alerts: map[string][]feeds.Alert{}, keys: map[string]string{}}

	// The active release holds Other at position 0 and Bus at 1; Ferry is not in it.
	otherZip := filepath.Join(dir, "0-aaa.zip")
	writeZip(t, otherZip, map[string]string{"stops.txt": "stop_id,stop_name,stop_lat,stop_lon\nX,Other,38,27\n"})
	f.busZip = filepath.Join(dir, "1-bbb.zip")
	writeZip(t, f.busZip, sampleGTFS)
	releases := fakeReleases{f.city.ID: {
		{Name: "Other", ActiveFeed: ActiveFeed{ReleaseID: "r1", CreatedAt: now, Index: 0, Sha256: "aaa", Path: otherZip}},
		{Name: "Bus", ActiveFeed: ActiveFeed{ReleaseID: "r1", CreatedAt: now, Index: 1, Sha256: "bbb", Path: f.busZip}},
	}}

	f.vehicles = realtime.NewStore(func() time.Time { return f.clock })
	f.mod = New(fakeCities{"harita.test": f.city, "baska.test": f.other}, f.feeds, releases, f.vehicles)
	f.mux = http.NewServeMux()
	f.mod.Routes(f.mux)
	return f
}

func (f *fixture) do(method, path, host string, header map[string]string, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = host
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

// upstream is a live-data source that records its requests.
type upstream struct {
	mu     sync.Mutex
	calls  int
	last   string
	status int
	body   []byte
	srv    *httptest.Server
}

func newUpstream(t *testing.T, status int, body []byte) *upstream {
	u := &upstream{status: status, body: body}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.calls++
		u.last = r.URL.RequestURI()
		u.mu.Unlock()
		w.WriteHeader(u.status)
		_, _ = w.Write(u.body)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func (u *upstream) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.calls
}

// plainClient sends every connection to the test server, whatever the address says. The address itself is a
// documentation address, which the public-only dialer would otherwise be right to accept.
func plainClient(srv *httptest.Server) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}}
}

const sourceAddress = "http://203.0.113.5/rt?key=secret"

func TestGtfsIsServedOnTheCitysHostWithoutAKey(t *testing.T) {
	f := newFixture(t)
	want, err := os.ReadFile(f.busZip)
	if err != nil {
		t.Fatal(err)
	}

	rec := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs.zip", "harita.test", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/zip" {
		t.Errorf("Content-Type %q", got)
	}
	if got := rec.Header().Get("ETag"); got != `"bbb"` {
		t.Errorf("ETag %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control %q", got)
	}
	if got := rec.Header().Get("Last-Modified"); got == "" {
		t.Errorf("no Last-Modified")
	}
	if rec.Body.String() != string(want) {
		t.Errorf("body differs from the release file")
	}

	conditional := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs.zip", "harita.test", map[string]string{"If-None-Match": `"bbb"`}, "")
	if conditional.Code != http.StatusNotModified {
		t.Errorf("If-None-Match gave %d", conditional.Code)
	}
	ranged := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs.zip", "harita.test", map[string]string{"Range": "bytes=0-3"}, "")
	if ranged.Code != http.StatusPartialContent || ranged.Body.Len() != 4 {
		t.Errorf("range gave %d with %d bytes", ranged.Code, ranged.Body.Len())
	}
}

func TestGtfsIsNotServedOnAnotherHostOrWhenNotInTheRelease(t *testing.T) {
	f := newFixture(t)
	cases := map[string]struct{ path, host string }{
		"another city's host":  {"/feeds/" + f.bus.ID + "/gtfs.zip", "baska.test"},
		"unknown host":         {"/feeds/" + f.bus.ID + "/gtfs.zip", "nowhere.test"},
		"feed not released":    {"/feeds/" + f.ferry.ID + "/gtfs.zip", "harita.test"},
		"feed of another city": {"/feeds/" + f.foreign.ID + "/gtfs.zip", "harita.test"},
		"unknown feed":         {"/feeds/" + ids.New() + "/gtfs.zip", "harita.test"},
		"not an id":            {"/feeds/nope/gtfs.zip", "harita.test"},
	}
	for name, c := range cases {
		if rec := f.do(http.MethodGet, c.path, c.host, nil, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", name, rec.Code)
		}
	}
}

func TestLiveDataIsPassedOnAndAskedOncePerCachePeriod(t *testing.T) {
	f := newFixture(t)
	src := newUpstream(t, http.StatusOK, upstreamMessage)
	f.mod.client = plainClient(src.srv)
	f.bus.RealtimeURL = ptr(sourceAddress)

	first := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt", "harita.test", nil, "")
	second := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt", "harita.test", nil, "")

	for _, rec := range []*httptest.ResponseRecorder{first, second} {
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/x-protobuf" {
			t.Fatalf("status %d type %q", rec.Code, rec.Header().Get("Content-Type"))
		}
		if rec.Body.String() != string(upstreamMessage) {
			t.Errorf("body %x, want the upstream message", rec.Body.Bytes())
		}
	}
	if n := src.count(); n != 1 {
		t.Errorf("source asked %d times, want 1", n)
	}
	if src.last != "/rt?key=secret" {
		t.Errorf("source asked for %q", src.last)
	}
}

func TestLiveDataWithoutSourceIsSynthesizedFromLocalAlerts(t *testing.T) {
	f := newFixture(t)
	path := "/feeds/" + f.bus.ID + "/gtfs-rt"
	empty := f.do(http.MethodGet, path, "harita.test", nil, "")
	if empty.Code != http.StatusOK || empty.Header().Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("nothing local: status %d type %q", empty.Code, empty.Header().Get("Content-Type"))
	}
	if empty.Body.Len() == 0 || empty.Body.Bytes()[0] != 0x0A || !strings.Contains(empty.Body.String(), "2.0") {
		t.Fatalf("nothing local: not a valid empty FeedMessage: %x", empty.Body.Bytes())
	}

	f.feeds.alerts[f.bus.ID] = []feeds.Alert{{
		ID: ids.New(), Title: "Konak çalışması", Description: "Sefer aralığı 15 dakikaya çıktı.",
		Effect: "delays", RouteID: "R1", CreatedAt: now,
	}}
	rec := f.do(http.MethodGet, path, "harita.test", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	if rec.Body.Bytes()[0] != 0x0A || !strings.Contains(body, "2.0") {
		t.Errorf("not a FeedMessage: %x", rec.Body.Bytes()[:4])
	}
	for _, want := range []string{"Konak çalışması", "Sefer aralığı 15 dakikaya çıktı.", "R1"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}

	src := newUpstream(t, http.StatusOK, upstreamMessage)
	f.mod.client = plainClient(src.srv)
	f.bus.RealtimeURL = ptr(sourceAddress)
	merged := f.do(http.MethodGet, path, "harita.test", nil, "").Body.Bytes()
	if string(merged[:len(upstreamMessage)]) != string(upstreamMessage) || !strings.Contains(string(merged), "Konak çalışması") {
		t.Errorf("merged feed lacks the upstream prefix or the alert")
	}
}

func TestFailingSourceAnswers502AndFailureIsKept(t *testing.T) {
	f := newFixture(t)
	src := newUpstream(t, http.StatusInternalServerError, nil)
	f.mod.client = plainClient(src.srv)
	f.bus.RealtimeURL = ptr(sourceAddress)

	for i := 0; i < 2; i++ {
		rec := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt", "harita.test", nil, "")
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status %d", rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] != "Live data source is unavailable." {
			t.Errorf("body %s", rec.Body)
		}
	}
	if n := src.count(); n != 1 {
		t.Errorf("failing source asked %d times, want 1", n)
	}
}

func TestPrivateAddressIsNeverAskedAndTheDialerRefusesIt(t *testing.T) {
	f := newFixture(t)
	src := newUpstream(t, http.StatusOK, upstreamMessage)
	f.bus.RealtimeURL = ptr(src.srv.URL + "/rt")

	if rec := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt", "harita.test", nil, ""); rec.Code != http.StatusBadGateway {
		t.Errorf("private address: status %d", rec.Code)
	}
	if n := src.count(); n != 0 {
		t.Errorf("private address was asked %d times", n)
	}

	if conn, err := feeds.PublicOnlyDialer.Dial("tcp", src.srv.Listener.Addr().String()); err == nil {
		conn.Close()
		t.Errorf("public-only dialer connected to loopback")
	}
}

func TestVehiclePushIsAuthenticatedMatchedAndServedInGtfsRt(t *testing.T) {
	f := newFixture(t)
	f.feeds.keys[f.bus.ID] = "bus-key"
	f.feeds.keys[f.ferry.ID] = "ferry-key"
	body := `{"vehicles":[{"id":"35-104","latitude":38.4189,"longitude":27.1287,"line":"M1","speedKmh":36}]}`
	path := "/v1/realtime/" + f.bus.ID + "/vehicles"

	for name, header := range map[string]map[string]string{
		"no key":         nil,
		"another feed's": {VehicleKeyHeader: "ferry-key"},
		"unknown key":    {VehicleKeyHeader: "nope"},
	} {
		if rec := f.do(http.MethodPost, path, "", header, body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, rec.Code)
		}
	}
	unknown := f.do(http.MethodPost, "/v1/realtime/"+ids.New()+"/vehicles", "", map[string]string{VehicleKeyHeader: "bus-key"}, body)
	if unknown.Code != http.StatusUnauthorized {
		t.Errorf("unknown feed: status %d", unknown.Code)
	}

	push := f.do(http.MethodPost, path, "", map[string]string{VehicleKeyHeader: "bus-key"}, body)
	if push.Code != http.StatusOK {
		t.Fatalf("push: status %d: %s", push.Code, push.Body)
	}
	var got struct {
		Accepted     int `json:"accepted"`
		MatchedTrips int `json:"matchedTrips"`
	}
	if err := json.Unmarshal(push.Body.Bytes(), &got); err != nil || got.Accepted != 1 || got.MatchedTrips != 1 {
		t.Errorf("push answer %s", push.Body)
	}

	rt := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt", "harita.test", nil, "").Body.String()
	for _, want := range []string{"tl-vp-35-104", "tl-tu-35-104", "T1"} {
		if !strings.Contains(rt, want) {
			t.Errorf("gtfs-rt lacks %q", want)
		}
	}

	f.clock = f.clock.Add(6 * time.Minute)
	stale := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt", "harita.test", nil, "")
	if stale.Code != http.StatusOK || strings.Contains(stale.Body.String(), "tl-vp-35-104") {
		t.Errorf("stale position still served: status %d", stale.Code)
	}
}

func TestVehiclePushHonoursBothRecordingTimeNames(t *testing.T) {
	f := newFixture(t)
	f.feeds.keys[f.bus.ID] = "bus-key"
	body := `{"vehicles":[
		{"id":"old-a","latitude":38.4189,"longitude":27.1287,"recordedAt":"2020-01-01T00:00:00Z"},
		{"id":"old-b","latitude":38.4189,"longitude":27.1287,"timestamp":"2020-01-01T00:00:00Z"}
	]}`
	push := f.do(http.MethodPost, "/v1/realtime/"+f.bus.ID+"/vehicles", "", map[string]string{VehicleKeyHeader: "bus-key"}, body)
	var result vehicleResult
	if push.Code != http.StatusOK || json.Unmarshal(push.Body.Bytes(), &result) != nil || result.Accepted != 0 {
		t.Fatalf("stale positions should be ignored: %d %s", push.Code, push.Body)
	}
}

func TestSplitRealtimeEndpointsPassOnTheSourcesLiveData(t *testing.T) {
	f := newFixture(t)
	at := time.Unix(1_800_000_000, 0)
	source := realtime.WriteFeedMessage(at, []realtime.Alert{{ID: "src", Title: "Strike", CreatedAt: at}},
		[]realtime.Vehicle{{ID: "src", TripID: "T1", Latitude: 1, Longitude: 2, Timestamp: at, StopUpdates: []realtime.StopTimeUpdate{{StopID: "S1", StopSequence: 1}}}})
	src := newUpstream(t, http.StatusOK, source)
	f.mod.client = plainClient(src.srv)
	f.bus.RealtimeURL = ptr(sourceAddress)
	f.feeds.alerts[f.bus.ID] = []feeds.Alert{{ID: "own", Title: "Detour", Effect: "detour", CreatedAt: now}}

	all := []string{"tl-alert-src", "tl-alert-own", "tl-vp-src", "tl-tu-src"}
	for path, want := range map[string][]string{
		"alerts": {"tl-alert-src", "tl-alert-own"}, "vehicle-positions": {"tl-vp-src"}, "trip-updates": {"tl-tu-src"},
	} {
		rec := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt/"+path, "harita.test", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		for _, id := range all {
			if got := strings.Contains(rec.Body.String(), id); got != slices.Contains(want, id) {
				t.Errorf("%s: has %s = %v", path, id, got)
			}
		}
	}
}

func TestSplitRealtimeEndpointsAndCORS(t *testing.T) {
	f := newFixture(t)
	f.feeds.keys[f.bus.ID] = "bus-key"
	f.feeds.alerts[f.bus.ID] = []feeds.Alert{{ID: ids.New(), Title: "Detour", Effect: "detour", RouteID: "R1", CreatedAt: now}}
	push := f.do(http.MethodPost, "/v1/realtime/"+f.bus.ID+"/vehicles", "", map[string]string{VehicleKeyHeader: "bus-key"},
		`{"vehicles":[{"id":"35-104","latitude":38.4189,"longitude":27.1287,"line":"M1"}]}`)
	if push.Code != http.StatusOK {
		t.Fatalf("push status %d", push.Code)
	}

	alerts := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt/alerts", "harita.test", nil, "")
	if alerts.Code != http.StatusOK || !strings.Contains(alerts.Body.String(), "Detour") || strings.Contains(alerts.Body.String(), "tl-vp-35-104") {
		t.Errorf("alerts endpoint unexpected: %d %q", alerts.Code, alerts.Body.String())
	}
	vp := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt/vehicle-positions", "harita.test", nil, "")
	if vp.Code != http.StatusOK || !strings.Contains(vp.Body.String(), "tl-vp-35-104") || strings.Contains(vp.Body.String(), "tl-tu-35-104") {
		t.Errorf("vehicle-positions endpoint unexpected: %d", vp.Code)
	}
	tu := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt/trip-updates", "harita.test", nil, "")
	if tu.Code != http.StatusOK || !strings.Contains(tu.Body.String(), "tl-tu-35-104") || strings.Contains(tu.Body.String(), "tl-vp-35-104") {
		t.Errorf("trip-updates endpoint unexpected: %d", tu.Code)
	}
	if got := alerts.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("CORS header %q, want *", got)
	}
	opt := f.do(http.MethodOptions, "/feeds/"+f.bus.ID+"/gtfs.zip", "harita.test", nil, "")
	if opt.Code != http.StatusNoContent || opt.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("OPTIONS status %d cors %q", opt.Code, opt.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestVehicleBatchAndCoordinatesAreChecked(t *testing.T) {
	f := newFixture(t)
	f.feeds.keys[f.bus.ID] = "bus-key"
	path := "/v1/realtime/" + f.bus.ID + "/vehicles"
	header := map[string]string{VehicleKeyHeader: "bus-key"}
	const message = `{"error":"Send between 1 and 500 vehicle positions."}`

	one := `{"id":"1","latitude":38.4,"longitude":27.1}`
	tooMany := `{"vehicles":[` + strings.TrimSuffix(strings.Repeat(one+",", 501), ",") + `]}`
	cases := map[string]string{
		"empty":        `{"vehicles":[]}`,
		"none":         `{}`,
		"501 vehicles": tooMany,
	}
	for name, body := range cases {
		rec := f.do(http.MethodPost, path, "", header, body)
		if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != message {
			t.Errorf("%s: status %d body %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.do(http.MethodPost, path, "", header, `{"vehicles":[{"id":"1","longitude":27.1}]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("missing latitude: status %d", rec.Code)
	}
	if rec := f.do(http.MethodPost, path, "", header, `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad JSON: status %d", rec.Code)
	}
}

func ptr[T any](v T) *T { return &v }
