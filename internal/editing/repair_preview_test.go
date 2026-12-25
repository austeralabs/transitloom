package editing

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

func TestRepairPreviewNamesTheLinesLeftWithoutTrips(t *testing.T) {
	h := newHarness(t)
	h.feeds.upstream[h.feedA] = gtfsZip(t, map[string]string{
		FileRoutes: "route_id,route_short_name,route_long_name\nR1,Rail,North\nR2,Rail,South\nR3,3,\nR4,4,\n",
		FileTrips:  "route_id,service_id,trip_id\nR1,WK,T1\nR1,WK,NO_TIMES1\nR2,WK,NO_TIMES2\nR3,WK,NO_TIMES3\nR4,WK,NO_TIMES4\n",
		FileStopTimes: "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"T1,08:00:00,08:00:00,S1,1\nT1,08:10:00,08:10:00,S2,2\n",
	})
	// Line 4 was already emptied by hand, so the repair takes nothing from it.
	if err := h.m.SetTripRemoved(context.Background(), h.feedA, "NO_TIMES4", true); err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string][]string{"removeBrokenTrips": {"3", "Rail · South"}, "fixStopTimes": {}} {
		var impact repairImpact
		decode(t, h.serve(h.usr, http.MethodGet, "/admin/v1/feeds/"+h.feedA+"/repairs/preview?kind="+kind, nil), http.StatusOK, &impact)
		if impact.EmptiedLines == nil || !slices.Equal(impact.EmptiedLines, want) {
			t.Errorf("%s: emptied lines = %#v, want %#v", kind, impact.EmptiedLines, want)
		}
	}
}

func TestRemovedTripsLeaveNoRowsInOtherFiles(t *testing.T) {
	in := writeTestZip(t, map[string]string{
		FileTrips: "route_id,service_id,trip_id\nR,WK,GOOD\nR,WK,BROKEN\nR,WK,BY_HAND\nR,WK,\n",
		FileStopTimes: "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"GOOD,08:00:00,08:00:00,S1,1\nGOOD,08:10:00,08:10:00,S2,2\nBROKEN,09:00:00,09:00:00,S1,1\n" +
			"BY_HAND,08:00:00,08:00:00,S1,1\nBY_HAND,08:10:00,08:10:00,S2,2\n",
		// The agency's own row for an unknown trip is an error in the source, which this repair does not touch.
		"frequencies.txt":  "trip_id,headway_secs\nGOOD,600\nBROKEN,600\nBY_HAND,600\nUNKNOWN,600\n",
		"transfers.txt":    "from_stop_id,from_trip_id,to_trip_id\nplain,,\nkept,GOOD,GOOD\nfrom,BROKEN,GOOD\nto,GOOD,BY_HAND\n",
		"attributions.txt": "attribution_id,trip_id\nall,\nkept,GOOD\ngone,BROKEN\n",
	})
	plan := buildPlan{removeBroken: true, removed: map[string]bool{"BY_HAND": true}}
	for file, want := range map[string]struct {
		column string
		rows   []string
	}{
		"frequencies.txt":  {"trip_id", []string{"GOOD", "UNKNOWN"}},
		"transfers.txt":    {"from_stop_id", []string{"plain", "kept"}},
		"attributions.txt": {"attribution_id", []string{"all", "kept"}},
	} {
		if got := builtRows(t, in, plan, file, want.column); !slices.Equal(got, want.rows) {
			t.Errorf("%s = %v, want %v", file, got, want.rows)
		}
	}
}
