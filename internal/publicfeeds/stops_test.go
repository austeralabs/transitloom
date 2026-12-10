package publicfeeds

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/feeds"
	"github.com/transitloom/transitloom/internal/platform/ids"
	"github.com/transitloom/transitloom/internal/realtime"
	"github.com/transitloom/transitloom/internal/routing"
)

func TestStopIsFoundByCodeOrSignNumberAndPanelIDIsNoCode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "1-abc.zip")
	writeZip(t, path, map[string]string{"stops.txt": "stop_id,stop_code,stop_name,stop_lat,stop_lon\n10368,T-9,Yenişehir,38.42,27.16\ntl-abc,,Panel,38.43,27.17\n"})
	city := &cities.City{ID: ids.New()}
	m := New(nil, &fakeFeeds{}, fakeReleases{city.ID: {{Name: "Bus", ActiveFeed: ActiveFeed{Index: 1, Path: path}}}}, realtime.NewStore(time.Now))
	ctx := context.Background()
	engine := "http://engine.test/"

	want := func(stops []routing.CodedStop, code, sign, id string) {
		t.Helper()
		if len(stops) != 1 || stops[0].Code != code || stops[0].Sign != sign || stops[0].EngineID != id {
			t.Fatalf("got %+v, want code %q sign %q id %q", stops, code, sign, id)
		}
	}
	for _, text := range []string{"10368", "t-9", "T-9"} {
		stops, err := m.StopCodes().Find(ctx, city.ID, engine, text)
		if err != nil {
			t.Fatal(err)
		}
		want(stops, "10368", "T-9", "feed1_10368")
		if stops[0].Name != "Yenişehir" {
			t.Errorf("name %q", stops[0].Name)
		}
	}
	panel, err := m.StopCodes().Find(ctx, city.ID, engine, "tl-abc")
	if err != nil {
		t.Fatal(err)
	}
	// A panel stop has no code or sign, so it is not indexed; the engine's name search finds it instead.
	if err != nil || len(panel) != 0 {
		t.Errorf("panel id: %v %v", panel, err)
	}
	none, err := m.StopCodes().Find(ctx, city.ID, engine, "nothing")
	if err != nil || len(none) != 0 {
		t.Errorf("unknown text: %v %v", none, err)
	}
}

func TestServiceAlertsAreMappedToTheReleasePositionAndOnlyForReleasedFeeds(t *testing.T) {
	city := &cities.City{ID: ids.New()}
	bus := &feeds.Feed{ID: ids.New(), CityID: city.ID, Name: "Bus"}
	ferry := &feeds.Feed{ID: ids.New(), CityID: city.ID, Name: "Ferry"}
	fs := &fakeFeeds{
		list: []*feeds.Feed{bus, ferry},
		alerts: map[string][]feeds.Alert{
			bus.ID:   {{ID: ids.New(), FeedID: bus.ID, Title: "Hat", Effect: "delays", RouteID: "R1", StopID: "S1"}, {ID: ids.New(), FeedID: bus.ID, Title: "Konak", Effect: "detour"}},
			ferry.ID: {{ID: ids.New(), FeedID: ferry.ID, Title: "Feribot", Effect: "delays"}},
		},
	}
	releases := fakeReleases{city.ID: {{Name: "Bus", ActiveFeed: ActiveFeed{Index: 1}}}}
	m := New(nil, fs, releases, realtime.NewStore(time.Now))

	got, err := m.Alerts().ForCity(context.Background(), city.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v, want the two bus alerts", got)
	}
	if got[0].FeedPrefix != "feed1_" || got[0].RouteID != "feed1_R1" || got[0].StopID != "feed1_S1" || got[0].Title != "Hat" {
		t.Errorf("first alert %+v", got[0])
	}
	if got[1].RouteID != "" || got[1].StopID != "" || got[1].Title != "Konak" {
		t.Errorf("whole-feed alert %+v", got[1])
	}
}
