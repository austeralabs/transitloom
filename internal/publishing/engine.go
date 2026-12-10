package publishing

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/engine"
	"github.com/transitloom/transitloom/internal/feeds"
	"github.com/transitloom/transitloom/internal/platform/gtfs"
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

// planTime is the departure the checks ask for: 05:00 UTC the day after today, when the timetable has trips.
func planTime(today time.Time) string {
	return today.AddDate(0, 0, 1).Add(5 * time.Hour).UTC().Format("2006-01-02T15:04:05Z")
}

// findsRoute reports whether the engine plans a trip for one of the feed's sample corridors.
func findsRoute(ctx context.Context, client *http.Client, engineURL, zipPath string, today time.Time) (bool, error) {
	corridors, err := sampleCorridors(zipPath, tripsToTry)
	if err != nil {
		return false, err
	}
	for _, c := range corridors {
		_, ok, err := planDurations(ctx, client, engineURL, c, today)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// planDurations asks the engine for trips on a corridor. ok is false when it answers with no trip or an error status.
func planDurations(ctx context.Context, client *http.Client, engineURL string, c corridor, today time.Time) ([]int, bool, error) {
	q := url.Values{"fromPlace": {c.from}, "toPlace": {c.to}, "time": {planTime(today)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, engineURL+"/api/v5/plan?"+q.Encode(), nil)
	if err != nil {
		return nil, false, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, res.Body)
		return nil, false, nil
	}
	var body struct {
		Itineraries []struct {
			Duration int `json:"duration"`
		} `json:"itineraries"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, false, err
	}
	durations := make([]int, 0, len(body.Itineraries))
	for _, it := range body.Itineraries {
		durations = append(durations, it.Duration)
	}
	return durations, len(body.Itineraries) > 0, nil
}

// compareImpact asks both engines for the same sample trips and counts the corridors that were lost or got slower.
// Nil when none of the corridors had a trip on the previous engine.
func compareImpact(ctx context.Context, client *http.Client, previousURL, candidateURL string, files []feeds.PublishableFeed, today time.Time) (*RoutingImpact, error) {
	var corridors []corridor
	for _, f := range files {
		sampled, err := sampleCorridors(f.Path, maxImpactCorridors)
		if err != nil {
			return nil, err
		}
		for _, c := range sampled {
			if !slices.Contains(corridors, c) {
				corridors = append(corridors, c)
			}
		}
	}
	if len(corridors) > maxImpactCorridors {
		corridors = corridors[:maxImpactCorridors]
	}

	var sampled, lost, slower, maxAdded int
	for _, c := range corridors {
		beforeOK, beforeSec, beforeTimed := fastest(ctx, client, previousURL, c, today)
		if !beforeOK {
			continue
		}
		sampled++
		afterOK, afterSec, afterTimed := fastest(ctx, client, candidateURL, c, today)
		if !afterOK {
			lost++
			continue
		}
		if beforeTimed && afterTimed && afterSec-beforeSec >= slowerThresholdSeconds {
			slower++
			maxAdded = max(maxAdded, afterSec-beforeSec)
		}
	}
	if sampled == 0 {
		return nil, nil
	}
	return &RoutingImpact{SampledCorridors: sampled, LostCorridors: lost, SlowerCorridors: slower, MaxAddedMinutes: int(math.Round(float64(maxAdded) / 60))}, nil
}

// fastest returns the quickest trip of a corridor in seconds. Errors count as no trip: the comparison must go on.
func fastest(ctx context.Context, client *http.Client, engineURL string, c corridor, today time.Time) (hasRoute bool, seconds int, timed bool) {
	durations, ok, err := planDurations(ctx, client, engineURL, c, today)
	if err != nil {
		slog.Warn("trip comparison failed", "error", err)
		return false, 0, false
	}
	if !ok {
		return false, 0, false
	}
	for _, d := range durations {
		if d > 0 && (!timed || d < seconds) {
			seconds, timed = d, true
		}
	}
	return true, seconds, timed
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
