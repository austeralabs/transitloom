package editing

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/publishing"
	"github.com/austeralabs/transitloom/internal/realtime"
)

// fakeFeeds is the feeds module as the panel sees it, with its state in memory.
type fakeFeeds struct {
	sourceStore
	feeds     []*feeds.Feed
	checks    map[string]*feeds.Check
	upstream  map[string]string
	alerts    []feeds.Alert
	selection feeds.Selection
	checked   []string
}

func (f *fakeFeeds) VehicleSource(context.Context, string) (*feeds.VehicleSource, error) {
	return nil, feeds.ErrNotFound
}

func (f *fakeFeeds) ByID(_ context.Context, id string) (*feeds.Feed, error) {
	for _, feed := range f.feeds {
		if feed.ID == id {
			return feed, nil
		}
	}
	return nil, feeds.ErrNotFound
}

func (f *fakeFeeds) ByCity(_ context.Context, cityID string) ([]*feeds.Feed, error) {
	var out []*feeds.Feed
	for _, feed := range f.feeds {
		if feed.CityID == cityID {
			out = append(out, feed)
		}
	}
	return out, nil
}

func (f *fakeFeeds) Create(_ context.Context, cityID, name string) (*feeds.Feed, error) {
	feed := &feeds.Feed{ID: ids.New(), CityID: cityID, Name: strings.TrimSpace(name)}
	f.feeds = append(f.feeds, feed)
	return feed, nil
}

func (f *fakeFeeds) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.feeds = slices.DeleteFunc(f.feeds, func(feed *feeds.Feed) bool { return feed.ID == id })
	return nil
}

func (f *fakeFeeds) Latest(_ context.Context, id string) (*feeds.Check, error) {
	return f.checks[id], nil
}

// accepted is a check the validator passed, stored at a path the test can name.
func accepted(source, stored string) *feeds.Check {
	return &feeds.Check{ID: ids.New(), Source: source, Status: feeds.Accepted, StoredPath: stored, CheckedForDate: time.Now()}
}

func (f *fakeFeeds) record(id string, c *feeds.Check) *feeds.Check {
	if f.checks == nil {
		f.checks = map[string]*feeds.Check{}
	}
	f.checks[id] = c
	f.checked = append(f.checked, c.Source)
	return c
}

func (f *fakeFeeds) Check(_ context.Context, id, source string) (*feeds.Check, error) {
	return f.record(id, accepted(source, "address.zip")), nil
}

func (f *fakeFeeds) CheckUpload(_ context.Context, id, _ string, r io.Reader) (*feeds.Check, error) {
	if body, _ := io.ReadAll(r); string(body) == "too large" {
		return &feeds.Check{FeedID: id, Status: feeds.Rejected, RejectionCode: feeds.RejectTooLarge}, nil
	}
	return f.record(id, accepted(feeds.SourceUpload, "upload.zip")), nil
}

func (f *fakeFeeds) CheckRecorded(_ context.Context, id, _, recordedSource string) (*feeds.Check, error) {
	return f.record(id, accepted(recordedSource, "stored.zip")), nil
}

func (f *fakeFeeds) SetRealtimeURL(_ context.Context, id string, url *string) error {
	feed, _ := f.ByID(context.Background(), id)
	feed.RealtimeURL = url
	return nil
}

func (f *fakeFeeds) ProbeRealtime(context.Context, string) (bool, bool)   { return true, true }
func (f *fakeFeeds) MarkCorrectionsDropped(context.Context, string) error { return nil }
func (f *fakeFeeds) CreateVehicleKey(context.Context, string) (string, error) {
	return "key-for-test", nil
}
func (f *fakeFeeds) HasVehicleKey(context.Context, string) (bool, error) { return false, nil }

func (f *fakeFeeds) Alert(_ context.Context, feedID, alertID string) (*feeds.Alert, error) {
	for _, a := range f.alerts {
		if a.FeedID == feedID && a.ID == ids.Normal(alertID) {
			return &a, nil
		}
	}
	return nil, feeds.ErrNotFound
}

func (f *fakeFeeds) ActiveAlerts(_ context.Context, feedID string, now time.Time) ([]feeds.Alert, error) {
	var out []feeds.Alert
	for _, a := range f.alerts {
		if a.FeedID == feedID && (a.EndsAt == nil || a.EndsAt.After(now)) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeFeeds) ActiveAlertsForCity(ctx context.Context, cityID string, now time.Time) ([]feeds.Alert, error) {
	var out []feeds.Alert
	for _, a := range f.alerts {
		if a.CityID == cityID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeFeeds) AddAlert(_ context.Context, a feeds.Alert) (*feeds.Alert, error) {
	a.ID = ids.New()
	a.CreatedAt = time.Now()
	f.alerts = append(f.alerts, a)
	return &a, nil
}

func (f *fakeFeeds) RemoveAlert(_ context.Context, _, alertID string) error {
	f.alerts = slices.DeleteFunc(f.alerts, func(a feeds.Alert) bool { return a.ID == alertID })
	return nil
}

func (f *fakeFeeds) UpstreamFile(_ context.Context, id string) (string, string, error) {
	return f.upstream[id], "", nil
}

func (f *fakeFeeds) UpstreamSource(context.Context, string) (string, error) { return "", nil }

func (f *fakeFeeds) Publishable(context.Context, string, time.Time) (feeds.Selection, error) {
	return f.selection, nil
}

type fakePublishing struct {
	release *publishing.Release
	live    string
}

func (p fakePublishing) ActiveRelease(context.Context, string) (*publishing.Release, error) {
	return p.release, nil
}

func (p fakePublishing) FeedFile(string, int, string) string { return p.live }

type fakeAudit struct {
	actions                []string
	actor, subject, feedID string
	details                any
}

func (a *fakeAudit) Record(_ context.Context, _ string, actor string, feedID *string, action, subject string, details any) error {
	a.actor, a.subject, a.details = actor, subject, details
	if feedID != nil {
		a.feedID = *feedID
	}
	a.actions = append(a.actions, action)
	return nil
}

type fakeVehicles struct{}

func (fakeVehicles) Counts(string) (int, int)                        { return 0, 0 }
func (fakeVehicles) Snapshot(string) (time.Time, []realtime.Vehicle) { return time.Time{}, nil }

// harness serves the panel's routes for one signed-in user at a time.
type harness struct {
	t        *testing.T
	m        *Module
	feeds    *fakeFeeds
	pub      fakePublishing
	audit    *fakeAudit
	vehicles PanelVehicles
	cityA    string
	feedA    string
	feedB    string
	feedX    string
	admin    *auth.User
	usr      *auth.User
}

// signedInAs puts the user on every request, as accounts' RequireUser does.
func signedInAs(u *auth.User) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		})
	}
}

// gtfsZip writes a zip with the given files and returns its path.
func gtfsZip(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "feed.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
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
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// sampleFeed is a small valid-looking feed: one line, one trip, two stops.
func sampleFeed(t *testing.T) string {
	return gtfsZip(t, map[string]string{
		"agency.txt":     "agency_id,agency_name,agency_url,agency_timezone\n1,Test,https://example.com,Europe/Istanbul\n",
		"stops.txt":      "stop_id,stop_name,stop_lat,stop_lon\nS1,Old,39.9,32.8\nS2,Second,39.91,32.81\n",
		"routes.txt":     "route_id,agency_id,route_short_name,route_long_name,route_type\nR1,1,5,Line Five,3\n",
		"calendar.txt":   "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nWK,1,1,1,1,1,0,0,20260101,20261231\n",
		"trips.txt":      "route_id,service_id,trip_id\nR1,WK,T1\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1,08:00:00,08:00:00,S1,1\nT1,08:10:00,08:10:00,S2,2\n",
	})
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, feeds: &fakeFeeds{upstream: map[string]string{}}, audit: &fakeAudit{}, cityA: ids.New()}
	h.m = New(dbtest.New(t, Migrations()), h.feeds, config.Config{DataDir: t.TempDir()})
	h.pub = fakePublishing{live: filepath.Join(t.TempDir(), "missing.zip")}
	h.vehicles = fakeVehicles{}
	h.feedA = h.addFeed(h.cityA, "Agency A")
	h.feedB = h.addFeed(h.cityA, "Agency B")
	h.feedX = h.addFeed(ids.New(), "Other City")
	h.admin = &auth.User{ID: ids.New(), CityID: h.cityA, Email: "admin@example.test", Role: auth.RoleAdmin}
	h.usr = &auth.User{ID: ids.New(), CityID: h.cityA, Email: "editor@example.test", Role: auth.RoleEditor, FeedIDs: []string{h.feedA}}
	return h
}

// addFeed adds a feed of the city with its own file, which the editing core builds from.
func (h *harness) addFeed(cityID, name string) string {
	feed, _ := h.feeds.Create(context.Background(), cityID, name)
	h.feeds.upstream[feed.ID] = sampleFeed(h.t)
	h.feeds.record(feed.ID, accepted(feeds.SourceUpload, h.feeds.upstream[feed.ID]))
	return feed.ID
}

// serve sends a request as user u and returns the response.
func (h *harness) serve(u *auth.User, method, path string, body any) *httptest.ResponseRecorder {
	h.t.Helper()
	mux := http.NewServeMux()
	h.m.Routes(mux, signedInAs(u), PanelDeps{Feeds: h.feeds, Audit: h.audit, Publishing: h.pub, Vehicles: h.vehicles})
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			h.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// decode reads a JSON response into v and checks its status.
func decode(t *testing.T, rec *httptest.ResponseRecorder, status int, v any) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body %s", rec.Code, status, rec.Body.String())
	}
	if v != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
			t.Fatalf("decoding %s: %v", rec.Body.String(), err)
		}
	}
}

func TestFeedAccessAnswersNotFoundOutsideTheUsersFeeds(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		name string
		u    *auth.User
		path string
	}{
		{"feed of another city, admin", h.admin, "/admin/v1/feeds/" + h.feedX},
		{"feed of the city the editor may not change", h.usr, "/admin/v1/feeds/" + h.feedB + "/stops"},
		{"feed of another city, editor", h.usr, "/admin/v1/feeds/" + h.feedX},
		{"path that is not an id", h.admin, "/admin/v1/feeds/not-a-uuid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := h.serve(tc.u, http.MethodGet, tc.path, nil)
			if rec.Code != http.StatusNotFound {
				t.Errorf("status = %d, want 404", rec.Code)
			}
		})
	}
	var detail adminFeedDetail
	decode(t, h.serve(h.usr, http.MethodGet, "/admin/v1/feeds/"+h.feedA, nil), http.StatusOK, &detail)
	if detail.Feed.Name != "Agency A" || !detail.HasFile {
		t.Errorf("detail = %+v; want Agency A with a file", detail)
	}
}

func TestListFeedsShowsOnlyTheUsersFeeds(t *testing.T) {
	h := newHarness(t)
	var admin []adminFeed
	decode(t, h.serve(h.admin, http.MethodGet, "/admin/v1/feeds", nil), http.StatusOK, &admin)
	if len(admin) != 2 {
		t.Errorf("admin sees %d feeds, want 2", len(admin))
	}
	var editor []adminFeed
	decode(t, h.serve(h.usr, http.MethodGet, "/admin/v1/feeds", nil), http.StatusOK, &editor)
	if len(editor) != 1 || editor[0].ID != h.feedA {
		t.Errorf("editor sees %+v, want only Agency A", editor)
	}
}

func TestEditingAStopIsSavedAndReadBack(t *testing.T) {
	h := newHarness(t)
	stop := map[string]any{"name": "New name", "code": "", "latitude": 39.9, "longitude": 32.8}
	rec := h.serve(h.admin, http.MethodPut, "/admin/v1/feeds/"+h.feedA+"/stops/S1", stop)
	decode(t, rec, http.StatusNoContent, nil)

	var page adminStopsPage
	decode(t, h.serve(h.admin, http.MethodGet, "/admin/v1/feeds/"+h.feedA+"/stops?q=New", nil), http.StatusOK, &page)
	if page.Total != 1 || len(page.Stops) != 1 || page.Stops[0].Name != "New name" || !page.Stops[0].Edited {
		t.Errorf("stops = %+v, want the edited S1", page)
	}
	if !slices.Contains(h.audit.actions, "edit_stops") {
		t.Errorf("audit actions = %v, want edit_stops", h.audit.actions)
	}
}

func TestPanelVehiclesAccess(t *testing.T) {
	h := newHarness(t)
	path := func(id string) string { return "/admin/v1/feeds/" + id + "/vehicles" }
	for _, tc := range []struct {
		user *auth.User
		id   string
		want int
	}{
		{h.usr, h.feedA, http.StatusOK},
		{h.usr, h.feedB, http.StatusNotFound},
		{h.usr, h.feedX, http.StatusNotFound},
		{h.admin, h.feedB, http.StatusOK},
		{h.admin, h.feedX, http.StatusNotFound},
		{h.admin, "invalid", http.StatusNotFound},
		{h.admin, ids.New(), http.StatusNotFound},
	} {
		rec := h.serve(tc.user, http.MethodGet, path(tc.id), nil)
		if rec.Code != tc.want {
			t.Errorf("%s GET %s: got %d, want %d", tc.user.Role, path(tc.id), rec.Code, tc.want)
		}
	}
	mux := http.NewServeMux()
	reject := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { httpx.Unauthorized(w) })
	}
	h.m.Routes(mux, reject, PanelDeps{Feeds: h.feeds, Vehicles: h.vehicles})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path(h.feedA), nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: got %d, want 401", rec.Code)
	}
}

func TestPanelVehiclesSnapshot(t *testing.T) {
	h := newHarness(t)
	now := time.Date(2026, 12, 18, 5, 0, 0, 0, time.UTC)
	store := realtime.NewStore(func() time.Time { return now })
	h.vehicles = store
	zero, speed := float32(0), float32(36)
	store.Upsert(h.feedA, h.feeds.upstream[h.feedA], []realtime.VehicleReport{
		{ID: "B", Latitude: 41, Longitude: 29},
		{ID: "A", Latitude: 39.9, Longitude: 32.8, Bearing: &zero, SpeedKmh: &speed, TripID: "T1"},
		{ID: "C", Latitude: 41, Longitude: 29, Line: "R1", SpeedKmh: &zero},
	})
	store.Upsert(h.feedB, "", []realtime.VehicleReport{{ID: "other"}})
	base := "/admin/v1/feeds/" + h.feedA
	decode(t, h.serve(h.usr, http.MethodPut, base+"/routes/R1", map[string]string{"shortName": "Draft"}), http.StatusNoContent, nil)

	now = now.Add(5 * time.Minute)
	rec := h.serve(h.usr, http.MethodGet, base+"/vehicles", nil)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("live positions must not be cached")
	}
	var got, want map[string]any
	decode(t, rec, http.StatusOK, &got)
	const expected = `{
		"asOf":"2026-12-18T05:05:00Z", "source":"gps", "vehicles":[
			{"id":"A","latitude":39.9,"longitude":32.8,"recordedAt":"2026-12-18T05:00:00Z",
			 "bearing":0,"speedKmh":36,"routeId":"R1","routeLabel":"5","tripId":"T1",
			 "stopId":"S1","stopName":"Old","delaySeconds":0},
			{"id":"B","latitude":41,"longitude":29,"recordedAt":"2026-12-18T05:00:00Z",
			 "bearing":null,"speedKmh":null,"routeId":null,"routeLabel":null,"tripId":null,
			 "stopId":null,"stopName":null,"delaySeconds":null},
			{"id":"C","latitude":41,"longitude":29,"recordedAt":"2026-12-18T05:00:00Z",
			 "bearing":null,"speedKmh":0,"routeId":"R1","routeLabel":"5","tripId":null,
			 "stopId":null,"stopName":null,"delaySeconds":null}
		]
	}`
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unexpected vehicle snapshot: %s", rec.Body.String())
	}
	now = now.Add(time.Second)
	var empty struct{ Vehicles []any }
	decode(t, h.serve(h.usr, http.MethodGet, base+"/vehicles", nil), http.StatusOK, &empty)
	if empty.Vehicles == nil || len(empty.Vehicles) != 0 {
		t.Errorf("after five minutes and one second, want [], got %#v", empty.Vehicles)
	}
}

func TestServiceAlertsAddListRemove(t *testing.T) {
	h := newHarness(t)
	path := "/admin/v1/feeds/" + h.feedA + "/service-alerts"
	var created struct {
		ID string `json:"id"`
	}
	alert := map[string]any{"title": "Detour", "description": "", "effect": "DETOUR", "routeId": "R1", "stopId": nil, "endsAt": nil}
	decode(t, h.serve(h.usr, http.MethodPost, path, alert), http.StatusOK, &created)
	if !ids.Valid(created.ID) {
		t.Fatalf("created id = %q, want a UUID", created.ID)
	}

	var state realtimeState
	decode(t, h.serve(h.usr, http.MethodGet, path, nil), http.StatusOK, &state)
	if len(state.Alerts) != 1 || state.Alerts[0].Effect != "detour" || state.Alerts[0].RouteID == nil || *state.Alerts[0].RouteID != "R1" {
		t.Fatalf("alerts = %+v, want the detour on R1", state.Alerts)
	}

	decode(t, h.serve(h.usr, http.MethodDelete, path+"/"+created.ID, nil), http.StatusNoContent, nil)
	decode(t, h.serve(h.usr, http.MethodGet, path, nil), http.StatusOK, &state)
	if len(state.Alerts) != 0 {
		t.Errorf("alerts after removal = %+v, want none", state.Alerts)
	}
}

func TestEndedAlertCanBeRemovedButNotThroughAnotherFeed(t *testing.T) {
	h := newHarness(t)
	ended := time.Now().Add(-time.Hour)
	id := ids.New()
	h.feeds.alerts = append(h.feeds.alerts, feeds.Alert{ID: id, CityID: h.cityA, FeedID: h.feedA, Title: "Ended", EndsAt: &ended})

	decode(t, h.serve(h.admin, http.MethodDelete, "/admin/v1/feeds/"+h.feedB+"/service-alerts/"+id, nil), http.StatusNotFound, nil)
	decode(t, h.serve(h.admin, http.MethodDelete, "/admin/v1/feeds/"+h.feedA+"/service-alerts/"+id, nil), http.StatusNoContent, nil)
}

func TestOversizedUploadIsTooLarge(t *testing.T) {
	h := newHarness(t)
	mux := http.NewServeMux()
	h.m.Routes(mux, signedInAs(h.admin), PanelDeps{Feeds: h.feeds, Audit: h.audit, Publishing: h.pub, Vehicles: fakeVehicles{}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/v1/feeds/upload?name=Big", strings.NewReader("too large")))
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "exceeds the allowed size") {
		t.Fatalf("oversized upload: %d %s", rec.Code, rec.Body)
	}
}

// leavingReader is an upload whose sender goes away once it is read.
type leavingReader struct {
	io.Reader
	leave func()
}

func (r leavingReader) Read(p []byte) (int, error) {
	r.leave()
	return r.Reader.Read(p)
}

func TestAnUnreadableUploadLeavesNoAgencyWhenTheSenderLeaves(t *testing.T) {
	h := newHarness(t)
	before := len(h.feeds.feeds)
	mux := http.NewServeMux()
	h.m.Routes(mux, signedInAs(h.admin), PanelDeps{Feeds: h.feeds, Audit: h.audit, Publishing: h.pub, Vehicles: fakeVehicles{}})
	ctx, leave := context.WithCancel(context.Background())
	body := leavingReader{strings.NewReader("too large"), leave}
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, "/admin/v1/feeds/upload?name=Gone", body))
	if ctx.Err() == nil {
		t.Fatal("the upload was not read")
	}
	if len(h.feeds.feeds) != before {
		t.Fatalf("%d agencies, want %d", len(h.feeds.feeds), before)
	}
}

func TestCalendarDatesListServicesThatOnlyHaveDates(t *testing.T) {
	h := newHarness(t)
	h.feeds.upstream[h.feedA] = gtfsZip(t, map[string]string{
		"calendar.txt":       "service_id,monday,start_date,end_date\nWK,1,20260101,20261231\n",
		"calendar_dates.txt": "service_id,date,exception_type\nHOLIDAY,20260101,1\n",
	})
	path := "/admin/v1/feeds/" + h.feedA + "/calendar-dates"
	decode(t, h.serve(h.admin, http.MethodDelete, path+"/HOLIDAY/20260101", nil), http.StatusNoContent, nil)
	decode(t, h.serve(h.admin, http.MethodPost, path, map[string]string{"serviceId": "NEW", "date": "20260423", "exceptionType": "1"}), http.StatusNoContent, nil)

	var got adminCalendarDates
	decode(t, h.serve(h.admin, http.MethodGet, path, nil), http.StatusOK, &got)
	if !slices.Equal(got.ServiceIDs, []string{"HOLIDAY", "NEW", "WK"}) {
		t.Errorf("services = %v", got.ServiceIDs)
	}
	if len(got.Dates) != 1 || got.Dates[0].ServiceID != "NEW" {
		t.Errorf("dates = %+v", got.Dates)
	}
}

func TestServiceAlertRejectsUnknownLine(t *testing.T) {
	h := newHarness(t)
	alert := map[string]any{"title": "Detour", "effect": "detour", "routeId": "NOPE"}
	rec := h.serve(h.usr, http.MethodPost, "/admin/v1/feeds/"+h.feedA+"/service-alerts", alert)
	decode(t, rec, http.StatusBadRequest, nil)
	if !strings.Contains(rec.Body.String(), "The chosen line was not found.") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestCheckBuildsTheCorrectedFileAndRecordsTheCheck(t *testing.T) {
	h := newHarness(t)
	var feed adminFeed
	decode(t, h.serve(h.admin, http.MethodPost, "/admin/v1/feeds/"+h.feedA+"/check", nil), http.StatusOK, &feed)
	if feed.Status == nil || *feed.Status != "accepted" || !feed.Corrected {
		t.Errorf("feed = %+v, want an accepted panel check", feed)
	}
	if !slices.Contains(h.audit.actions, "checked") {
		t.Errorf("audit actions = %v, want checked", h.audit.actions)
	}
}

func TestCheckWithoutFileConflicts(t *testing.T) {
	h := newHarness(t)
	h.feeds.upstream[h.feedA] = ""
	rec := h.serve(h.admin, http.MethodPost, "/admin/v1/feeds/"+h.feedA+"/check", nil)
	decode(t, rec, http.StatusConflict, nil)
}

func TestAddingAgenciesIsForAdminsAndChecksTheAddress(t *testing.T) {
	h := newHarness(t)
	decode(t, h.serve(h.usr, http.MethodPost, "/admin/v1/feeds", map[string]string{"name": "New", "url": "https://8.8.8.8/x.zip"}), http.StatusForbidden, nil)

	// A private address is refused before anything is downloaded.
	rec := h.serve(h.admin, http.MethodPost, "/admin/v1/feeds", map[string]string{"name": "New", "url": "http://10.0.0.1/x.zip"})
	decode(t, rec, http.StatusBadRequest, nil)

	rec = h.serve(h.admin, http.MethodPost, "/admin/v1/feeds", map[string]string{"name": "Agency A", "url": "https://8.8.8.8/x.zip"})
	decode(t, rec, http.StatusConflict, nil)
}

func TestAddBlankFeedHasNoStatus(t *testing.T) {
	h := newHarness(t)
	body := map[string]string{"name": "Blank", "agencyUrl": "https://transitloom.example", "timeZone": "Europe/Istanbul"}
	var feed adminFeed
	decode(t, h.serve(h.admin, http.MethodPost, "/admin/v1/feeds/blank", body), http.StatusOK, &feed)
	if feed.Name != "Blank" || feed.Status != nil {
		t.Errorf("feed = %+v, want Blank with no status: an empty start is not checked for a person", feed)
	}

	bad := map[string]string{"name": "Bad", "agencyUrl": "ftp://example.test", "timeZone": "Europe/Istanbul"}
	decode(t, h.serve(h.admin, http.MethodPost, "/admin/v1/feeds/blank", bad), http.StatusBadRequest, nil)
}

func TestPublishPreviewComparesTheLiveFileWithTheNextOne(t *testing.T) {
	h := newHarness(t)
	live := gtfsZip(t, map[string]string{
		"routes.txt":     "route_id,route_short_name,route_long_name,route_type\nR0,9,Old,3\n",
		"trips.txt":      "route_id,service_id,trip_id\nR0,WK,T0\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT0,08:00:00,08:00:00,S8,1\nT0,08:05:00,08:05:00,S9,2\n",
	})
	next := sampleFeed(t)
	h.pub = fakePublishing{release: &publishing.Release{ID: "rel1", Feeds: []publishing.ReleaseFeed{{Name: "Agency A", Sha256: "old"}}}, live: live}
	h.feeds.selection = feeds.Selection{Feeds: []feeds.PublishableFeed{{Name: "Agency A", Path: next, SHA256: "new"}}}

	var preview publishImpact
	decode(t, h.serve(h.admin, http.MethodGet, "/admin/v1/publish/preview", nil), http.StatusOK, &preview)
	if preview.FirstPublish || len(preview.Feeds) != 1 {
		t.Fatalf("preview = %+v, want one feed and no first publish", preview)
	}
	got := preview.Feeds[0]
	want := feedImpact{Feed: "Agency A", LinesAdded: []string{"5"}, LinesRemoved: []string{"9"}, StopsAdded: 2, StopsRemoved: 2, TripsBefore: 1, TripsAfter: 1}
	if got.Feed != want.Feed || !slices.Equal(got.LinesAdded, want.LinesAdded) || !slices.Equal(got.LinesRemoved, want.LinesRemoved) ||
		got.StopsAdded != want.StopsAdded || got.StopsRemoved != want.StopsRemoved || got.TripsBefore != want.TripsBefore || got.TripsAfter != want.TripsAfter || got.IsNew {
		t.Errorf("impact = %+v, want %+v", got, want)
	}
}

func TestNaturalCompareOrdersLineNumbers(t *testing.T) {
	names := []string{"10", "5", "M2", "5A", "2"}
	slices.SortFunc(names, naturalCompare)
	if want := []string{"2", "5", "5A", "10", "M2"}; !slices.Equal(names, want) {
		t.Errorf("sorted = %v, want %v", names, want)
	}
}

func TestRepairPreviewCountsTripsSeparatelyWithoutSaving(t *testing.T) {
	h := newHarness(t)
	h.feeds.upstream[h.feedA] = gtfsZip(t, map[string]string{
		FileTrips: "route_id,service_id,trip_id\nR,WK,T\nR,WK,SHORT\n",
		FileStopTimes: "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"T,08:00:00,08:00:00,S1,1\nT,07:40:00,07:40:00,S2,2\nT,07:50:00,07:50:00,S3,3\n" +
			"SHORT,09:00:00,09:00:00,S1,1\nORPHAN,10:00:00,10:00:00,S2,1\n",
	})
	path := "/admin/v1/feeds/" + h.feedA
	for _, kind := range []string{"fixStopTimes", "removeBrokenTrips"} {
		var impact struct{ Trips, StopTimes int }
		decode(t, h.serve(h.usr, http.MethodGet, path+"/repairs/preview?kind="+kind, nil), http.StatusOK, &impact)
		if impact.Trips != 1 || impact.StopTimes != 2 {
			t.Fatalf("%s: got %+v, want one trip and two stop times", kind, impact)
		}
	}
	var detail adminFeedDetail
	decode(t, h.serve(h.usr, http.MethodGet, path, nil), http.StatusOK, &detail)
	if detail.Feed.Unpublished || detail.EditCount != 0 || detail.RemovesBrokenTrips || detail.FixesStopTimes {
		t.Fatal("preview changed the draft")
	}
	decode(t, h.serve(h.usr, http.MethodGet, "/admin/v1/feeds/"+h.feedB+"/repairs/preview?kind=fixStopTimes", nil), http.StatusNotFound, nil)
	decode(t, h.serve(h.admin, http.MethodGet, path+"/repairs/preview?kind=unknown", nil), http.StatusBadRequest, nil)
	// With both trips already removed in the draft, only the orphan stop time remains to exclude.
	for _, id := range []string{"T", "SHORT"} {
		if err := h.m.SetTripRemoved(context.Background(), h.feedA, id, true); err != nil {
			t.Fatal(err)
		}
	}
	for kind, want := range map[string]int{"fixStopTimes": 0, "removeBrokenTrips": 1} {
		var impact struct{ Trips, StopTimes int }
		decode(t, h.serve(h.usr, http.MethodGet, path+"/repairs/preview?kind="+kind, nil), http.StatusOK, &impact)
		if impact.Trips != 0 || impact.StopTimes != want {
			t.Fatalf("%s after draft removals: got %+v, want no trips and %d stop times", kind, impact, want)
		}
	}
	h.feeds.upstream[h.feedA] = ""
	decode(t, h.serve(h.admin, http.MethodGet, path+"/repairs/preview?kind=fixStopTimes", nil), http.StatusConflict, nil)
}

func TestTripProblemCountFollowsLineAndSearch(t *testing.T) {
	h := newHarness(t)
	h.feeds.upstream[h.feedA] = gtfsZip(t, map[string]string{
		"routes.txt": "route_id,route_short_name,route_long_name,route_type\nA,1,Konak,0\nB,2,Metro,1\n",
		FileTrips:    "route_id,service_id,trip_id\nA,WK,T1\nA,WK,T2\nB,WK,T3\n",
		FileStopTimes: "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"T1,08:00:00,07:50:00,S,1\nT2,08:00:00,08:00:00,S,1\nT3,08:00:00,07:45:00,S,1\n",
	})
	for _, tc := range []struct {
		query           string
		total, problems int
	}{
		{"", 3, 2},
		{"routeId=A", 2, 1},
		{"routeId=A&problems=true", 1, 1},
		{"routeId=A&q=T2", 1, 0},
		{"q=T2&problems=true", 0, 0},
	} {
		var result adminTripsPage
		decode(t, h.serve(h.usr, http.MethodGet, "/admin/v1/feeds/"+h.feedA+"/trips?"+tc.query, nil), http.StatusOK, &result)
		if result.Total != tc.total || result.ProblemTrips != tc.problems {
			t.Errorf("%s: total %d, problems %d, want %d and %d", tc.query, result.Total, result.ProblemTrips, tc.total, tc.problems)
		}
	}
}
