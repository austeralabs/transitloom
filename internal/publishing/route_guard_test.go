package publishing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
)

// The candidate can still route the first trip. Only a check against the
// previous release can find the second corridor, removed from the new ZIP.
func TestPublicationBlocksRemovedTransitCorridor(t *testing.T) {
	for _, via := range []string{"publish", "nightly", "rollback"} {
		t.Run(via, func(t *testing.T) {
			f := setup(t)
			f.writeRejectingValidator()
			writeSource := func(both bool) {
				trips := "route_id,service_id,trip_id\nr1,w,t1\n"
				times := "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nt1,08:00:00,08:00:00,s1,1\nt1,08:10:00,08:10:00,s2,2\n"
				if both {
					trips += "r1,w,t2\n"
					times += "t2,08:00:00,08:00:00,s1,1\nt2,08:20:00,08:20:00,s3,2\n"
				}
				writeZipFiles(t, f.source, map[string]string{
					"routes.txt":     "route_id,route_short_name,route_type\nr1,1,3\n",
					"trips.txt":      trips,
					"stops.txt":      "stop_id,stop_name,stop_lat,stop_lon\ns1,A,38.4,27.1\ns2,B,38.41,27.11\ns3,C,38.42,27.12\n",
					"stop_times.txt": times,
				})
			}
			engine := func(candidate bool) string {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/api/v5/plan" {
						io.WriteString(w, "{}")
						return
					}
					if candidate && r.URL.Query().Get("toPlace") == "38.42,27.12" {
						io.WriteString(w, `{"itineraries":[{"duration":200,"legs":[{"mode":"WALK","duration":200}]}]}`)
						return
					}
					io.WriteString(w, `{"itineraries":[{"duration":600,"legs":[{"mode":"BUS","duration":600,"routeId":"feed0_r1","tripId":"20261103_08:00_feed0_t1"}]}]}`)
				}))
				t.Cleanup(server.Close)
				return server.URL
			}
			id := f.feed("bus")
			checkSource := func() {
				t.Helper()
				if check, err := f.feeds.Check(f.ctx, id, f.source); err != nil || check.Status != feeds.Accepted {
					t.Fatalf("check: %+v, %v", check, err)
				}
			}
			if via == "rollback" {
				writeSource(false)
				checkSource()
				f.writeScript(0, engine(true))
				if r := f.publish(); r.Status != StatusActive {
					t.Fatalf("rollback target: %+v", r)
				}
			}
			writeSource(true)
			checkSource()
			f.writeScript(0, engine(false))
			live := f.publish()
			if live.Status != StatusActive {
				t.Fatalf("initial release: %+v", live)
			}
			f.resetCalls()
			writeSource(false)
			f.writeScript(0, engine(true))
			const code = "routing_corridors_lost"
			if via == "nightly" {
				res := f.refresh(today)
				if len(res) != 1 || res[0].Outcome != RefreshPublishFailed || res[0].Detail != code || !anyContains(f.alertMessages(t), code) {
					t.Fatalf("nightly refresh: %+v", res)
				}
			} else {
				if via == "publish" {
					f.editor.unpublished[id] = true
					f.editor.buildFn = func(context.Context, string) (string, error) { return f.source, nil }
					f.m.ApproveCoveredRequests = func(context.Context, *auth.User, *Release) error {
						t.Fatal("blocked release approved a pending request")
						return nil
					}
				}
				panel := panelFor(f, &auth.User{ID: "admin", CityID: f.city, Role: auth.RoleAdmin})
				status, body := do(t, panel, http.MethodPost, "/admin/v1/"+via)
				var result PanelResult
				if status != http.StatusOK || json.Unmarshal([]byte(body), &result) != nil || result.Status != StatusFailed ||
					result.Error == nil || *result.Error != code || result.Impact == nil || result.Impact.LostCorridors != 1 {
					t.Fatalf("panel: %d %s", status, body)
				}
				if via == "publish" && !f.editor.unpublished[id] {
					t.Fatal("blocked release cleared the pending draft")
				}
			}
			failed, err := f.m.releases(f.ctx, "SELECT "+releaseColumns+" FROM publishing.releases WHERE city_id=$1 AND status='failed'", f.city)
			want := RoutingImpact{SampledCorridors: 2, LostCorridors: 1}
			if err != nil || len(failed) != 1 || failed[0].Error != code || failed[0].Impact == nil || *failed[0].Impact != want {
				t.Fatalf("failed release did not retain impact: %+v, %v", failed, err)
			}
			if f.cityEngine() != live.EngineURL || f.releaseStatus(live.ID) != StatusActive ||
				!slices.Equal(f.callLog(), []string{"import", "start", "stop " + failed[0].EngineName}) {
				t.Fatalf("expected only candidate to be retired: %v", f.callLog())
			}
			if _, err := os.Stat(f.m.FeedFile(live.ID, 0, live.Feeds[0].Sha256)); err != nil {
				t.Fatalf("live feed lost: %v", err)
			}
		})
	}
}
