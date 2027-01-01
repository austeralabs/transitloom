// Package publicfeeds serves what apps read from a city's own host without a key: the published GTFS files,
// live data as GTFS-Realtime, and the vehicle positions agencies' devices push. It also gives routing the
// city's stop codes and service alerts.
package publicfeeds

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/realtime"
)

// VehicleKeyHeader carries a feed's vehicle key. The city's API key is not accepted: API customers may read routes, not write positions.
const VehicleKeyHeader = "X-Vehicle-Key"

const realtimeType = "application/x-protobuf"

// Cities finds the city that a request's host names.
type Cities interface {
	ByHost(ctx context.Context, host string) (*cities.City, error)
}

// Feeds reads feeds and their live data.
type Feeds interface {
	ByID(ctx context.Context, id string) (*feeds.Feed, error)
	ByCity(ctx context.Context, cityID string) ([]*feeds.Feed, error)
	ActiveAlerts(ctx context.Context, feedID string, now time.Time) ([]feeds.Alert, error)
	ActiveAlertsForCity(ctx context.Context, cityID string, now time.Time) ([]feeds.Alert, error)
	FeedForVehicleKey(ctx context.Context, feedID, key string) (*feeds.Feed, error)
}

// ActiveFeed is a feed's file in the city's active release.
type ActiveFeed struct {
	ReleaseID    string
	CreatedAt    time.Time
	Index        int
	Sha256, Path string
}

// NamedFeed is a feed of the active release with its name.
type NamedFeed struct {
	Name string
	ActiveFeed
}

// Releases lists the feeds of the city's active release.
type Releases interface {
	// ActiveFeeds lists the active release's feeds in release order with their file paths; nil when the city has no active release.
	ActiveFeeds(ctx context.Context, cityID string) ([]NamedFeed, error)
}

// Module serves the public feed endpoints. client fetches live data; tests swap in a plain one.
type Module struct {
	cities   Cities
	feeds    Feeds
	releases Releases
	vehicles *realtime.Store
	client   *http.Client

	mu    sync.Mutex
	live  map[string]*liveEntry
	stops map[string]*stopIndex
}

func New(cities Cities, feeds Feeds, releases Releases, vehicles *realtime.Store) *Module {
	return &Module{
		cities:   cities,
		feeds:    feeds,
		releases: releases,
		vehicles: vehicles,
		client:   publicClient(),
		live:     map[string]*liveEntry{},
		stops:    map[string]*stopIndex{},
	}
}

func (m *Module) Routes(mux *http.ServeMux) {
	public := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Range, If-None-Match, If-Modified-Since")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			h(w, r)
		})
	}
	public("GET /feeds/{feedID}/gtfs.zip", m.gtfsZip)
	public("OPTIONS /feeds/{feedID}/gtfs.zip", func(http.ResponseWriter, *http.Request) {})
	public("GET /feeds/{feedID}/gtfs-rt", m.gtfsRealtime)
	public("OPTIONS /feeds/{feedID}/gtfs-rt", func(http.ResponseWriter, *http.Request) {})
	public("GET /feeds/{feedID}/gtfs-rt/alerts", m.gtfsRealtimeOnly(realtime.Alerts))
	public("OPTIONS /feeds/{feedID}/gtfs-rt/alerts", func(http.ResponseWriter, *http.Request) {})
	public("GET /feeds/{feedID}/gtfs-rt/vehicle-positions", m.gtfsRealtimeOnly(realtime.VehiclePositions))
	public("OPTIONS /feeds/{feedID}/gtfs-rt/vehicle-positions", func(http.ResponseWriter, *http.Request) {})
	public("GET /feeds/{feedID}/gtfs-rt/trip-updates", m.gtfsRealtimeOnly(realtime.TripUpdates))
	public("OPTIONS /feeds/{feedID}/gtfs-rt/trip-updates", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /v1/realtime/{feedID}/vehicles", m.pushVehicles)
}

func (m *Module) gtfsZip(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("feedID")
	if !ids.Valid(id) {
		httpx.NotFound(w)
		return
	}
	feed, active, err := m.published(r, id)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if active == nil {
		httpx.NotFound(w)
		return
	}
	f, err := os.Open(active.Path)
	if errors.Is(err, fs.ErrNotExist) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	defer f.Close()

	// A CDN keeps .zip files for hours by default, and apps would go on reading the previous release.
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": feed.Name + ".zip"}))
	w.Header().Set("ETag", `"`+active.Sha256+`"`)
	http.ServeContent(w, r, "", active.CreatedAt, f)
}

func (m *Module) gtfsRealtime(w http.ResponseWriter, r *http.Request) {
	if message, ok := m.realtimeMessage(w, r); ok {
		writeRealtime(w, message)
	}
}

// realtimeMessage returns the feed's live data of every kind. When there is none to give it answers the request
// and returns false.
func (m *Module) realtimeMessage(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	id := r.PathValue("feedID")
	if !ids.Valid(id) {
		httpx.NotFound(w)
		return nil, false
	}
	feed, active, err := m.published(r, id)
	if err != nil {
		httpx.Internal(w, r, err)
		return nil, false
	}
	if active == nil {
		httpx.NotFound(w)
		return nil, false
	}

	now := time.Now()
	alerts, err := m.feeds.ActiveAlerts(r.Context(), feed.ID, now)
	if err != nil {
		httpx.Internal(w, r, err)
		return nil, false
	}
	local := realtimeAlerts(alerts)
	vehicles := m.vehicles.ForSchedule(feed.ID, active.Path)

	if feed.RealtimeURL == nil {
		// Always return a valid GTFS-RT FeedMessage (even with zero entities), so consumers never treat quiet periods as 404 errors.
		return realtime.WriteFeedMessage(now, local, vehicles), true
	}
	upstream := m.liveMessage(*feed.RealtimeURL, feed.ID)
	if upstream == nil {
		httpx.Error(w, http.StatusBadGateway, "Live data source is unavailable.")
		return nil, false
	}
	return realtime.AppendEntities(upstream, local, vehicles), true
}

// gtfsRealtimeOnly answers with one kind of the feed's live data, its source's and our own, for apps that read each
// kind from its own address.
func (m *Module) gtfsRealtimeOnly(kind realtime.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		message, ok := m.realtimeMessage(w, r)
		if !ok {
			return
		}
		if message, ok = realtime.Only(message, kind); !ok {
			httpx.Error(w, http.StatusBadGateway, "Live data source is unavailable.")
			return
		}
		writeRealtime(w, message)
	}
}

type vehicleInput struct {
	realtime.GPSContext
	ID            string     `json:"id"`
	Latitude      *float64   `json:"latitude"`
	Longitude     *float64   `json:"longitude"`
	Line          string     `json:"line"`
	TripID        string     `json:"tripId"`
	ServiceStatus string     `json:"serviceStatus"`
	Bearing       *float32   `json:"bearing"`
	SpeedKmh      *float32   `json:"speedKmh"`
	RecordedAt    *time.Time `json:"recordedAt"`
	Timestamp     *time.Time `json:"timestamp"` // Earlier documentation used this name.
}

type vehicleResult struct {
	Accepted     int `json:"accepted"`
	MatchedTrips int `json:"matchedTrips"`
}

func (m *Module) pushVehicles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("feedID")
	if !ids.Valid(id) {
		httpx.NotFound(w)
		return
	}
	// A wrong key and an unknown feed answer the same, so the key does not reveal which feeds exist.
	key := r.Header.Get(VehicleKeyHeader)
	feed, err := m.feeds.FeedForVehicleKey(r.Context(), id, key)
	if key == "" || errors.Is(err, feeds.ErrNotFound) {
		httpx.Unauthorized(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	var body struct {
		Vehicles []vehicleInput `json:"vehicles"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	if n := len(body.Vehicles); n == 0 || n > realtime.MaxBatch {
		httpx.BadRequest(w, fmt.Sprintf("Send between 1 and %d vehicle positions.", realtime.MaxBatch))
		return
	}
	reports := make([]realtime.VehicleReport, 0, len(body.Vehicles))
	for _, v := range body.Vehicles {
		if v.Latitude == nil || v.Longitude == nil {
			httpx.BadRequest(w, "Each vehicle position needs a latitude and a longitude.")
			return
		}
		if v.RecordedAt == nil {
			v.RecordedAt = v.Timestamp
		}
		reports = append(reports, realtime.VehicleReport{
			GPSContext: v.GPSContext,
			ID:         v.ID, Latitude: *v.Latitude, Longitude: *v.Longitude, Line: v.Line, TripID: v.TripID,
			Bearing: v.Bearing, SpeedKmh: v.SpeedKmh, RecordedAt: v.RecordedAt, ServiceStatus: v.ServiceStatus,
		})
	}

	zipPath, err := m.schedulePath(r.Context(), feed)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	accepted, matched := m.vehicles.Upsert(feed.ID, zipPath, reports)
	httpx.OK(w, vehicleResult{Accepted: accepted, MatchedTrips: matched})
}

// SchedulePath gives agency snapshots the same published timetable used by GPS pushes.
func (m *Module) SchedulePath(ctx context.Context, feedID string) (string, error) {
	feed, err := m.feeds.ByID(ctx, feedID)
	if err != nil {
		return "", err
	}
	return m.schedulePath(ctx, feed)
}

func (m *Module) schedulePath(ctx context.Context, feed *feeds.Feed) (string, error) {
	active, err := m.activeFile(ctx, feed.CityID, feed.Name)
	if err != nil || active == nil {
		return "", err
	}
	return active.Path, nil
}

// published returns the feed and its file in the active release when the feed belongs to the city the request's
// host names. Otherwise both are nil.
func (m *Module) published(r *http.Request, feedID string) (*feeds.Feed, *NamedFeed, error) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ctx := r.Context()
	city, err := m.cities.ByHost(ctx, strings.ToLower(host))
	if errors.Is(err, cities.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	feed, err := m.feeds.ByID(ctx, feedID)
	if errors.Is(err, feeds.ErrNotFound) || (err == nil && feed.CityID != city.ID) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	active, err := m.activeFile(ctx, city.ID, feed.Name)
	if err != nil || active == nil {
		return nil, nil, err
	}
	return feed, active, nil
}

// activeFile returns the named feed's file in the city's active release, or nil when the release has no such feed.
func (m *Module) activeFile(ctx context.Context, cityID, name string) (*NamedFeed, error) {
	list, err := m.releases.ActiveFeeds(ctx, cityID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i], nil
		}
	}
	return nil, nil
}

func realtimeAlerts(list []feeds.Alert) []realtime.Alert {
	out := make([]realtime.Alert, 0, len(list))
	for _, a := range list {
		// Without dashes, as before the port: apps may match entity ids.
		out = append(out, realtime.Alert{
			ID: strings.ReplaceAll(a.ID, "-", ""), Title: a.Title, Description: a.Description, Effect: a.Effect,
			RouteID: a.RouteID, StopID: a.StopID, CreatedAt: a.CreatedAt, EndsAt: a.EndsAt,
		})
	}
	return out
}

func writeRealtime(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", realtimeType)
	_, _ = w.Write(body)
}
