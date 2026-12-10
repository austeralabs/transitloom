package feeds

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/transitloom/transitloom/internal/platform/ids"
)

func TestFeedsByCityAndRealtimeAddress(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, "")
	city, other := ids.New(), ids.New()

	bus := createFeed(t, m, city, "  bus ")
	if bus.Name != "bus" || bus.RealtimeURL != nil || bus.CorrectionsDroppedAt != nil {
		t.Fatalf("created %+v", bus)
	}
	if _, err := m.Create(ctx, city, "bus"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("same name in the city: %v", err)
	}
	if _, err := m.Create(ctx, city, " "); !errors.Is(err, ErrNameRequired) {
		t.Fatalf("blank name: %v", err)
	}
	createFeed(t, m, other, "bus")

	if got, err := m.ByName(ctx, city, "bus"); err != nil || got.ID != bus.ID {
		t.Fatalf("by name %+v %v", got, err)
	}
	if list, err := m.ByCity(ctx, city); err != nil || len(list) != 1 {
		t.Fatalf("by city %d %v", len(list), err)
	}
	if _, err := m.ByID(ctx, ids.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown feed: %v", err)
	}
	if _, err := m.ByID(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}

	url := "http://203.0.113.7/trip-updates.pb"
	if err := m.SetRealtimeURL(ctx, bus.ID, &url); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ByID(ctx, bus.ID); got.RealtimeURL == nil || *got.RealtimeURL != url {
		t.Fatalf("realtime url %v", got.RealtimeURL)
	}
	private := "http://10.0.0.5/trip-updates.pb"
	if err := m.SetRealtimeURL(ctx, bus.ID, &private); !errors.Is(err, ErrRealtimeURL) {
		t.Fatalf("private address: %v", err)
	}
	if err := m.SetRealtimeURL(ctx, bus.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ByID(ctx, bus.ID); got.RealtimeURL != nil {
		t.Fatal("cleared address still set")
	}

	if err := m.MarkCorrectionsDropped(ctx, bus.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ByID(ctx, bus.ID); got.CorrectionsDroppedAt == nil {
		t.Fatal("corrections not marked as dropped")
	}

	if err := m.Delete(ctx, bus.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ByID(ctx, bus.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted feed: %v", err)
	}
}

func TestVehicleKeys(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, "")
	feed := createFeed(t, m, ids.New(), "bus")

	if has, err := m.HasVehicleKey(ctx, feed.ID); err != nil || has {
		t.Fatalf("new feed has a key: %v %v", has, err)
	}
	first, err := m.CreateVehicleKey(ctx, feed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len("tl_")+43 || first[:3] != "tl_" {
		t.Fatalf("key shape %q", first)
	}
	if has, _ := m.HasVehicleKey(ctx, feed.ID); !has {
		t.Fatal("key not recorded")
	}
	if got, err := m.FeedForVehicleKey(ctx, feed.ID, first); err != nil || got.ID != feed.ID {
		t.Fatalf("right key: %+v %v", got, err)
	}
	if _, err := m.FeedForVehicleKey(ctx, feed.ID, "tl_wrong"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong key: %v", err)
	}

	second, err := m.CreateVehicleKey(ctx, feed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.FeedForVehicleKey(ctx, feed.ID, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replaced key still works: %v", err)
	}
	if _, err := m.FeedForVehicleKey(ctx, feed.ID, second); err != nil {
		t.Fatalf("new key: %v", err)
	}
	if _, err := m.CreateVehicleKey(ctx, ids.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown feed: %v", err)
	}
}

func TestServiceAlerts(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, "")
	city := ids.New()
	feed := createFeed(t, m, city, "bus")
	now := time.Now()
	past := now.Add(-time.Hour)

	open, err := m.AddAlert(ctx, Alert{CityID: city, FeedID: feed.ID, Title: " Detour ", Effect: " Detour ", Description: "  "})
	if err != nil {
		t.Fatal(err)
	}
	if open.Title != "Detour" || open.Effect != "detour" || open.Description != "" || open.EndsAt != nil {
		t.Fatalf("added %+v", open)
	}
	ends := now.Add(time.Hour)
	ended, err := m.AddAlert(ctx, Alert{CityID: city, FeedID: feed.ID, Title: "Works", Effect: "delays", RouteID: "r1", EndsAt: &ends})
	if err != nil {
		t.Fatal(err)
	}

	for _, bad := range []Alert{
		{Title: " ", Effect: "delays"},
		{Title: "Works", Effect: "closed"},
		{Title: "Works", Effect: "delays", EndsAt: &past},
	} {
		bad.CityID, bad.FeedID = city, feed.ID
		if _, err := m.AddAlert(ctx, bad); !errors.Is(err, ErrInvalidAlert) {
			t.Errorf("%+v accepted: %v", bad, err)
		}
	}
	if _, err := m.AddAlert(ctx, Alert{CityID: city, FeedID: ids.New(), Title: "Works", Effect: "delays"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown feed: %v", err)
	}

	if active, err := m.ActiveAlerts(ctx, feed.ID, now); err != nil || len(active) != 2 {
		t.Fatalf("active now: %d %v", len(active), err)
	}
	if active, err := m.ActiveAlerts(ctx, feed.ID, now.Add(2*time.Hour)); err != nil || len(active) != 1 || active[0].ID != open.ID {
		t.Fatalf("active later: %+v %v", active, err)
	}
	if active, err := m.ActiveAlertsForCity(ctx, city, now); err != nil || len(active) != 2 {
		t.Fatalf("city active: %d %v", len(active), err)
	}

	if err := m.RemoveAlert(ctx, ids.New(), ended.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another city removed it: %v", err)
	}
	if err := m.RemoveAlert(ctx, city, ended.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveAlert(ctx, city, ended.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed twice: %v", err)
	}
}

func TestRealtimeURLCheckedAgainstResolvedAddresses(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, "")
	feed := createFeed(t, m, ids.New(), "bus")
	for _, u := range []string{"http://127.0.0.1/trips.pb", "http://[::1]/trips.pb"} {
		if err := m.SetRealtimeURL(ctx, feed.ID, &u); !errors.Is(err, ErrRealtimeURL) {
			t.Errorf("%s stored: %v", u, err)
		}
	}
}

func TestPublicOnlyDialerRefusesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	conn, err := PublicOnlyDialer.DialContext(context.Background(), "tcp", srv.Listener.Addr().String())
	if err == nil {
		conn.Close()
		t.Fatal("connected to a loopback address")
	}
}

func TestNames(t *testing.T) {
	ctx := context.Background()
	m := newModule(t, "")
	city := ids.New()
	b, _ := m.Create(ctx, city, "Bus")
	f, _ := m.Create(ctx, city, "Ferry")
	got, err := m.Names(ctx, []string{f.ID, ids.New(), b.ID})
	if err != nil || strings.Join(got, ",") != "Bus,Ferry" {
		t.Fatalf("Names = %v %v", got, err)
	}
	if got, err := m.Names(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("no ids: %v %v", got, err)
	}
}
