package lines

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/editing"
	"github.com/transitloom/transitloom/internal/feeds"
	"github.com/transitloom/transitloom/internal/platform/auth"
	"github.com/transitloom/transitloom/internal/platform/config"
	"github.com/transitloom/transitloom/internal/platform/dbtest"
	"github.com/transitloom/transitloom/internal/platform/ids"
)

const testCity = "11111111-1111-7111-8111-111111111111"

// fakeFeeds holds the feeds and the GTFS file they have; it serves both this package and the editor.
type fakeFeeds struct {
	feeds map[string]*feeds.Feed
	path  string
}

func (f *fakeFeeds) ByID(_ context.Context, id string) (*feeds.Feed, error) {
	feed, ok := f.feeds[id]
	if !ok {
		return nil, feeds.ErrNotFound
	}
	return feed, nil
}

func (f *fakeFeeds) UpstreamFile(context.Context, string) (string, string, error) {
	return f.path, "", nil
}

func (f *fakeFeeds) CheckRecorded(context.Context, string, string, string) (*feeds.Check, error) {
	return nil, feeds.ErrNotFound
}

func (f *fakeFeeds) Create(context.Context, string, string) (*feeds.Feed, error) {
	return nil, feeds.ErrNotFound
}

func (f *fakeFeeds) Delete(context.Context, string) error { return feeds.ErrNotFound }

type fakeCities struct{}

func (fakeCities) ByID(_ context.Context, id string) (*cities.City, error) {
	return &cities.City{ID: id, Name: "Test"}, nil
}

type fakeAudit struct{ actions []string }

func (a *fakeAudit) Record(_ context.Context, _, _ string, _ *string, action, _ string, _ any) error {
	a.actions = append(a.actions, action)
	return nil
}

// env is one feed of a city, with the module that serves it.
type env struct {
	module *Module
	audit  *fakeAudit
	feed   string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	feed := ids.New()
	catalog := &fakeFeeds{
		feeds: map[string]*feeds.Feed{feed: {ID: feed, CityID: testCity, Name: "Test"}},
		path:  writeFeed(t),
	}
	editor := editing.New(dbtest.New(t, editing.Migrations()), catalog, config.Config{DataDir: t.TempDir()})
	audit := &fakeAudit{}
	return &env{module: New(editor, catalog, fakeCities{}, audit), audit: audit, feed: feed}
}

// serve returns the routes with the given user signed in.
func (e *env) serve(user *auth.User) http.Handler {
	mux := http.NewServeMux()
	e.module.Routes(mux, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), user)))
		})
	})
	return mux
}

func admin() *auth.User {
	return &auth.User{ID: ids.New(), CityID: testCity, Email: "admin@test.org", Role: auth.RoleAdmin}
}

// writeFeed writes a feed with three stops, an agency and an empty service calendar.
func writeFeed(t *testing.T) string {
	t.Helper()
	files := map[string]string{
		"agency.txt":     "agency_id,agency_name,agency_url,agency_timezone\n1,Test,https://example.org,Europe/Istanbul\n",
		"stops.txt":      "stop_id,stop_name,stop_lat,stop_lon\nS1,Alpha,41.0,29.0\nS2,Beta,41.01,29.01\nS3,Gamma,41.02,29.02\n",
		"routes.txt":     "route_id,agency_id,route_short_name,route_long_name,route_type\n",
		"calendar.txt":   "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nWK,1,1,1,1,1,0,0,20260101,20261231\n",
		"trips.txt":      "route_id,service_id,trip_id\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n",
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "feed.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func call(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body.String(), err)
	}
}

func TestFeedAccessRule(t *testing.T) {
	e := newEnv(t)
	editorOfFeed := &auth.User{ID: ids.New(), CityID: testCity, Email: "e@test.org", Role: auth.RoleEditor, FeedIDs: []string{e.feed}}
	editorElsewhere := &auth.User{ID: ids.New(), CityID: testCity, Email: "x@test.org", Role: auth.RoleEditor}
	otherCity := &auth.User{ID: ids.New(), CityID: ids.New(), Email: "o@test.org", Role: auth.RoleAdmin}
	cases := []struct {
		name string
		user *auth.User
		feed string
		want int
	}{
		{"admin of the city", admin(), e.feed, http.StatusOK},
		{"editor given the feed", editorOfFeed, e.feed, http.StatusOK},
		{"editor not given the feed", editorElsewhere, e.feed, http.StatusNotFound},
		{"admin of another city", otherCity, e.feed, http.StatusNotFound},
		{"feed that does not exist", admin(), ids.New(), http.StatusNotFound},
		{"feed id that is not a UUID", admin(), "not-a-uuid", http.StatusNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := call(t, e.serve(c.user), http.MethodGet, "/admin/v1/feeds/"+c.feed+"/lines", nil)
			if rec.Code != c.want {
				t.Errorf("status = %d, want %d", rec.Code, c.want)
			}
		})
	}
}

func TestCreateReadChangeDelete(t *testing.T) {
	e := newEnv(t)
	h := e.serve(admin())
	base := "/admin/v1/feeds/" + e.feed + "/lines"

	created := call(t, h, http.MethodPost, base, map[string]any{
		"shortName": "10", "longName": "", "type": 3, "stopIds": []string{"S1", "S2", "S3"},
		"minutes": 20, "bothDirections": false, "ring": false, "carriesCars": false, "approximate": true,
		"schedules": []map[string]any{{
			"days": []bool{true, true, true, true, true, false, false}, "startDate": "20260101", "endDate": "20261231",
			"bands": []map[string]any{{"from": "07:00", "to": "07:40", "every": 20}},
		}},
	})
	if created.Code != http.StatusOK {
		t.Fatalf("create = %d %s", created.Code, created.Body)
	}
	var id struct {
		ID string `json:"id"`
	}
	decode(t, created, &id)
	if len(e.audit.actions) != 1 || e.audit.actions[0] != "line_created" {
		t.Errorf("audit = %v, want line_created", e.audit.actions)
	}

	var list []adminLine
	decode(t, call(t, h, http.MethodGet, base, nil), &list)
	if len(list) != 1 || list[0].ID != id.ID || list[0].TripCount != 3 || !list[0].Approximate || *list[0].ShortName != "10" {
		t.Fatalf("list = %+v, want the new line with 3 trips", list)
	}

	var detail adminLineDetail
	decode(t, call(t, h, http.MethodGet, base+"/"+id.ID, nil), &detail)
	if len(detail.Directions) != 1 || len(detail.Directions[0].Stops) != 3 || detail.Directions[0].Stops[1].Name != "Beta" {
		t.Fatalf("detail = %+v, want one direction with 3 stops", detail)
	}
	schedule := detail.Directions[0].Schedules[0]
	if schedule.TripCount != 3 || len(schedule.Days) != 7 || !schedule.Days[0] || schedule.Days[5] {
		t.Fatalf("schedule = %+v, want 3 weekday trips", schedule)
	}

	rec := call(t, h, http.MethodPut, base+"/"+id.ID+"/schedule", map[string]any{
		"templateTripId": schedule.TemplateTripID, "serviceId": schedule.ServiceID,
		"bands": []map[string]any{{"from": "09:00", "to": "09:00", "every": nil}},
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("change schedule = %d %s", rec.Code, rec.Body)
	}
	decode(t, call(t, h, http.MethodGet, base, nil), &list)
	if list[0].TripCount != 1 {
		t.Fatalf("after schedule change trip count = %d, want 1", list[0].TripCount)
	}

	decode(t, call(t, h, http.MethodGet, base+"/"+id.ID, nil), &detail)
	rec = call(t, h, http.MethodPut, base+"/"+id.ID+"/stops", map[string]any{
		"templateTripId": detail.Directions[0].TemplateTripID, "stopIds": []string{"S1", "S3"}, "minutes": 10,
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("change stops = %d %s", rec.Code, rec.Body)
	}
	decode(t, call(t, h, http.MethodGet, base+"/"+id.ID, nil), &detail)
	if len(detail.Directions) != 1 || len(detail.Directions[0].Stops) != 2 {
		t.Fatalf("after stops change = %+v, want 2 stops", detail.Directions)
	}

	if rec := call(t, h, http.MethodPut, base+"/"+id.ID+"/cars", map[string]any{"carriesCars": true}); rec.Code != http.StatusNoContent {
		t.Fatalf("cars = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodPut, base+"/"+id.ID+"/approximate", map[string]any{"approximate": false}); rec.Code != http.StatusNoContent {
		t.Fatalf("approximate = %d", rec.Code)
	}
	decode(t, call(t, h, http.MethodGet, base, nil), &list)
	if !list[0].CarriesCars || list[0].Approximate {
		t.Fatalf("flags = cars %v approximate %v, want true and false", list[0].CarriesCars, list[0].Approximate)
	}

	if rec := call(t, h, http.MethodDelete, base+"/"+id.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	decode(t, call(t, h, http.MethodGet, base, nil), &list)
	if len(list) != 0 {
		t.Fatalf("after delete list = %+v, want none", list)
	}
	if rec := call(t, h, http.MethodGet, base+"/"+id.ID, nil); rec.Code != http.StatusNotFound {
		t.Errorf("get deleted line = %d, want 404", rec.Code)
	}
}

func TestImportTimetableCSV(t *testing.T) {
	e := newEnv(t)
	h := e.serve(admin())
	importPath := "/admin/v1/feeds/" + e.feed + "/lines/import"
	csv := "Line,Direction,Stop,06:00,06:10\n" +
		"12,Kadikoy,Alpha,06:00,06:10\n" +
		"12,Kadikoy,Beta,06:05,06:15\n"
	request := map[string]any{
		"csv": csv, "days": []bool{true, true, true, true, true, false, false},
		"startDate": "20260101", "endDate": "20261231", "type": 3, "newStops": []any{}, "apply": false,
	}

	rec := call(t, h, http.MethodPost, importPath, request)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	var result importResult
	decode(t, rec, &result)
	if len(result.Lines) != 1 || result.Lines[0].Name != "12" || result.Lines[0].Trips != 2 || result.Lines[0].Stops != 2 {
		t.Fatalf("preview lines = %+v, want line 12 with 2 stops and 2 trips", result.Lines)
	}
	if len(result.MissingStops) != 0 || len(result.Problems) != 0 {
		t.Fatalf("preview missing %v problems %v, want none", result.MissingStops, result.Problems)
	}
	if len(e.audit.actions) != 0 {
		t.Fatalf("preview wrote history: %v", e.audit.actions)
	}

	request["apply"] = true
	if rec := call(t, h, http.MethodPost, importPath, request); rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	var list []adminLine
	decode(t, call(t, h, http.MethodGet, "/admin/v1/feeds/"+e.feed+"/lines", nil), &list)
	if len(list) != 1 || *list[0].ShortName != "12" || list[0].TripCount != 2 {
		t.Fatalf("list after import = %+v, want line 12 with 2 trips", list)
	}
}

func TestDecodePolyline(t *testing.T) {
	// The example from the polyline format's own description, at precision 5.
	got := decodePolyline("_p~iF~ps|U_ulLnnqC_mqNvxq`@", 5)
	want := []editing.LatLon{{Latitude: 38.5, Longitude: -120.2}, {Latitude: 40.7, Longitude: -120.95}, {Latitude: 43.252, Longitude: -126.453}}
	if len(got) != len(want) {
		t.Fatalf("decoded %d points, want %d", len(got), len(want))
	}
	for i := range want {
		if math.Abs(got[i].Latitude-want[i].Latitude) > 1e-9 || math.Abs(got[i].Longitude-want[i].Longitude) > 1e-9 {
			t.Errorf("point %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
