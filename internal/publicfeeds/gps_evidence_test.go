package publicfeeds

import (
	"maps"
	"net/http"
	"strings"
	"testing"
)

// Two departures on the same line can both pass a position/time check.
func TestGPSChecksDepartureAndStopBeforePublishing(t *testing.T) {
	f := newFixture(t)
	files := maps.Clone(sampleGTFS)
	files["stops.txt"] = "stop_id,stop_name,stop_lat,stop_lon\nA,First,10,20\nB,Next,10,20.004\n"
	files["trips.txt"] = "route_id,service_id,trip_id,direction_id\nR1,W,run-a,0\nR1,W,run-b,1\n"
	files["stop_times.txt"] = "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nrun-a,09:10:00,09:10:00,A,1\nrun-a,09:15:00,09:15:00,B,4\nrun-b,09:13:00,09:13:00,A,1\nrun-b,09:18:00,09:18:00,B,4\n"
	writeZip(t, f.busZip, files)
	f.feeds.keys[f.bus.ID] = "test-key"
	for _, tc := range []struct {
		id, fields string
		want       bool
	}{
		{"valid", `"startDate":"20261125","startTime":"09:10:00","directionId":0,"stopId":"A","currentStopSequence":1,"currentStatus":"STOPPED_AT"`, true},
		{"id-only", `"startDate":"","startTime":""`, false},
		{"no-day", `"startDate":""`, false},
		{"no-time", `"startTime":""`, false},
		{"unrecognized", `"currentStatus":"UNKNOWN"`, false},
		{"wrong-start", `"startTime":"09:13:00"`, false},
		{"wrong-day", `"startDate":"20261124"`, false},
		{"direction", `"directionId":1`, false},
		{"cancelled", `"scheduleRelationship":"CANCELED"`, false},
		{"mismatch", `"stopId":"B","currentStopSequence":1,"currentStatus":"IN_TRANSIT_TO"`, false},
		{"unknown-stop", `"stopId":"Z"`, false},
		{"far-stopped", `"stopId":"B","currentStopSequence":4,"currentStatus":"STOPPED_AT"`, false},
		{"next", `"stopId":"B","currentStopSequence":4,"currentStatus":"IN_TRANSIT_TO"`, true},
	} {
		t.Run(tc.id, func(t *testing.T) {
			fields := tc.fields
			if !strings.Contains(fields, "startTime") {
				fields += `,"startTime":"09:10:00"`
			}
			if !strings.Contains(fields, "startDate") {
				fields += `,"startDate":"20261125"`
			}
			body := `{"vehicles":[{"latitude":10,"longitude":20.0001,"id":"` + tc.id + `","line":"R1","tripId":"run-a",` + fields + `}]}`
			rec := f.do(http.MethodPost, "/v1/realtime/"+f.bus.ID+"/vehicles", "", map[string]string{VehicleKeyHeader: "test-key"}, body)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"accepted":1`) || strings.Contains(rec.Body.String(), `"matchedTrips":1`) != tc.want {
				t.Errorf("push %d %s", rec.Code, rec.Body)
			}
			data := f.do(http.MethodGet, "/feeds/"+f.bus.ID+"/gtfs-rt", "harita.test", nil, "").Body.String()
			if !strings.Contains(data, "tl-vp-"+tc.id) || strings.Contains(data, "tl-tu-"+tc.id) != tc.want {
				t.Errorf("wrong passenger output for %s", tc.id)
			}
		})
	}
}
