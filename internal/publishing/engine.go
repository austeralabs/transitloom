package publishing

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/engine"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/gtfs"
)

// Sampling limits: the smoke test tries several trips because any one may run only on rare days.
const (
	tripsToTry             = 5
	maxImpactCorridors     = 8
	slowerThresholdSeconds = 600
)

// writeInput lays out what an engine imports: the map, the feed files, config.yml, and the port MOTIS will answer
// on, which only this machine reaches. Paths and the tenant's realtime address are written as JSON strings, which
// are also valid YAML scalars, so no value can add keys.
func writeInput(dir, mapPath, motisDir string, files []feeds.PublishableFeed) error {
	if err := os.MkdirAll(filepath.Join(dir, "feeds"), 0o755); err != nil {
		return err
	}
	if err := copyFile(mapPath, filepath.Join(dir, "map.osm.pbf")); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	quote := func(v string) string {
		raw, _ := json.Marshal(v)
		return string(raw)
	}
	config := fmt.Sprintf(`server:
  host: 127.0.0.1
  port: "%d"
  web_folder: %s
osm: %s
tiles:
  profile: %s
  db_size: 274877906944
street_routing: true
geocoding: true
reverse_geocoding: true
timetable:
  update_interval: 60
  first_day: TODAY
  num_days: 365
  route_shapes:
    mode: missing
    clasz:
      COACH: false
  datasets:
`, port, quote(filepath.Join(motisDir, "ui")), quote(filepath.Join(dir, "map.osm.pbf")),
		quote(filepath.Join(motisDir, "tiles-profiles", "full.lua")))
	for i, f := range files {
		name := fmt.Sprintf("%d-%s.zip", i, f.SHA256)
		if err := copyFile(f.Path, filepath.Join(dir, "feeds", name)); err != nil {
			return err
		}
		config += fmt.Sprintf("    feed%d:\n      path: %s\n", i, quote(filepath.Join(dir, "feeds", name)))
		if f.RealtimeURL != nil {
			config += fmt.Sprintf("      rt:\n        - url: %s\n", quote(*f.RealtimeURL))
		}
	}
	if err := os.WriteFile(filepath.Join(dir, engine.PortFile), []byte(strconv.Itoa(port)), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "config.yml"), []byte(config), 0o644)
}

// freePort asks the system for a port no one uses now.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

type corridor struct{ from, to string }

type planResponse struct {
	Itineraries []planItinerary `json:"itineraries"`
}

type planItinerary struct {
	Duration int       `json:"duration"`
	Legs     []planLeg `json:"legs"`
}

type planLeg struct {
	Mode      string    `json:"mode"`
	From      planPlace `json:"from"`
	To        planPlace `json:"to"`
	RouteID   string    `json:"routeId"`
	TripID    string    `json:"tripId"`
	Cancelled bool      `json:"cancelled"`
}

type planPlace struct {
	StopID string `json:"stopId"`
}

type engineStatusError int

func (e engineStatusError) Error() string { return fmt.Sprintf("engine answered %d", int(e)) }

// feedPrefixOf extracts the "feed<N>_" dataset prefix from a MOTIS identifier, or "" when it has none.
func feedPrefixOf(id string) string {
	if !strings.HasPrefix(id, "feed") {
		return ""
	}
	i := len("feed")
	for i < len(id) && id[i] >= '0' && id[i] <= '9' {
		i++
	}
	if i == len("feed") || i >= len(id) || id[i] != '_' || i+1 >= len(id) {
		return ""
	}
	return id[:i+1]
}

// legFeedPrefix returns the single "feed<N>_" dataset a transit leg belongs to, or "" when it cannot be
// attributed to one dataset (missing, unprefixed or conflicting identifiers).
func legFeedPrefix(leg planLeg) string {
	// MOTIS can qualify the trip ID with the service date and start time.
	tripID := leg.TripID
	if date, rest, ok := strings.Cut(tripID, "_"); ok && len(date) == 8 && !strings.HasPrefix(date, "feed") {
		if clock, id, ok := strings.Cut(rest, "_"); ok && len(clock) == 5 && clock[2] == ':' {
			tripID = id
		}
	}
	found := ""
	for _, id := range []string{leg.RouteID, tripID, leg.From.StopID, leg.To.StopID} {
		if id == "" {
			continue
		}
		prefix := feedPrefixOf(id)
		if prefix == "" || (found != "" && prefix != found) {
			return ""
		}
		found = prefix
	}
	return found
}

// validTransitItinerary reports whether it is an uncancelled transit trip whose non-walk legs are all real,
// feed-attributed transit legs. When feedPrefix is non-empty, at least one transit leg must belong to that feed.
func validTransitItinerary(it planItinerary, feedPrefix string) bool {
	matchedFeed := false
	for _, leg := range it.Legs {
		if leg.Cancelled {
			return false
		}
		if leg.Mode == "WALK" {
			continue
		}
		if _, ok := cities.FromMOTIS(leg.Mode); !ok {
			return false
		}
		prefix := legFeedPrefix(leg)
		if prefix == "" {
			return false
		}
		if feedPrefix == "" || prefix == feedPrefix {
			matchedFeed = true
		}
	}
	return matchedFeed
}

// planTime is the departure the checks ask for: 05:00 UTC the day after today, when the timetable has trips.
func planTime(today time.Time) string {
	return today.AddDate(0, 0, 1).Add(5 * time.Hour).UTC().Format("2006-01-02T15:04:05Z")
}

// findsRoute reports whether the engine plans a real, uncancelled transit trip using feedPrefix for one of the
// feed's sample corridors.
func findsRoute(ctx context.Context, client *http.Client, engineURL, zipPath, feedPrefix string, today time.Time) (bool, error) {
	corridors, err := sampleCorridors(zipPath, tripsToTry)
	if err != nil {
		return false, err
	}
	for _, c := range corridors {
		duration, err := fastest(ctx, client, engineURL, c, feedPrefix, today)
		if err != nil {
			var status engineStatusError
			if errors.As(err, &status) {
				continue
			}
			return false, err
		}
		if duration > 0 {
			return true, nil
		}
	}
	return false, nil
}

// fastest returns the quickest usable transit journey in seconds. Zero means
// the engine answered successfully but offered no usable transit journey.
func fastest(ctx context.Context, client *http.Client, engineURL string, c corridor, feedPrefix string, today time.Time) (int, error) {
	q := url.Values{"fromPlace": {c.from}, "toPlace": {c.to}, "time": {planTime(today)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, engineURL+"/api/v5/plan?"+q.Encode(), nil)
	if err != nil {
		return 0, err
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, res.Body)
		return 0, engineStatusError(res.StatusCode)
	}
	var body planResponse
	dec := json.NewDecoder(res.Body)
	if err := dec.Decode(&body); err != nil {
		return 0, err
	}
	if body.Itineraries == nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return 0, errors.New("invalid plan response")
	}
	best := 0
	for _, it := range body.Itineraries {
		if it.Duration > 0 && (best == 0 || it.Duration < best) && validTransitItinerary(it, feedPrefix) {
			best = it.Duration
		}
	}
	return best, nil
}

// compareImpact samples the active ZIPs so a removed corridor cannot disappear
// from the test itself. Take one routed pair per feed per round before filling
// the remaining budget. Connections can be served by a different feed.
func compareImpact(ctx context.Context, client *http.Client, previousURL, candidateURL string, previousPaths []string, today time.Time) (*RoutingImpact, error) {
	perFeed := make([][]corridor, len(previousPaths))
	for i, path := range previousPaths {
		sampled, err := sampleCorridors(path, maxImpactCorridors)
		if err != nil {
			return nil, err
		}
		if len(sampled) == 0 {
			return nil, fmt.Errorf("no sample corridors in active feed %d", i)
		}
		perFeed[i] = sampled
	}

	target := max(maxImpactCorridors, len(perFeed))
	seen := map[corridor]bool{}
	var impact RoutingImpact
	maxAdded := 0
	for impact.SampledCorridors < target {
		start := impact.SampledCorridors
		for i := range perFeed {
			if impact.SampledCorridors >= target {
				break
			}
			for len(perFeed[i]) > 0 {
				c := perFeed[i][0]
				perFeed[i] = perFeed[i][1:]
				if seen[c] {
					continue
				}
				seen[c] = true
				before, err := fastest(ctx, client, previousURL, c, "", today)
				if err != nil {
					return nil, err
				}
				if before == 0 {
					continue
				}
				after, err := fastest(ctx, client, candidateURL, c, "", today)
				if err != nil {
					return nil, err
				}
				impact.SampledCorridors++
				switch {
				case after == 0:
					impact.LostCorridors++
				case after-before >= slowerThresholdSeconds:
					impact.SlowerCorridors++
					maxAdded = max(maxAdded, after-before)
				}
				break
			}
		}
		if impact.SampledCorridors == start {
			break
		}
	}
	if impact.SampledCorridors == 0 {
		return nil, nil
	}
	impact.MaxAddedMinutes = int(math.Round(float64(maxAdded) / 60))
	return &impact, nil
}

// sampleCorridors picks up to max corridors from a feed: each trip's first stop and its last other stop. A line
// ends where it starts, and a trip that starts and ends at one stop has no route between them, so the last stop is
// not the first. Trips are read in file order, so a trip's stop times must be contiguous.
func sampleCorridors(zipPath string, limit int) ([]corridor, error) {
	return withZip(zipPath, func(zr *zip.Reader) ([]corridor, error) {
		coords := map[string]string{}
		err := gtfs.Rows(zr, "stops.txt", func(row map[string]string) error {
			lat, errLat := strconv.ParseFloat(row["stop_lat"], 64)
			lon, errLon := strconv.ParseFloat(row["stop_lon"], 64)
			if errLat == nil && errLon == nil {
				coords[row["stop_id"]] = strconv.FormatFloat(lat, 'f', -1, 64) + "," + strconv.FormatFloat(lon, 'f', -1, 64)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}

		var out []corridor
		seen := map[corridor]bool{}
		// add reports whether the sample is full.
		add := func(rows []stopTime) bool {
			c, ok := ends(rows, coords)
			if !ok || seen[c] {
				return false
			}
			seen[c] = true
			out = append(out, c)
			return len(out) == limit
		}
		var trip string
		var rows []stopTime
		full := false
		err = gtfs.Rows(zr, "stop_times.txt", func(row map[string]string) error {
			if row["trip_id"] != trip {
				if add(rows) {
					full = true
					return gtfs.ErrStop
				}
				trip = row["trip_id"]
				rows = rows[:0]
			}
			seq, _ := strconv.Atoi(row["stop_sequence"])
			rows = append(rows, stopTime{seq: seq, stop: row["stop_id"]})
			return nil
		})
		if err != nil {
			return nil, err
		}
		if !full {
			add(rows)
		}
		return out, nil
	})
}

type stopTime struct {
	seq  int
	stop string
}

// ends gives a trip's first stop and its last stop that differs from the first, with their coordinates.
func ends(rows []stopTime, coords map[string]string) (corridor, bool) {
	if len(rows) == 0 {
		return corridor{}, false
	}
	first := rows[0]
	for _, r := range rows[1:] {
		if r.seq < first.seq {
			first = r
		}
	}
	var last *stopTime
	for i := range rows {
		if rows[i].stop == first.stop {
			continue
		}
		if last == nil || rows[i].seq > last.seq {
			last = &rows[i]
		}
	}
	if last == nil {
		return corridor{}, false
	}
	from, okFrom := coords[first.stop]
	to, okTo := coords[last.stop]
	if !okFrom || !okTo {
		return corridor{}, false
	}
	return corridor{from: from, to: to}, true
}

func withZip[T any](path string, fn func(*zip.Reader) (T, error)) (T, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		var zero T
		return zero, err
	}
	defer zr.Close()
	return fn(&zr.Reader)
}

// publishedModes lists the transit modes the feeds have routes for, in the city's mode order.
func publishedModes(files []feeds.PublishableFeed) ([]cities.Mode, error) {
	found := map[cities.Mode]bool{}
	for _, f := range files {
		_, err := withZip(f.Path, func(zr *zip.Reader) (struct{}, error) {
			return struct{}{}, gtfs.Rows(zr, "routes.txt", func(row map[string]string) error {
				if t, err := strconv.Atoi(row["route_type"]); err == nil {
					if mode, ok := cities.FromRouteType(t); ok {
						found[mode] = true
					}
				}
				return nil
			})
		})
		if err != nil {
			return nil, err
		}
	}
	out := []cities.Mode{}
	for _, mode := range cities.AllModes {
		if found[mode] {
			out = append(out, mode)
		}
	}
	return out, nil
}

// carRoutes lists the lines with a trip that carries cars, named as the engine names them: by the feed's place in
// its input, then the line's id.
func carRoutes(files []feeds.PublishableFeed) ([]string, error) {
	set := map[string]bool{}
	for i, f := range files {
		_, err := withZip(f.Path, func(zr *zip.Reader) (struct{}, error) {
			return struct{}{}, gtfs.Rows(zr, "trips.txt", func(row map[string]string) error {
				if row["cars_allowed"] == "1" {
					set[fmt.Sprintf("feed%d_%s", i, row["route_id"])] = true
				}
				return nil
			})
		})
		if err != nil {
			return nil, err
		}
	}
	return sortedKeys(set), nil
}

// approximateRoutes lists the lines marked in the panel, and the lines of trips whose frequency gives no exact times.
// A missing exact_times means 0 in GTFS: not exact.
func approximateRoutes(files []feeds.PublishableFeed) ([]string, error) {
	set := map[string]bool{}
	for i, f := range files {
		_, err := withZip(f.Path, func(zr *zip.Reader) (struct{}, error) {
			if err := gtfs.Rows(zr, "routes.txt", func(row map[string]string) error {
				if row[gtfs.ApproximateColumn] == "1" {
					set[fmt.Sprintf("feed%d_%s", i, row["route_id"])] = true
				}
				return nil
			}); err != nil {
				return struct{}{}, err
			}
			inexact := map[string]bool{}
			if err := gtfs.Rows(zr, "frequencies.txt", func(row map[string]string) error {
				if row["exact_times"] != "1" {
					inexact[row["trip_id"]] = true
				}
				return nil
			}); err != nil {
				return struct{}{}, err
			}
			if len(inexact) == 0 {
				return struct{}{}, nil
			}
			return struct{}{}, gtfs.Rows(zr, "trips.txt", func(row map[string]string) error {
				if inexact[row["trip_id"]] {
					set[fmt.Sprintf("feed%d_%s", i, row["route_id"])] = true
				}
				return nil
			})
		})
		if err != nil {
			return nil, err
		}
	}
	return sortedKeys(set), nil
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
