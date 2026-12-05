package publishing

import (
	"path/filepath"
	"testing"
)

func TestSampleCorridorsTakesEachTripsFirstAndLastOtherStop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feed.zip")
	writeZipFiles(t, path, map[string]string{
		"stops.txt": "stop_id,stop_lat,stop_lon\ns1,38.4,27.1\ns2,38.41,27.11\ns3,38.42,27.12\nbad,x,y\n",
		"stop_times.txt": "trip_id,stop_id,stop_sequence\n" +
			// First and last other stop, in file order.
			"t1,s1,1\nt1,s2,2\nt1,s3,3\n" +
			// Only one stop, and a loop that returns to its first stop: no corridor.
			"t2,s1,1\n" +
			"t3,s1,1\nt3,s1,2\n" +
			// A stop without coordinates: no corridor.
			"t4,s1,1\nt4,bad,2\n",
	})

	got, err := sampleCorridors(path, 5)
	if err != nil {
		t.Fatal(err)
	}

	want := []corridor{{from: "38.4,27.1", to: "38.42,27.12"}}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("corridors %v, want %v", got, want)
	}
}

func TestPlanTimeIsTheDayAfterTodayAtFiveUTC(t *testing.T) {
	if got := planTime(today); got != "2026-11-03T05:00:00Z" {
		t.Fatalf("plan time %s", got)
	}
}
