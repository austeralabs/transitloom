// Package routing answers the public /v1 routing endpoints: a route plan, where a city's map opens, and place
// search. It asks the city's routing engine (MOTIS) and answers in its own format.
package routing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

// StopCodes finds stops by code or sign number, which the engine's own search does not know. It answers from
// the city's running release.
type StopCodes interface {
	Find(ctx context.Context, cityID, engineURL, text string) ([]CodedStop, error)
}

// CodedStop is a stop found by code or sign. EngineID is how the engine names it.
type CodedStop struct {
	Code, Sign, Name, EngineID string
}

// Alerts lists a city's service alerts bound to engine ids. It is best effort: an error means no alerts.
type Alerts interface {
	ForCity(ctx context.Context, cityID string) ([]EngineBoundAlert, error)
}

// EngineBoundAlert is a service alert on the engine's ids. An empty RouteID means every route of the feed, whose
// ids start with FeedPrefix; an empty StopID means no particular stop. Empty Title or Description reads as none.
type EngineBoundAlert struct {
	FeedPrefix, RouteID, StopID string
	Title, Description          string
}

const (
	// MOTIS's own default of 15 minutes hides valid trips; 45 minutes matched the settings MOTIS was measured with.
	maxWalkSeconds = "2700"
	// More than we return, because duplicates and stops outside the package get removed.
	matchesToRead = 30
	// Each costs an engine search, and a code rarely belongs to more than a stop or two.
	maxCodedStops = 4
	maxPlaces     = 8
	minQuery      = 2
	maxQuery      = 200
	alertsWait    = time.Second
	alertsKeptFor = 15 * time.Second
)

// MOTIS's RAIL also includes SUBWAY, so it must not be used: a rail-only package would get the metro too.
var motisModes = map[cities.Mode]string{
	cities.Bus:        "BUS,COACH",
	cities.Subway:     "SUBWAY",
	cities.Tram:       "TRAM",
	cities.Rail:       "HIGHSPEED_RAIL,LONG_DISTANCE,NIGHT_RAIL,REGIONAL_FAST_RAIL,REGIONAL_RAIL,SUBURBAN",
	cities.Ferry:      "FERRY",
	cities.Funicular:  "FUNICULAR",
	cities.AerialLift: "AERIAL_LIFT",
	cities.Other:      "OTHER",
}

// Module serves the routing endpoints. stopCodes and alerts may be nil.
type Module struct {
	stopCodes StopCodes
	alerts    Alerts
	engine    *http.Client

	mu     sync.Mutex
	cached map[string]cachedAlerts
}

type cachedAlerts struct {
	list  []EngineBoundAlert
	until time.Time
}

func New(stopCodes StopCodes, alerts Alerts) *Module {
	return &Module{stopCodes: stopCodes, alerts: alerts, engine: newEngineClient(), cached: map[string]cachedAlerts{}}
}

// Routes registers the endpoints behind requireKey, which puts the city on the request.
func (m *Module) Routes(mux *http.ServeMux, requireKey httpx.Middleware) {
	cors := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "X-Api-Key, Content-Type")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	for _, r := range []struct {
		path string
		fn   http.HandlerFunc
	}{
		{"/v1/plan", m.plan},
		{"/v1/info", m.info},
		{"/v1/places", m.places},
	} {
		mux.Handle("GET "+r.path, cors(requireKey(r.fn)))
		mux.Handle("OPTIONS "+r.path, cors(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	}
}

func (m *Module) info(w http.ResponseWriter, r *http.Request) {
	c := cities.From(r.Context())
	at, err := fetch[motisInitialMap](r.Context(), m.engine, c.EngineURL+"/api/v1/map/initial")
	if err != nil {
		engineUnavailable(w, c, err)
		return
	}
	modes, available := []string{}, []string{}
	for _, mode := range c.AllowedModes {
		modes = append(modes, mode.Lower())
		if c.PublishedModes == nil || slices.Contains(c.PublishedModes, mode) {
			available = append(available, mode.Lower())
		}
	}
	httpx.OK(w, infoResponse{
		Name:              c.Name,
		Modes:             modes,
		AvailableModes:    available,
		RequestsPerMinute: c.RequestsPerMinute,
		Map:               infoMap{Latitude: at.Lat, Longitude: at.Lon, Zoom: at.Zoom},
	})
}

func (m *Module) places(w http.ResponseWriter, r *http.Request) {
	c := cities.From(r.Context())
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if n := utf8.RuneCountInString(text); n < minQuery || n > maxQuery {
		httpx.BadRequest(w, fmt.Sprintf("'q' must be %d to %d characters.", minQuery, maxQuery))
		return
	}
	coded, err := m.codedPlaces(r.Context(), c, text)
	if err != nil {
		engineUnavailable(w, c, err)
		return
	}
	matches, err := m.search(r.Context(), c, text)
	if err != nil {
		engineUnavailable(w, c, err)
		return
	}
	places := append([]placeMatch{}, coded...)
	for _, match := range matches {
		places = append(places, placeFrom(match))
	}
	httpx.OK(w, placesResponse{Places: filterPlaces(c, places)})
}

// codedPlaces finds stops by code or sign. The engine knows such a stop once it has its name, so each one is
// searched by name to get its modes and area. Failing to find codes only costs those results.
func (m *Module) codedPlaces(ctx context.Context, c *cities.City, text string) ([]placeMatch, error) {
	if m.stopCodes == nil {
		return nil, nil
	}
	stops, err := m.stopCodes.Find(ctx, c.ID, c.EngineURL, text)
	if err != nil {
		slog.Warn("stop codes unavailable", "city", c.ID, "err", err)
		return nil, nil
	}
	if len(stops) > maxCodedStops {
		stops = stops[:maxCodedStops]
	}
	found := make([]*placeMatch, len(stops))
	errs := make([]error, len(stops))
	var wg sync.WaitGroup
	for i, stop := range stops {
		wg.Add(1)
		go func() {
			defer wg.Done()
			matches, err := m.search(ctx, c, stop.Name)
			if errors.Is(err, errNull) {
				return
			}
			if err != nil {
				errs[i] = err
				return
			}
			for _, match := range matches {
				if match.ID == stop.EngineID {
					p := placeFrom(match)
					p.Code, p.Sign = stop.Code, stop.Sign
					found[i] = &p
					return
				}
			}
		}()
	}
	wg.Wait()
	var out []placeMatch
	for i := range stops {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if found[i] != nil {
			out = append(out, *found[i])
		}
	}
	return out, nil
}

// search asks the engine's geocoder for words; a null answer is errNull.
func (m *Module) search(ctx context.Context, c *cities.City, words string) ([]motisMatch, error) {
	q := url.Values{"text": {words}, "numResults": {strconv.Itoa(matchesToRead)}}
	list, err := fetch[[]motisMatch](ctx, m.engine, c.EngineURL+"/api/v1/geocode?"+q.Encode())
	if err != nil {
		return nil, err
	}
	return *list, nil
}

func (m *Module) plan(w http.ResponseWriter, r *http.Request) {
	c := cities.From(r.Context())
	q := r.URL.Query()
	origin, ok := coordinate(q.Get("from"))
	if !ok {
		httpx.BadRequest(w, "'from' must be 'latitude,longitude'.")
		return
	}
	destination, ok := coordinate(q.Get("to"))
	if !ok {
		httpx.BadRequest(w, "'to' must be 'latitude,longitude'.")
		return
	}
	at := time.Now().UTC()
	if v := q.Get("time"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			httpx.BadRequest(w, "'time' must be an RFC 3339 time.")
			return
		}
		at = t.UTC()
	}

	selected := c.AllowedModes
	if list := q.Get("modes"); list != "" {
		selected = nil
		for _, part := range strings.Split(list, ",") {
			mode, ok := cities.ParseMode(part)
			if !ok {
				httpx.BadRequest(w, "Unknown mode. Valid modes: "+cities.ModeNames()+".")
				return
			}
			if !c.Allows(mode) {
				httpx.Forbidden(w, fmt.Sprintf("Mode '%s' is not in your package.", mode))
				return
			}
			if !slices.Contains(selected, mode) {
				selected = append(selected, mode)
			}
		}
	}
	transit := make([]string, 0, len(selected))
	for _, mode := range selected {
		transit = append(transit, motisModes[mode])
	}

	query := url.Values{
		"fromPlace":          {origin},
		"toPlace":            {destination},
		"time":               {at.Format("2006-01-02T15:04:05Z")},
		"transitModes":       {strings.Join(transit, ",")},
		"maxPreTransitTime":  {maxWalkSeconds},
		"maxPostTransitTime": {maxWalkSeconds},
	}
	plan, err := fetch[motisPlan](r.Context(), m.engine, c.EngineURL+"/api/v5/plan?"+query.Encode())
	if err == nil && !plan.complete() {
		err = errIncomplete
	}
	if err != nil {
		engineUnavailable(w, c, err)
		return
	}
	httpx.OK(w, planFrom(*plan, c, m.localAlerts(r.Context(), c.ID)))
}

var errIncomplete = errors.New("engine answer lacks required fields")

// localAlerts is best effort: routes keep working while the alerts are unavailable. Answers are kept for a
// little while, but a failure is not, so the next request asks again.
func (m *Module) localAlerts(ctx context.Context, cityID string) []EngineBoundAlert {
	if m.alerts == nil {
		return nil
	}
	m.mu.Lock()
	hit, ok := m.cached[cityID]
	m.mu.Unlock()
	if ok && time.Now().Before(hit.until) {
		return hit.list
	}
	actx, cancel := context.WithTimeout(ctx, alertsWait)
	defer cancel()
	list, err := m.alerts.ForCity(actx, cityID)
	if err != nil {
		slog.Warn("service alerts unavailable", "city", cityID, "err", err)
		return nil
	}
	m.mu.Lock()
	m.cached[cityID] = cachedAlerts{list: list, until: time.Now().Add(alertsKeptFor)}
	m.mu.Unlock()
	return list
}

// coordinate reads "latitude,longitude" and returns it formatted without locale-dependent separators.
func coordinate(value string) (string, bool) {
	parts := strings.Split(value, ",")
	if len(parts) != 2 {
		return "", false
	}
	lat, errLat := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	lon, errLon := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if errLat != nil || errLon != nil || !(lat >= -90 && lat <= 90) || !(lon >= -180 && lon <= 180) {
		return "", false
	}
	return strconv.FormatFloat(lat, 'f', -1, 64) + "," + strconv.FormatFloat(lon, 'f', -1, 64), true
}

// engineUnavailable answers 502 with no details; the cause goes to the log.
func engineUnavailable(w http.ResponseWriter, c *cities.City, err error) {
	slog.Error("routing engine failed", "city", c.ID, "err", engineCause(err))
	httpx.Error(w, http.StatusBadGateway, "Routing engine is unavailable.")
}
