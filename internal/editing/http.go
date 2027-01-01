package editing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/publishing"
	"github.com/austeralabs/transitloom/internal/realtime"
)

// PanelFeeds is what the panel's feed endpoints need of the feeds module. The signatures are those of *feeds.Module.
type PanelFeeds interface {
	sourceStore
	ByID(ctx context.Context, id string) (*feeds.Feed, error)
	ByCity(ctx context.Context, cityID string) ([]*feeds.Feed, error)
	Create(ctx context.Context, cityID, name string) (*feeds.Feed, error)
	Delete(ctx context.Context, feedID string) error
	Latest(ctx context.Context, feedID string) (*feeds.Check, error)
	Check(ctx context.Context, feedID, source string) (*feeds.Check, error)
	CheckUpload(ctx context.Context, feedID, name string, r io.Reader) (*feeds.Check, error)
	CheckRecorded(ctx context.Context, feedID, path, recordedSource string) (*feeds.Check, error)
	SetRealtimeURL(ctx context.Context, feedID string, url *string) error
	ProbeRealtime(ctx context.Context, url string) (reachable, realtime bool)
	MarkCorrectionsDropped(ctx context.Context, feedID string) error
	CreateVehicleKey(ctx context.Context, feedID string) (string, error)
	HasVehicleKey(ctx context.Context, feedID string) (bool, error)
	Alert(ctx context.Context, feedID, alertID string) (*feeds.Alert, error)
	ActiveAlerts(ctx context.Context, feedID string, now time.Time) ([]feeds.Alert, error)
	ActiveAlertsForCity(ctx context.Context, cityID string, now time.Time) ([]feeds.Alert, error)
	AddAlert(ctx context.Context, a feeds.Alert) (*feeds.Alert, error)
	RemoveAlert(ctx context.Context, cityID, alertID string) error
	UpstreamFile(ctx context.Context, feedID string) (path, source string, err error)
	UpstreamSource(ctx context.Context, feedID string) (string, error)
	Publishable(ctx context.Context, cityID string, day time.Time) (feeds.Selection, error)
}

// PanelAudit records a change in the history; accounts implements it.
type PanelAudit interface {
	Record(ctx context.Context, cityID, actor string, feedID *string, action, subject string, details any) error
}

// PanelPublishing is what the panel needs of the publishing module.
type PanelPublishing interface {
	ActiveRelease(ctx context.Context, cityID string) (*publishing.Release, error)
	FeedFile(releaseID string, index int, sha256 string) string
}

// PanelVehicles reads a feed's live positions from the realtime store.
type PanelVehicles interface {
	Counts(feedID string) (active, matched int)
	Snapshot(feedID string) (time.Time, []realtime.Vehicle)
}

// PanelDeps are the other modules' parts the panel's endpoints use.
type PanelDeps struct {
	Feeds          PanelFeeds
	Audit          PanelAudit
	Publishing     PanelPublishing
	Vehicles       PanelVehicles
	VehicleSources PanelVehicleSources
}

type panel struct {
	m *Module
	PanelDeps
}

// feedHandler serves a request about one feed the signed-in user may edit.
type feedHandler func(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed)

// Routes mounts the panel's feed endpoints. All are behind requireUser; the feed routes also answer 404 for a feed
// of another city or one the user may not edit, so that its existence is not revealed.
func (m *Module) Routes(mux *http.ServeMux, requireUser httpx.Middleware, deps PanelDeps) {
	p := &panel{m: m, PanelDeps: deps}
	signedIn := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, requireUser(h)) }
	signedIn("GET /admin/v1/feeds", p.listFeeds)
	signedIn("GET /admin/v1/publish/preview", p.publishPreview)
	signedIn("POST /admin/v1/feeds", p.addFeedFromAddress)
	signedIn("POST /admin/v1/feeds/upload", p.addFeedFromFile)
	signedIn("POST /admin/v1/feeds/blank", p.addBlankFeed)

	feed := func(pattern string, h feedHandler) { p.feedRoute(mux, requireUser, pattern, h) }
	feed("GET /admin/v1/feeds/{feedID}", p.getFeed)
	feed("GET /admin/v1/feeds/{feedID}/stops", p.listStops)
	feed("POST /admin/v1/feeds/{feedID}/stops", p.addStop)
	feed("PUT /admin/v1/feeds/{feedID}/stops/{stopID}", p.saveStop)
	feed("POST /admin/v1/feeds/{feedID}/stops/import", p.importStops)
	feed("GET /admin/v1/feeds/{feedID}/routes", p.listRoutes)
	feed("POST /admin/v1/feeds/{feedID}/routes", p.addRoute)
	feed("PUT /admin/v1/feeds/{feedID}/routes/{routeID}", p.saveRoute)
	feed("GET /admin/v1/feeds/{feedID}/services", p.listServices)
	feed("POST /admin/v1/feeds/{feedID}/services", p.addService)
	feed("PUT /admin/v1/feeds/{feedID}/services/{serviceID}", p.saveService)
	feed("GET /admin/v1/feeds/{feedID}/calendar-dates", p.listCalendarDates)
	feed("POST /admin/v1/feeds/{feedID}/calendar-dates", p.saveCalendarDate)
	feed("DELETE /admin/v1/feeds/{feedID}/calendar-dates/{serviceID}/{date}", p.removeCalendarDate)
	feed("GET /admin/v1/feeds/{feedID}/calendar-recovery", p.getCalendarRecovery)
	feed("PUT /admin/v1/feeds/{feedID}/calendar-recovery", p.saveCalendarRecovery)
	feed("GET /admin/v1/feeds/{feedID}/trips", p.listTrips)
	feed("POST /admin/v1/feeds/{feedID}/trips", p.addTrip)
	feed("GET /admin/v1/feeds/{feedID}/trips/{tripID}", p.getTrip)
	feed("PUT /admin/v1/feeds/{feedID}/trips/{tripID}/stop-times", p.saveStopTimes)
	feed("PUT /admin/v1/feeds/{feedID}/trips/{tripID}/removal", p.saveTripRemoval)
	feed("GET /admin/v1/feeds/{feedID}/repairs/preview", p.previewRepair)
	feed("PUT /admin/v1/feeds/{feedID}/repairs", p.saveRepairs)
	feed("PUT /admin/v1/feeds/{feedID}/realtime", p.saveRealtime)
	privateFeed := func(pattern string, h feedHandler) {
		p.feedRoute(mux, func(next http.Handler) http.Handler {
			protected := requireUser(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				protected.ServeHTTP(w, r)
			})
		}, pattern, h)
	}
	privateFeed("GET /admin/v1/feeds/{feedID}/service-alerts", p.listServiceAlerts)
	feed("POST /admin/v1/feeds/{feedID}/service-alerts", p.addServiceAlert)
	feed("DELETE /admin/v1/feeds/{feedID}/service-alerts/{alertID}", p.removeServiceAlert)
	feed("POST /admin/v1/feeds/{feedID}/vehicle-key", p.createVehicleKey)
	privateFeed("GET /admin/v1/feeds/{feedID}/vehicles", p.listVehicles)
	privateFeed("GET /admin/v1/feeds/{feedID}/vehicle-source", p.getVehicleSource)
	privateFeed("PUT /admin/v1/feeds/{feedID}/vehicle-source", p.saveVehicleSource)
	privateFeed("DELETE /admin/v1/feeds/{feedID}/vehicle-source", p.deleteVehicleSource)
	privateFeed("POST /admin/v1/feeds/{feedID}/vehicle-source/test", p.testVehicleSource)
	feed("GET /admin/v1/feeds/{feedID}/agency", p.getAgency)
	feed("PUT /admin/v1/feeds/{feedID}/agency", p.saveAgency)
	feed("POST /admin/v1/feeds/{feedID}/check", p.check)
	feed("DELETE /admin/v1/feeds/{feedID}/corrections", p.dropCorrections)
}

// feedRoute mounts h for a feed path. A path id that is not a UUID, a feed of another city and a feed the user may
// not edit all answer 404.
func (p *panel) feedRoute(mux *http.ServeMux, requireUser httpx.Middleware, pattern string, h feedHandler) {
	mux.Handle(pattern, requireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := auth.UserFrom(r.Context())
		id := r.PathValue("feedID")
		if !ids.Valid(id) {
			httpx.NotFound(w)
			return
		}
		feed, err := p.Feeds.ByID(r.Context(), id)
		if errors.Is(err, feeds.ErrNotFound) {
			httpx.NotFound(w)
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if feed.CityID != user.CityID || !user.CanEditFeed(feed.ID) {
			httpx.NotFound(w)
			return
		}
		h(w, r, user, feed)
	})))
}

// adminFeed is a feed as the panel's lists and details show it.
type adminFeed struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Status        *string `json:"status"`
	RejectionCode *string `json:"rejectionCode"`
	RejectionText *string `json:"rejectionText"`
	CheckedFor    *string `json:"checkedFor"`
	ServiceStart  *string `json:"serviceStart"`
	ServiceEnd    *string `json:"serviceEnd"`
	Errors        int     `json:"errors"`
	Warnings      int     `json:"warnings"`
	Corrected     bool    `json:"corrected"`
	Unpublished   bool    `json:"unpublished"`
	Published     bool    `json:"published"`
	Realtime      bool    `json:"realtime"`
}

// adminFeedOf builds the panel's view of a feed from its latest check, which may be nil.
func adminFeedOf(feed *feeds.Feed, latest *feeds.Check, unpublished, published, realtime bool) adminFeed {
	f := adminFeed{ID: feed.ID, Name: feed.Name, Unpublished: unpublished, Published: published, Realtime: realtime}
	if latest == nil {
		return f
	}
	// An empty start has not been checked in any way that means something to a person.
	if latest.Source != feeds.SourceBlank {
		status := string(latest.Status)
		f.Status = &status
	}
	if latest.RejectionCode != "" {
		code, text := latest.RejectionCode, latest.RejectionText()
		f.RejectionCode, f.RejectionText = &code, &text
	}
	f.CheckedFor = dayText(&latest.CheckedForDate)
	f.ServiceStart = dayText(latest.ServiceStart)
	f.ServiceEnd = dayText(latest.ServiceEnd)
	for _, finding := range latest.Findings {
		switch finding.Severity {
		case "ERROR":
			f.Errors += finding.Count
		case "WARNING":
			f.Warnings += finding.Count
		}
	}
	f.Corrected = latest.Source == feeds.SourcePanel
	return f
}

func dayText(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}

// optional returns the column's value, or nil when the row does not have the column.
func optional(row map[string]string, column string) *string {
	if v, ok := row[column]; ok {
		return &v
	}
	return nil
}

// newAgencyName checks the signed-in user may add an agency named raw, and returns the trimmed name. Otherwise it
// writes the answer and returns false.
func (p *panel) newAgencyName(w http.ResponseWriter, r *http.Request, user *auth.User, raw string) (string, bool) {
	// Agencies are the city's to add, as publishing is.
	if !user.IsAdmin() {
		httpx.Forbidden(w, "You cannot add agencies. Ask the city administrator.")
		return "", false
	}
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n == 0 || n > maxPanelName || strings.ContainsFunc(name, unicode.IsControl) {
		httpx.BadRequest(w, "The agency name must be 1 to 200 characters.")
		return "", false
	}
	existing, err := p.Feeds.ByCity(r.Context(), user.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return "", false
	}
	for _, f := range existing {
		if strings.EqualFold(f.Name, name) {
			httpx.Error(w, http.StatusConflict, "An agency with this name already exists.")
			return "", false
		}
	}
	return name, true
}

// record writes an audit entry for a change the user made. feedID is nil for changes to no one feed.
func (p *panel) record(ctx context.Context, user *auth.User, feedID *string, action, subject string, details any) error {
	return p.Audit.Record(ctx, user.CityID, user.Email, feedID, action, subject, details)
}

// hasFile answers 409 and returns false when the feed has no file to add or change rows of.
func (p *panel) hasFile(w http.ResponseWriter, r *http.Request, feed *feeds.Feed) bool {
	path, _, err := p.Feeds.UpstreamFile(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return false
	}
	if path == "" {
		httpx.Error(w, http.StatusConflict, "This data has no readable file; the source link must be fixed first.")
		return false
	}
	return true
}

const maxPanelName = 200
