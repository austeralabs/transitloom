package lines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/editing"
	"github.com/transitloom/transitloom/internal/platform/auth"
	"github.com/transitloom/transitloom/internal/platform/httpx"
)

const (
	nominatimURL  = "https://nominatim.openstreetmap.org/search"
	userAgent     = "Transitloom"
	placeTimeout  = 15 * time.Second
	maxPlaceName  = 200
	msgNoLocation = "Some of this line’s stops have no location."
	msgNotPublish = "The city must be published once before a path can be drawn."
	msgRoadOnly   = "A path can only be drawn for road lines."
)

type suggestion struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Exact     bool    `json:"exact"`
}

// suggestPlace says where a stop is: a place search for the stop within the city, else the city's own place. It
// answers 204 when neither is found, so the panel asks the user to place the stop by hand.
func (m *Module) suggestPlace(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := strings.TrimSpace(r.URL.Query().Get("q"))
	if name == "" || utf8.RuneCountInString(name) > maxPlaceName {
		httpx.BadRequest(w, "A stop name is required.")
		return
	}
	city, err := m.cityOf(ctx)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if p, ok := m.search(ctx, name+", "+city.Name); ok {
		httpx.OK(w, suggestion{Latitude: p.Latitude, Longitude: p.Longitude, Exact: true})
		return
	}
	if p, ok := m.search(ctx, city.Name); ok {
		httpx.OK(w, suggestion{Latitude: p.Latitude, Longitude: p.Longitude, Exact: false})
		return
	}
	httpx.NoContent(w)
}

// drawShape draws a road line's path along the streets, one leg per pair of stops, using the city's engine.
func (m *Module) drawShape(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, routeID := r.Context(), feedOf(r), r.PathValue("routeID")
	route, found, err := m.findRoute(ctx, feedID, routeID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !found {
		httpx.NotFound(w)
		return
	}
	if t := route.Values["route_type"]; t != "3" && t != "11" {
		httpx.BadRequest(w, msgRoadOnly)
		return
	}
	city, err := m.cityOf(ctx)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !m.engineAnswers(ctx, city.EngineURL) {
		httpx.Error(w, http.StatusConflict, msgNotPublish)
		return
	}
	stops, err := m.indexed(ctx, feedID, editing.FileStops, "stop_id")
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	trips, err := m.editor.TripSummaries(ctx, feedID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var mine []editing.TripSummary
	for _, t := range trips {
		if t.RouteID == routeID && !t.Removed && len(t.Pattern) > 1 {
			mine = append(mine, t)
		}
	}
	keys, patterns := groupBy(mine, func(t editing.TripSummary) string { return strings.Join(t.Pattern, "\n") })
	for i, key := range keys {
		group := patterns[i]
		places := make([]editing.LatLon, 0, len(group[0].Pattern))
		for _, id := range group[0].Pattern {
			p, ok := locationOf(stops[id])
			if !ok {
				httpx.BadRequest(w, msgNoLocation)
				return
			}
			places = append(places, p)
		}
		var path []editing.LatLon
		for j := 0; j+1 < len(places); j++ {
			// A pair the street network cannot join is drawn straight, so that one stop does not lose the whole line.
			leg := m.streetPath(ctx, city.EngineURL, places[j], places[j+1])
			if leg == nil {
				leg = []editing.LatLon{places[j], places[j+1]}
			}
			if len(path) > 0 && path[len(path)-1] == leg[0] {
				leg = leg[1:]
			}
			path = append(path, leg...)
		}
		tripIDs := make([]string, len(group))
		for j, t := range group {
			tripIDs[j] = t.ID
		}
		sum := sha256.Sum256([]byte(routeID + "\n" + key))
		shapeID := editing.AddedPrefix + hex.EncodeToString(sum[:])[:12]
		if err := m.editor.SaveShape(ctx, feedID, shapeID, path, tripIDs); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	if !m.record(w, r, feedID, "shape_drawn", route.Values["route_short_name"], nil) {
		return
	}
	httpx.NoContent(w)
}

// cityOf returns the signed-in user's city.
func (m *Module) cityOf(ctx context.Context) (*cities.City, error) {
	city, err := m.cityStore.ByID(ctx, auth.UserFrom(ctx).CityID)
	if err == nil && city == nil {
		err = cities.ErrNotFound
	}
	return city, err
}

// search asks the place search for a query's first result. Failures count as no result.
func (m *Module) search(ctx context.Context, query string) (editing.LatLon, bool) {
	params := url.Values{"format": {"jsonv2"}, "limit": {"1"}, "q": {query}}
	ctx, cancel := context.WithTimeout(ctx, placeTimeout)
	defer cancel()
	resp, err := m.fetch(ctx, m.searchURL+"?"+params.Encode())
	if err != nil {
		return editing.LatLon{}, false
	}
	defer resp.Body.Close()
	var found []struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&found) != nil || len(found) == 0 {
		return editing.LatLon{}, false
	}
	lat, errLat := strconv.ParseFloat(found[0].Lat, 64)
	lon, errLon := strconv.ParseFloat(found[0].Lon, 64)
	if errLat != nil || errLon != nil {
		return editing.LatLon{}, false
	}
	return editing.LatLon{Latitude: lat, Longitude: lon}, true
}

// engineAnswers reports whether the city's engine has its map, which it has once the city is published.
func (m *Module) engineAnswers(ctx context.Context, engine string) bool {
	resp, err := m.fetch(ctx, engine+"/api/v1/map/initial")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode/100 == 2
}

// streetPath asks the engine for the car route between two points, or nil when it has none.
func (m *Module) streetPath(ctx context.Context, engine string, from, to editing.LatLon) []editing.LatLon {
	params := url.Values{
		"fromPlace":     {place(from)},
		"toPlace":       {place(to)},
		"directModes":   {"CAR"},
		"transitModes":  {""},
		"maxDirectTime": {"7200"},
	}
	resp, err := m.fetch(ctx, engine+"/api/v5/plan?"+params.Encode())
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var plan struct {
		Direct []struct {
			Legs []struct {
				LegGeometry struct {
					Points    string `json:"points"`
					Precision int    `json:"precision"`
				} `json:"legGeometry"`
			} `json:"legs"`
		} `json:"direct"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&plan) != nil || len(plan.Direct) == 0 || len(plan.Direct[0].Legs) == 0 {
		return nil
	}
	geometry := plan.Direct[0].Legs[0].LegGeometry
	precision := geometry.Precision
	if precision == 0 {
		precision = 7
	}
	points := decodePolyline(geometry.Points, precision)
	if len(points) < 2 {
		return nil
	}
	return points
}

func (m *Module) fetch(ctx context.Context, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return m.client.Do(req)
}

func place(p editing.LatLon) string {
	return strconv.FormatFloat(p.Latitude, 'f', -1, 64) + "," + strconv.FormatFloat(p.Longitude, 'f', -1, 64)
}

func locationOf(row map[string]string) (editing.LatLon, bool) {
	lat, okLat := coordinate(row, "stop_lat")
	lon, okLon := coordinate(row, "stop_lon")
	return editing.LatLon{Latitude: lat, Longitude: lon}, okLat && okLon
}

// decodePolyline reads an encoded line, as the engine sends a leg's geometry.
func decodePolyline(encoded string, precision int) []editing.LatLon {
	factor := math.Pow(10, float64(precision))
	var out []editing.LatLon
	index, lat, lng := 0, 0, 0
	next := func() int {
		shift, result := 0, 0
		for index < len(encoded) {
			chunk := int(encoded[index]) - 63
			index++
			result |= (chunk & 0x1f) << shift
			shift += 5
			if chunk < 0x20 {
				break
			}
		}
		if result&1 != 0 {
			return ^(result >> 1)
		}
		return result >> 1
	}
	for index < len(encoded) {
		lat += next()
		lng += next()
		out = append(out, editing.LatLon{Latitude: float64(lat) / factor, Longitude: float64(lng) / factor})
	}
	return out
}
