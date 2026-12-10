package editing

import (
	"archive/zip"
	"cmp"
	"context"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/gtfs"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/publishing"
)

// publishImpact says how riders' lines, served stops and trip counts change compared with the running release.
type publishImpact struct {
	FirstPublish bool         `json:"firstPublish"`
	Feeds        []feedImpact `json:"feeds"`
}

type feedImpact struct {
	Feed         string   `json:"feed"`
	IsNew        bool     `json:"isNew"`
	LinesAdded   []string `json:"linesAdded"`
	LinesRemoved []string `json:"linesRemoved"`
	StopsAdded   int      `json:"stopsAdded"`
	StopsRemoved int      `json:"stopsRemoved"`
	TripsBefore  int      `json:"tripsBefore"`
	TripsAfter   int      `json:"tripsAfter"`
}

// served is what a feed file serves: its lines by route id, its stops and its trips.
type served struct {
	routes map[string]string
	stops  map[string]bool
	trips  int
}

func newServed() *served {
	return &served{routes: map[string]string{}, stops: map[string]bool{}}
}

// publishPreview answers what a publish would change for the feeds the user may edit.
func (p *panel) publishPreview(w http.ResponseWriter, r *http.Request) {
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
	selection, err := p.Feeds.Publishable(ctx, user.CityID, todayUTC())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	next := map[string]feeds.PublishableFeed{}
	for _, f := range selection.Feeds {
		next[f.Name] = f
	}
	active, err := p.Publishing.ActiveRelease(ctx, user.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	out := publishImpact{FirstPublish: active == nil, Feeds: []feedImpact{}}
	for _, f := range visible {
		var after *served
		liveIndex, liveSHA := liveFeed(active, f.Name)
		if unpublished[f.ID] {
			path, _, err := p.Feeds.UpstreamFile(ctx, f.ID)
			if err != nil {
				httpx.Internal(w, r, err)
				return
			}
			if path != "" {
				if after, err = p.m.servedInEditor(ctx, f.ID); err != nil {
					httpx.Internal(w, r, err)
					return
				}
			}
		} else if n, ok := next[f.Name]; ok && liveSHA != n.SHA256 && fileExists(n.Path) {
			if after, err = servedInZip(n.Path); err != nil {
				httpx.Internal(w, r, err)
				return
			}
		}
		if after == nil {
			continue
		}

		var before *served
		if liveIndex >= 0 {
			livePath := p.Publishing.FeedFile(active.ID, liveIndex, liveSHA)
			if fileExists(livePath) {
				if before, err = servedInZip(livePath); err != nil {
					httpx.Internal(w, r, err)
					return
				}
			}
		}
		out.Feeds = append(out.Feeds, compareServed(f.Name, before, after))
	}
	httpx.OK(w, out)
}

// liveFeed returns the position and hash of the named feed in the running release; -1 when it is not there.
func liveFeed(active *publishing.Release, name string) (int, string) {
	if active == nil {
		return -1, ""
	}
	for i, f := range active.Feeds {
		if f.Name == name {
			return i, f.Sha256
		}
	}
	return -1, ""
}

func compareServed(name string, before, after *served) feedImpact {
	impact := feedImpact{Feed: name, IsNew: before == nil, LinesAdded: []string{}, LinesRemoved: []string{}, TripsAfter: after.trips}
	added := map[string]bool{}
	for id, label := range after.routes {
		if before == nil || !hasKey(before.routes, id) {
			added[label] = true
		}
	}
	impact.LinesAdded = sortedNames(added)
	if before != nil {
		removed := map[string]bool{}
		for id, label := range before.routes {
			if !hasKey(after.routes, id) {
				removed[label] = true
			}
		}
		impact.LinesRemoved = sortedNames(removed)
		impact.TripsBefore = before.trips
		for stop := range before.stops {
			if !after.stops[stop] {
				impact.StopsRemoved++
			}
		}
	}
	for stop := range after.stops {
		if before == nil || !before.stops[stop] {
			impact.StopsAdded++
		}
	}
	return impact
}

func hasKey[V any](m map[string]V, key string) bool {
	_, ok := m[key]
	return ok
}

// servedInEditor is what the feed serves once its corrections are published.
func (m *Module) servedInEditor(ctx context.Context, feedID string) (*served, error) {
	rows, err := m.Rows(ctx, feedID, FileRoutes)
	if err != nil {
		return nil, err
	}
	labels := make(map[string]string, len(rows))
	for _, row := range rows {
		labels[row.Values["route_id"]] = previewLabel(row.Values)
	}
	trips, err := m.TripSummaries(ctx, feedID)
	if err != nil {
		return nil, err
	}
	s := newServed()
	for _, trip := range trips {
		if trip.Removed || trip.StopCount == 0 {
			continue
		}
		s.routes[trip.RouteID] = labelOr(labels, trip.RouteID)
		for _, stop := range trip.Pattern {
			s.stops[stop] = true
		}
		s.trips++
	}
	return s, nil
}

// servedInZip is what a feed file serves: the lines and stops of the trips with stop times.
func servedInZip(path string) (*served, error) {
	s := newServed()
	err := withZip(path, func(zr *zip.Reader) error {
		labels := map[string]string{}
		if err := gtfs.Rows(zr, FileRoutes, func(row map[string]string) error {
			labels[row["route_id"]] = previewLabel(row)
			return nil
		}); err != nil {
			return err
		}
		tripRoutes := map[string]string{}
		if err := gtfs.Rows(zr, FileTrips, func(row map[string]string) error {
			tripRoutes[row["trip_id"]] = row["route_id"]
			return nil
		}); err != nil {
			return err
		}
		servedTrips := map[string]bool{}
		if err := gtfs.Rows(zr, FileStopTimes, func(row map[string]string) error {
			if _, ok := tripRoutes[row["trip_id"]]; ok {
				servedTrips[row["trip_id"]] = true
				s.stops[row["stop_id"]] = true
			}
			return nil
		}); err != nil {
			return err
		}
		for trip := range servedTrips {
			routeID := tripRoutes[trip]
			s.routes[routeID] = labelOr(labels, routeID)
		}
		s.trips = len(servedTrips)
		return nil
	})
	return s, err
}

// previewLabel names a line on the preview: its short name, else its long name, else its id.
func previewLabel(row map[string]string) string {
	if short := row["route_short_name"]; short != "" {
		return short
	}
	if long := row["route_long_name"]; long != "" {
		return long
	}
	return row["route_id"]
}

func labelOr(labels map[string]string, routeID string) string {
	if label, ok := labels[routeID]; ok {
		return label
	}
	return routeID
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// todayUTC is the first instant of the server's current day, the day feeds are checked against.
func todayUTC() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

var naturalToken = regexp.MustCompile(`\d+|\D+`)

// naturalCompare orders text with its digit runs as numbers, so line 5 comes before line 10.
// shortcut: a token-wise compare, not the full culture rules; it only has to put line numbers in order.
func naturalCompare(a, b string) int {
	ta, tb := naturalToken.FindAllString(a, -1), naturalToken.FindAllString(b, -1)
	for i := 0; i < len(ta) && i < len(tb); i++ {
		x, y := ta[i], tb[i]
		if isDigit(x[0]) && isDigit(y[0]) {
			x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if c := cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y)); c != 0 {
				return c
			}
			continue
		}
		if c := strings.Compare(strings.ToLower(x), strings.ToLower(y)); c != 0 {
			return c
		}
	}
	return cmp.Or(cmp.Compare(len(ta), len(tb)), strings.Compare(a, b))
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
