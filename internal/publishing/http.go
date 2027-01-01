package publishing

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

const alertLimit = 20

// Routes mounts the panel's publish, rollback and alert endpoints. Each handler checks the signed-in user's role.
func (m *Module) Routes(mux *http.ServeMux, requireUser httpx.Middleware) {
	mux.Handle("POST /admin/v1/publish", requireUser(http.HandlerFunc(m.publishHandler)))
	mux.Handle("POST /admin/v1/rollback", requireUser(http.HandlerFunc(m.rollbackHandler)))
	mux.Handle("GET /admin/v1/alerts", requireUser(http.HandlerFunc(m.alertsHandler)))
}

const busyMessage = "Another publish is running for this city. Try again shortly."

// PanelResult is what the panel reads after a publish.
type PanelResult struct {
	Status         string         `json:"status"`
	Error          *string        `json:"error"`
	Feeds          []string       `json:"feeds"`
	Excluded       []string       `json:"excluded"`
	Rejected       []string       `json:"rejected"`
	OutsidePackage []string       `json:"outsidePackage"`
	Impact         *RoutingImpact `json:"impact"`
	ReleaseID      string         `json:"-"`
}

// ErrNoMap means the city has never been published with a map file, which only the command line can do.
var ErrNoMap = errors.New("The first publish must be done from the command line with a map file.")

func (m *Module) publishHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	// Publishing affects every agency's data in the city, not only the user's own.
	if !user.IsAdmin() {
		httpx.Forbidden(w, "You do not have permission to publish. Ask the city administrator.")
		return
	}
	var onActive func(context.Context, *Release) error
	if m.ApproveCoveredRequests != nil {
		onActive = func(ctx context.Context, release *Release) error { return m.ApproveCoveredRequests(ctx, user, release) }
	}
	result, err := m.PublishForUser(context.WithoutCancel(r.Context()), user, onActive)
	WritePublishResult(w, r, result, err)
}

// WritePublishResult answers a panel publish the same way wherever it was started.
func WritePublishResult(w http.ResponseWriter, r *http.Request, result *PanelResult, err error) {
	switch {
	case errors.Is(err, cities.ErrNotFound):
		httpx.NotFound(w)
	case errors.Is(err, ErrNoMap):
		httpx.Error(w, http.StatusConflict, ErrNoMap.Error())
	case errors.Is(err, ErrPublishInProgress):
		httpx.Error(w, http.StatusConflict, busyMessage)
	case err != nil:
		httpx.Internal(w, r, err)
	default:
		httpx.OK(w, result)
	}
}

// PublishForUser publishes the user's city as the panel does: each feed with unpublished corrections is checked
// first, then the city is built and switched. A failed check keeps the feed's last good data in use. onActive runs
// once riders see the new release; it may be nil.
func (m *Module) PublishForUser(ctx context.Context, user *auth.User, onActive func(context.Context, *Release) error) (*PanelResult, error) {
	city, err := m.cities.ByID(ctx, user.CityID)
	if err != nil {
		return nil, err
	}

	var rejected []string
	release, err := m.locked(ctx, user.CityID, func() (*Release, error) {
		active, err := m.ActiveRelease(ctx, user.CityID)
		if err != nil {
			return nil, err
		}
		mapPath := city.MapPath
		if active != nil && active.MapPath != "" {
			mapPath = active.MapPath
		}
		if mapPath == "" {
			return nil, ErrNoMap
		}
		today := Today()
		run, failed, err := m.checkCorrected(ctx, user, today)
		if err != nil {
			return nil, err
		}
		rejected = failed
		sel, err := m.selectFeeds(ctx, user.CityID, today, active, run)
		if err != nil {
			return nil, err
		}
		release, err := m.build(ctx, user.CityID, mapPath, today, sel, publishRelease)
		if err != nil || release.Status != StatusActive {
			return release, err
		}
		return release, m.editor.MarkPublished(ctx, run.revisions)
	})
	if err != nil {
		return nil, err
	}
	if err := m.recordPublished(ctx, user, release); err != nil {
		return nil, err
	}
	if release.Status == StatusActive && onActive != nil {
		if err := onActive(ctx, release); err != nil {
			return nil, err
		}
	}

	// Data the package does not cover is simply never offered to riders, which nobody would notice otherwise.
	city, err = m.cities.ByID(ctx, user.CityID)
	if err != nil {
		return nil, err
	}
	outside := []string{}
	for _, mode := range city.PublishedModes {
		if !slices.Contains(city.AllowedModes, mode) {
			outside = append(outside, mode.Lower())
		}
	}
	result := &PanelResult{
		Status:         release.Status,
		Feeds:          feedNames(release.Feeds),
		Excluded:       release.ExcludedFeeds,
		Rejected:       rejected,
		OutsidePackage: outside,
		Impact:         release.Impact,
		ReleaseID:      release.ID,
	}
	if release.Error != "" {
		result.Error = &release.Error
	}
	return result, nil
}

// checkCorrected authorizes only the specific files built for this request.
func (m *Module) checkCorrected(ctx context.Context, user *auth.User, today time.Time) (candidates, []string, error) {
	list, err := m.feeds.ByCity(ctx, user.CityID)
	if err != nil {
		return candidates{}, nil, err
	}
	ids := make([]string, 0, len(list))
	for _, f := range list {
		ids = append(ids, f.ID)
	}
	changed, err := m.editor.DraftRevisions(ctx, ids)
	if err != nil {
		return candidates{}, nil, err
	}
	run := candidates{checks: map[string]*feeds.Check{}, revisions: changed}
	rejected := []string{}
	for _, f := range list {
		if _, pending := changed[f.ID]; !pending {
			continue
		}
		check, err := m.checkBuild(ctx, f.ID)
		if err != nil {
			return candidates{}, nil, err
		}
		if check != nil {
			if err := m.logAction(ctx, user, f.ID, "checked", "", map[string]any{"status": check.Status}); err != nil {
				return candidates{}, nil, err
			}
		}
		if check == nil || check.Status != feeds.Accepted || check.ServiceEnd == nil || check.ServiceEnd.Before(today) {
			rejected = append(rejected, f.Name)
			delete(changed, f.ID)
			continue
		}
		run.checks[f.ID] = check
	}
	return run, rejected, nil
}

// recordPublished writes an audit line for each feed a publish put into its release.
func (m *Module) recordPublished(ctx context.Context, user *auth.User, release *Release) error {
	list, err := m.feeds.ByCity(ctx, user.CityID)
	if err != nil {
		return err
	}
	for _, f := range release.Feeds {
		id := feedIDByName(list, f.Name)
		details := map[string]any{"status": release.Status, "error": release.Error, "impact": release.Impact}
		if err := m.logAction(ctx, user, id, "published", f.Name, details); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) rollbackHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	if !user.IsAdmin() {
		auth.NoPermission(w)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	release, err := m.Rollback(ctx, user.CityID, todayOf(time.Now()))
	if errors.Is(err, ErrPublishInProgress) {
		httpx.Error(w, http.StatusConflict, busyMessage)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	list, err := m.feeds.ByCity(ctx, user.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	for _, f := range release.Feeds {
		details := map[string]any{"status": release.Status, "error": release.Error, "impact": release.Impact}
		if err := m.logAction(ctx, user, feedIDByName(list, f.Name), "rolled_back", f.Name, details); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	var errText *string
	if release.Error != "" {
		errText = &release.Error
	}
	httpx.OK(w, map[string]any{
		"status":   release.Status,
		"error":    errText,
		"feeds":    feedNames(release.Feeds),
		"excluded": release.ExcludedFeeds,
		"impact":   release.Impact,
	})
}

// alertsHandler lists the city's recent alerts. Only the city's administrator sees them: they cover the whole city.
func (m *Module) alertsHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	if !user.IsAdmin() {
		httpx.OK(w, []any{})
		return
	}
	recent, err := m.Recent(r.Context(), user.CityID, alertLimit)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(recent))
	for _, a := range recent {
		out = append(out, map[string]any{"at": a.At, "message": a.Message})
	}
	httpx.OK(w, out)
}

// logAction records an action of a signed-in user, if the install keeps an audit log.
func (m *Module) logAction(ctx context.Context, user *auth.User, feedID, action, subject string, details any) error {
	if m.audit == nil {
		return nil
	}
	var id *string
	if feedID != "" {
		id = &feedID
	}
	return m.audit.Record(ctx, user.CityID, user.Email, id, action, subject, details)
}

func cityError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, cities.ErrNotFound) {
		httpx.NotFound(w)
		return
	}
	httpx.Internal(w, r, err)
}

func feedNames(list []ReleaseFeed) []string {
	out := make([]string, 0, len(list))
	for _, f := range list {
		out = append(out, f.Name)
	}
	return out
}

func feedIDByName(list []*feeds.Feed, name string) string {
	for _, f := range list {
		if f.Name == name {
			return f.ID
		}
	}
	return ""
}
