package editing

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

const (
	realtimeAddressMessage = "The address must start with http or https, contain no spaces or user details, stay within 2000 characters and point to a public server."
	alertMessage           = "Enter an alert title (at most 200 characters), an optional description (at most 1000 characters), a valid effect and an end time in the future."
	agencyMessage          = "The agency name, its http(s) website and time zone are required."
	addressMessage         = "The address must start with http or https, contain no spaces and point to a public server."
)

func (p *panel) listFeeds(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFrom(ctx)
	all, err := p.Feeds.ByCity(ctx, user.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var visible []*feeds.Feed
	var visibleIDs []string
	for _, f := range all {
		if user.CanEditFeed(f.ID) {
			visible = append(visible, f)
			visibleIDs = append(visibleIDs, f.ID)
		}
	}
	unpublished, err := p.m.UnpublishedFeeds(ctx, visibleIDs)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// What the public feed addresses serve: the feeds of the running release.
	active, err := p.Publishing.ActiveRelease(ctx, user.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	published := map[string]bool{}
	if active != nil {
		for _, f := range active.Feeds {
			published[f.Name] = true
		}
	}
	alerts, err := p.Feeds.ActiveAlertsForCity(ctx, user.CityID, time.Now())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	alertFeeds := map[string]bool{}
	for _, a := range alerts {
		alertFeeds[a.FeedID] = true
	}

	out := make([]adminFeed, 0, len(visible))
	for _, f := range visible {
		latest, err := p.Feeds.Latest(ctx, f.ID)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		isPublished := published[f.Name]
		live := isPublished && (alertFeeds[f.ID] || f.RealtimeURL != nil || p.liveVehicles(f.ID))
		// An agency added since the last release waits for a publish just as an edited one does.
		waiting := unpublished[f.ID] || (active != nil && latest != nil && latest.Status == feeds.Accepted && !isPublished)
		out = append(out, adminFeedOf(f, latest, waiting, isPublished, live))
	}
	httpx.OK(w, out)
}

func (p *panel) liveVehicles(feedID string) bool {
	active, _ := p.Vehicles.Counts(feedID)
	return active > 0
}

// writeFeed answers with the feed as the check and correction endpoints show it.
func (p *panel) writeFeed(w http.ResponseWriter, r *http.Request, feed *feeds.Feed) {
	latest, err := p.Feeds.Latest(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	unpublished, err := p.m.UnpublishedFeeds(r.Context(), []string{feed.ID})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, adminFeedOf(feed, latest, unpublished[feed.ID], false, false))
}

// detached is the request without its cancellation. A proxy gives up on a large feed before its check ends, and the
// work must then still finish whole: the check, its audit entry, or the removal of a feed that could not be read.
func detached(r *http.Request) *http.Request {
	return r.WithContext(context.WithoutCancel(r.Context()))
}

// finishNewFeed answers for a feed just added from check. A file that could not be read leaves no feed behind.
func (p *panel) finishNewFeed(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed, check *feeds.Check) {
	if check.StoredPath == "" {
		if err := p.Feeds.Delete(r.Context(), feed.ID); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		reason := check.RejectionCode
		if reason == "" {
			reason = feeds.RejectDownloadFailed
		}
		status := http.StatusUnprocessableEntity
		if reason == feeds.RejectTooLarge {
			status = http.StatusRequestEntityTooLarge
		}
		httpx.Error(w, status, feeds.Explain(reason))
		return
	}
	if !p.audit(w, r, user, &feed.ID, "feed_added", feed.Name, nil) {
		return
	}
	httpx.OK(w, adminFeedOf(feed, check, false, false, false))
}

func (p *panel) addFeedFromAddress(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	var body struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	name, ok := p.newAgencyName(w, r, user, body.Name)
	if !ok {
		return
	}
	address := strings.TrimSpace(body.URL)
	// Checked here, because a feed file read from any other string would be a local path on this server.
	if !feeds.IsAcceptableRealtimeURL(address) || feeds.ResolvesToNonPublic(r.Context(), address) {
		httpx.BadRequest(w, addressMessage)
		return
	}
	r = detached(r)
	feed, err := p.Feeds.Create(r.Context(), user.CityID, name)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	check, err := p.Feeds.Check(r.Context(), feed.ID, address)
	if err != nil {
		httpx.Internal(w, r, errors.Join(err, p.Feeds.Delete(r.Context(), feed.ID)))
		return
	}
	p.finishNewFeed(w, r, user, feed, check)
}

// addFeedFromFile takes the zip as the request body; the agency's name is in the name query parameter.
func (p *panel) addFeedFromFile(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	name, ok := p.newAgencyName(w, r, user, r.URL.Query().Get("name"))
	if !ok {
		return
	}
	r = detached(r)
	feed, err := p.Feeds.Create(r.Context(), user.CityID, name)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	check, err := p.Feeds.CheckUpload(r.Context(), feed.ID, name, r.Body)
	if err != nil {
		httpx.Internal(w, r, errors.Join(err, p.Feeds.Delete(r.Context(), feed.ID)))
		return
	}
	p.finishNewFeed(w, r, user, feed, check)
}

func (p *panel) addBlankFeed(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	var body struct {
		Name      string `json:"name"`
		AgencyURL string `json:"agencyUrl"`
		TimeZone  string `json:"timeZone"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	name, ok := p.newAgencyName(w, r, user, body.Name)
	if !ok {
		return
	}
	agencyURL, zone := strings.TrimSpace(body.AgencyURL), strings.TrimSpace(body.TimeZone)
	if !validAgencyURL(agencyURL) || !validTimeZone(zone) {
		httpx.BadRequest(w, agencyMessage)
		return
	}
	path, err := p.m.BuildBlank(r.Context(), name, agencyURL, zone)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	defer os.Remove(path)
	r = detached(r)
	feed, err := p.Feeds.Create(r.Context(), user.CityID, name)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	check, err := p.Feeds.CheckRecorded(r.Context(), feed.ID, path, feeds.SourceBlank)
	if err != nil {
		httpx.Internal(w, r, errors.Join(err, p.Feeds.Delete(r.Context(), feed.ID)))
		return
	}
	p.finishNewFeed(w, r, user, feed, check)
}

type adminFinding struct {
	Code        string `json:"code"`
	Severity    string `json:"severity"`
	Count       int    `json:"count"`
	Explanation string `json:"explanation"`
	Samples     string `json:"samples"`
}

type adminFeedDetail struct {
	Feed               adminFeed      `json:"feed"`
	Findings           []adminFinding `json:"findings"`
	EditCount          int            `json:"editCount"`
	RemovesBrokenTrips bool           `json:"removesBrokenTrips"`
	FixesStopTimes     bool           `json:"fixesStopTimes"`
	HasFile            bool           `json:"hasFile"`
	UnreadFiles        []string       `json:"unreadFiles"`
	RealtimeURL        *string        `json:"realtimeUrl"`
}

func (p *panel) getFeed(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	ctx := r.Context()
	latest, err := p.Feeds.Latest(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// Errors first, then the most frequent notices.
	findings, unread := []adminFinding{}, []string{}
	if latest != nil {
		unread = latest.UnreadFiles()
		sorted := slices.Clone(latest.Findings)
		slices.SortStableFunc(sorted, func(a, b feeds.Finding) int {
			if ea, eb := a.Severity == "ERROR", b.Severity == "ERROR"; ea != eb {
				if ea {
					return -1
				}
				return 1
			}
			return cmp.Compare(b.Count, a.Count)
		})
		for _, f := range sorted {
			findings = append(findings, adminFinding{Code: f.Code, Severity: f.Severity, Count: f.Count, Explanation: feeds.Explain(f.Code), Samples: string(f.Samples)})
		}
	}
	unpublished, err := p.m.UnpublishedFeeds(ctx, []string{feed.ID})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	edits, err := p.m.CountEdits(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	removes, err := p.m.RemovesBrokenTrips(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	fixes, err := p.m.FixesStopTimes(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	path, _, err := p.Feeds.UpstreamFile(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, adminFeedDetail{
		Feed:               adminFeedOf(feed, latest, unpublished[feed.ID], false, false),
		Findings:           findings,
		EditCount:          edits,
		RemovesBrokenTrips: removes,
		FixesStopTimes:     fixes,
		HasFile:            path != "",
		UnreadFiles:        unread,
		RealtimeURL:        feed.RealtimeURL,
	})
}

// buildAndCheck builds the feed with its corrections and checks the result. It returns nil when the feed has no
// file to build from.
func (p *panel) buildAndCheck(ctx context.Context, feedID string) (*feeds.Check, error) {
	built, err := p.m.Build(ctx, feedID)
	if err != nil || built == "" {
		return nil, err
	}
	defer os.Remove(built)
	return p.Feeds.CheckRecorded(ctx, feedID, built, feeds.SourcePanel)
}

func (p *panel) check(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	r = detached(r)
	check, err := p.buildAndCheck(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if check == nil {
		httpx.Error(w, http.StatusConflict, "This data has no file to correct. Fix the source link and check again.")
		return
	}
	if !p.audit(w, r, user, &feed.ID, "checked", "", map[string]string{"status": string(check.Status)}) {
		return
	}
	p.writeFeed(w, r, feed)
}

func (p *panel) dropCorrections(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	ctx := r.Context()
	dropped, err := p.m.CountEdits(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := p.Feeds.MarkCorrectionsDropped(ctx, feed.ID); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := p.m.DeleteAll(ctx, feed.ID); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "corrections_dropped", "", map[string]int{"count": dropped}) {
		return
	}
	// Checking from the source again makes it the latest, which puts the feed back under scheduled refreshes.
	source, err := p.Feeds.UpstreamSource(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	switch {
	case source == feeds.SourceBlank || source == feeds.SourceUpload:
		// An empty start or an upload has no address; its own stored file is checked again.
		path, _, err := p.Feeds.UpstreamFile(ctx, feed.ID)
		if err == nil && path != "" {
			_, err = p.Feeds.CheckRecorded(ctx, feed.ID, path, source)
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
	case source != "":
		if _, err := p.Feeds.Check(ctx, feed.ID, source); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	p.writeFeed(w, r, feed)
}

func (p *panel) saveRepairs(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		RemoveBrokenTrips *bool `json:"removeBrokenTrips"`
		FixStopTimes      *bool `json:"fixStopTimes"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	ctx := r.Context()
	if body.RemoveBrokenTrips != nil {
		remove := *body.RemoveBrokenTrips
		if err := p.m.SetRemoveBrokenTrips(ctx, feed.ID, remove); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		action := "broken_trips_kept"
		if remove {
			action = "broken_trips_removed"
		}
		if !p.audit(w, r, user, &feed.ID, action, "", nil) {
			return
		}
	}
	if body.FixStopTimes != nil {
		fix := *body.FixStopTimes
		if err := p.m.SetFixStopTimes(ctx, feed.ID, fix); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		action := "stop_times_kept"
		if fix {
			action = "stop_times_repaired"
		}
		if !p.audit(w, r, user, &feed.ID, action, "", nil) {
			return
		}
	}
	httpx.NoContent(w)
}

type realtimeCheck struct {
	Reachable bool `json:"reachable"`
	Realtime  bool `json:"realtime"`
}

func (p *panel) saveRealtime(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		URL *string `json:"url"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	ctx := r.Context()
	url := ""
	if body.URL != nil {
		url = strings.TrimSpace(*body.URL)
	}
	if url == "" {
		if err := p.Feeds.SetRealtimeURL(ctx, feed.ID, nil); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if !p.audit(w, r, user, &feed.ID, "realtime_cleared", "", nil) {
			return
		}
		httpx.OK(w, realtimeCheck{})
		return
	}
	if err := p.Feeds.SetRealtimeURL(ctx, feed.ID, &url); err != nil {
		if errors.Is(err, feeds.ErrRealtimeURL) {
			httpx.BadRequest(w, realtimeAddressMessage)
			return
		}
		httpx.Internal(w, r, err)
		return
	}
	// Only the fact is recorded: the address often carries an access key.
	if !p.audit(w, r, user, &feed.ID, "realtime_set", "", nil) {
		return
	}
	reachable, realtime := p.Feeds.ProbeRealtime(ctx, url)
	httpx.OK(w, realtimeCheck{Reachable: reachable, Realtime: realtime})
}

type serviceAlert struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description *string    `json:"description"`
	Effect      string     `json:"effect"`
	RouteID     *string    `json:"routeId"`
	StopID      *string    `json:"stopId"`
	CreatedAt   time.Time  `json:"createdAt"`
	EndsAt      *time.Time `json:"endsAt"`
}

type realtimeState struct {
	ActiveVehicles  int            `json:"activeVehicles"`
	MatchedVehicles int            `json:"matchedVehicles"`
	HasVehicleKey   bool           `json:"hasVehicleKey"`
	Alerts          []serviceAlert `json:"alerts"`
}

// nonEmpty returns s, or nil when it is empty.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (p *panel) listServiceAlerts(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	ctx := r.Context()
	alerts, err := p.Feeds.ActiveAlerts(ctx, feed.ID, time.Now())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	hasKey, err := p.Feeds.HasVehicleKey(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	active, matched := p.Vehicles.Counts(feed.ID)
	out := realtimeState{ActiveVehicles: active, MatchedVehicles: matched, HasVehicleKey: hasKey, Alerts: []serviceAlert{}}
	for _, a := range alerts {
		out.Alerts = append(out.Alerts, serviceAlert{
			ID: a.ID, Title: a.Title, Description: nonEmpty(a.Description), Effect: a.Effect,
			RouteID: nonEmpty(a.RouteID), StopID: nonEmpty(a.StopID), CreatedAt: a.CreatedAt, EndsAt: a.EndsAt,
		})
	}
	httpx.OK(w, out)
}

func (p *panel) addServiceAlert(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		Title       string     `json:"title"`
		Description string     `json:"description"`
		Effect      string     `json:"effect"`
		RouteID     *string    `json:"routeId"`
		StopID      *string    `json:"stopId"`
		EndsAt      *time.Time `json:"endsAt"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	ctx := r.Context()
	title := strings.TrimSpace(body.Title)
	effect := strings.ToLower(strings.TrimSpace(body.Effect))
	routeID := strings.TrimSpace(deref(body.RouteID))
	stopID := strings.TrimSpace(deref(body.StopID))

	if routeID != "" {
		rows, err := p.m.Rows(ctx, feed.ID, FileRoutes)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if !hasRow(rows, "route_id", routeID) {
			httpx.BadRequest(w, "The chosen line was not found.")
			return
		}
	}
	if stopID != "" {
		rows, err := p.m.Rows(ctx, feed.ID, FileStops)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if !hasRow(rows, "stop_id", stopID) {
			httpx.BadRequest(w, "These stop codes were not found: "+stopID)
			return
		}
	}

	alert, err := p.Feeds.AddAlert(ctx, feeds.Alert{
		CityID: user.CityID, FeedID: feed.ID, Title: title, Description: strings.TrimSpace(body.Description),
		Effect: effect, RouteID: routeID, StopID: stopID, EndsAt: body.EndsAt,
	})
	if errors.Is(err, feeds.ErrInvalidAlert) {
		httpx.BadRequest(w, alertMessage)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "service_alert_added", title, map[string]any{
		"effect": effect, "routeId": nonEmpty(routeID), "stopId": nonEmpty(stopID), "endsAt": body.EndsAt,
	}) {
		return
	}
	httpx.OK(w, createdRow{ID: alert.ID})
}

func (p *panel) removeServiceAlert(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	alertID := r.PathValue("alertID")
	if !ids.Valid(alertID) {
		httpx.NotFound(w)
		return
	}
	// Looked up within this feed, so an alert of another feed of the city is never touched. An ended alert can
	// still be removed: it may have ended while the panel was open.
	alert, err := p.Feeds.Alert(r.Context(), feed.ID, alertID)
	if errors.Is(err, feeds.ErrNotFound) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	title := alert.Title
	if err := p.Feeds.RemoveAlert(r.Context(), user.CityID, alertID); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "service_alert_removed", title, nil) {
		return
	}
	httpx.NoContent(w)
}

func (p *panel) createVehicleKey(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	key, err := p.Feeds.CreateVehicleKey(r.Context(), feed.ID)
	if errors.Is(err, feeds.ErrNotFound) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "vehicle_key_created", "", nil) {
		return
	}
	httpx.OK(w, map[string]string{"key": key})
}

type agencyInfo struct {
	Name     *string `json:"name"`
	URL      *string `json:"url"`
	TimeZone *string `json:"timeZone"`
	Phone    *string `json:"phone"`
	Language *string `json:"language"`
}

func (p *panel) getAgency(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	row, err := p.m.Agency(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if row == nil {
		httpx.NotFound(w)
		return
	}
	httpx.OK(w, agencyInfo{
		Name: optional(row, "agency_name"), URL: optional(row, "agency_url"), TimeZone: optional(row, "agency_timezone"),
		Phone: optional(row, "agency_phone"), Language: optional(row, "agency_lang"),
	})
}

func (p *panel) saveAgency(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	row, err := p.m.Agency(r.Context(), feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if row == nil {
		httpx.NotFound(w)
		return
	}
	var body agencyInfo
	if !httpx.Decode(w, r, &body) {
		return
	}
	name := strings.TrimSpace(deref(body.Name))
	agencyURL := strings.TrimSpace(deref(body.URL))
	zone := strings.TrimSpace(deref(body.TimeZone))
	if name == "" || maxPanelName < len(name) || !validAgencyURL(agencyURL) || !validTimeZone(zone) {
		httpx.BadRequest(w, agencyMessage)
		return
	}
	values := map[string]string{
		"agency_name":     name,
		"agency_url":      agencyURL,
		"agency_timezone": zone,
		"agency_phone":    strings.TrimSpace(deref(body.Phone)),
		"agency_lang":     strings.TrimSpace(deref(body.Language)),
	}
	if err := p.m.Save(r.Context(), feed.ID, FileAgency, row["agency_id"], values); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !p.audit(w, r, user, &feed.ID, "agency_changed", name, nil) {
		return
	}
	httpx.NoContent(w)
}

// deref returns the string a pointer holds, or "" for nil.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// audit records a change; on failure it answers 500 and returns false.
func (p *panel) audit(w http.ResponseWriter, r *http.Request, user *auth.User, feedID *string, action, subject string, details any) bool {
	if err := p.record(r.Context(), user, feedID, action, subject, details); err != nil {
		httpx.Internal(w, r, err)
		return false
	}
	return true
}
