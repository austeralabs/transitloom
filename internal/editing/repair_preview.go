package editing

import (
	"archive/zip"
	"io"
	"net/http"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/gtfs"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

type repairImpact struct {
	Trips     int `json:"trips"`
	StopTimes int `json:"stopTimes"`
	// EmptiedLines names the lines that lose all their trips. They stay in the file.
	EmptiedLines []string `json:"emptiedLines"`
	tripIDs      map[string]bool
}

func (i *repairImpact) countTrip(id string) {
	if id != "" && !i.tripIDs[id] {
		i.tripIDs[id] = true
		i.Trips++
	}
}

// Use the same filters and edits as a build, without writing a zip or saving the repair.
func (p *panel) previewRepair(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	kind := r.URL.Query().Get("kind")
	if kind != "fixStopTimes" && kind != "removeBrokenTrips" {
		httpx.BadRequest(w, "Choose a repair to preview.")
		return
	}
	ctx := r.Context()
	path, _, err := p.Feeds.UpstreamFile(ctx, feed.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if path == "" {
		httpx.Error(w, http.StatusConflict, "This data has no file to correct. Fix the source link and check again.")
		return
	}
	stored, err := p.m.storedEdits(ctx, feed.ID, "")
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	plan, err := planFrom(stored)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	impact := repairImpact{EmptiedLines: []string{}, tripIDs: map[string]bool{}}
	err = withZip(path, func(zr *zip.Reader) error {
		rules := rewriteRules{plan: plan, filtered: true, impact: &impact}
		if kind == "removeBrokenTrips" || plan.removeBroken {
			usable, stops, err := usableTrips(zr, plan)
			if err != nil {
				return err
			}
			rules.usable, rules.validStops = usable, stops
		}
		if kind == "fixStopTimes" {
			fixes, err := repairedStopTimes(zr, plan.byFile[FileStopTimes], plan.removed, rules.usable)
			if err != nil || len(fixes) == 0 {
				return err
			}
			rules.repaired, rules.timeFixesHere = fixes, true
		} else if trips := gtfs.Find(zr, FileTrips); trips != nil {
			tripRules := rules
			tripRules.validStops = nil
			if err := rewriteEntry(trips, io.Discard, plan.byFile[FileTrips], tripRules); err != nil {
				return err
			}
			if impact.EmptiedLines, err = emptiedLines(zr, plan, rules.usable); err != nil {
				return err
			}
		}
		if times := gtfs.Find(zr, FileStopTimes); times != nil {
			return rewriteEntry(times, io.Discard, plan.byFile[FileStopTimes], rules)
		}
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, impact)
}

// emptiedLines names the lines that have trips in the draft and none once only the usable ones are kept.
func emptiedLines(zr *zip.Reader, plan buildPlan, usable map[string]bool) ([]string, error) {
	kept, losing := map[string]bool{}, map[string]bool{}
	edits := plan.byFile[FileTrips]
	for id, trip := range edits {
		if !plan.removed[id] {
			kept[trip["route_id"]] = true
		}
	}
	err := gtfs.Rows(zr, FileTrips, func(row map[string]string) error {
		id, route := row["trip_id"], row["route_id"]
		switch {
		case plan.removed[id]:
		case usable[id]:
			kept[valueOr(edits[id], "route_id", route)] = true
		default:
			losing[route] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	routes, err := fileRows(zr, FileRoutes, plan.byFile[FileRoutes])
	if err != nil {
		return nil, err
	}
	// Lines can share a short name, so the long name is shown too.
	names := map[string]string{}
	for _, route := range routes {
		name := previewLabel(route.Values)
		if long := route.Values["route_long_name"]; long != "" && long != name {
			name += " · " + long
		}
		names[route.Values["route_id"]] = name
	}
	emptied := map[string]bool{}
	for route := range losing {
		if route != "" && !kept[route] {
			emptied[labelOr(names, route)] = true
		}
	}
	return sortedNames(emptied), nil
}
