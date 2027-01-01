package publicfeeds

import (
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGPSAssignmentsDoNotCrossScheduleChanges(t *testing.T) {
	f := newFixture(t)
	f.feeds.keys[f.bus.ID] = "bus-key"
	push := func(trip string, matched bool) {
		t.Helper()
		body := `{"vehicles":[{"id":"bus","latitude":38.4189,"longitude":27.1287,"tripId":"` + trip + `"}]}`
		res := f.do("POST", "/v1/realtime/"+f.bus.ID+"/vehicles", "", map[string]string{VehicleKeyHeader: "bus-key"}, body)
		if res.Code != http.StatusOK || strings.Contains(res.Body.String(), `"matchedTrips":1`) != matched {
			t.Fatalf("push %s: %d %s", trip, res.Code, res.Body)
		}
	}
	read := func(suffix string) string {
		t.Helper()
		res := f.do("GET", "/feeds/"+f.bus.ID+"/gtfs-rt"+suffix, "harita.test", nil, "")
		if res.Code != http.StatusOK {
			t.Fatalf("%s: status %d", suffix, res.Code)
		}
		return res.Body.String()
	}
	push("T1", true)
	if !strings.Contains(read(""), "tl-tu-bus") {
		t.Fatal("missing trip update on original schedule")
	}

	next := maps.Clone(sampleGTFS)
	for _, file := range []string{"trips.txt", "stop_times.txt"} {
		next[file] = strings.ReplaceAll(next[file], "T1", "T2")
	}
	path := filepath.Join(t.TempDir(), "next.zip")
	writeZip(t, path, next)
	release := &f.mod.releases.(fakeReleases)[f.city.ID][1]
	release.Path, release.ReleaseID, release.Sha256 = path, "r2", "ccc"
	for _, suffix := range []string{"", "/vehicle-positions", "/trip-updates"} {
		data := read(suffix)
		if strings.Contains(data, "T1") || strings.Contains(data, "tl-tu-bus") || strings.Contains(data, "S1") || strings.Contains(data, "R1") {
			t.Errorf("%s: old timetable leaked into new release", suffix)
		}
		if suffix != "/trip-updates" && !strings.Contains(data, "tl-vp-bus") {
			t.Errorf("%s: lost GPS position", suffix)
		}
	}
	push("T2", false)
	if strings.Contains(read(""), "tl-tu-bus") {
		t.Fatal("same timestamp resolved conflicting trips across releases")
	}
	f.clock = f.clock.Add(time.Second)
	push("T2", true)
	if !strings.Contains(read("/trip-updates"), "T2") {
		t.Fatal("missing updated trip after a fresh measurement")
	}
}
