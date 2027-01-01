package cities

import (
	"testing"
	"time"
)

func TestModes(t *testing.T) {
	if m, ok := ParseModes("bus, SUBWAY,bus"); !ok || len(m) != 2 || m[1] != Subway {
		t.Fatalf("ParseModes = %v %v", m, ok)
	}
	for _, bad := range []string{"", "1", "bus,plane"} {
		if _, ok := ParseModes(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
	for typ, want := range map[int]Mode{0: Tram, 1: Subway, 2: Rail, 3: Bus, 4: Ferry, 5: Funicular, 6: AerialLift, 7: Funicular, 11: Bus, 12: Other, 109: Rail, 405: Other, 715: "", 1100: ""} {
		if got, _ := FromRouteType(typ); got != want {
			t.Errorf("FromRouteType(%d) = %q, want %q", typ, got, want)
		}
	}
}

func TestMOTISTransitModes(t *testing.T) {
	for input, want := range map[string]Mode{
		"BUS": Bus, "COACH": Bus, "METRO": Subway, "TRAM": Tram, "RAIL": Rail,
		"REGIONAL_RAIL": Rail, "FERRY": Ferry, "CABLE_CAR": Funicular, "AREAL_LIFT": AerialLift,
		"OTHER": Other, "": "", "WALK": "", "CAR": "", "BIKE": "", "TAXI": "", "UNKNOWN": "",
	} {
		if got, ok := FromMOTIS(input); got != want || ok != (want != "") {
			t.Errorf("FromMOTIS(%q) = %q, %t, want %q", input, got, ok, want)
		}
	}
}

func TestHost(t *testing.T) {
	if h, ok := NormalHost(" Harita.Example.ORG "); !ok || h != "harita.example.org" {
		t.Fatalf("NormalHost = %q %v", h, ok)
	}
	for _, bad := range []string{"localhost", "a b.org", "http://x.org", "x.org/", "-x.org", "1.2.3.4"} {
		if _, ok := NormalHost(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestRateLimitSlides(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	g := NewGatekeeper(nil, nil)
	g.now = func() time.Time { return now }
	c := &City{ID: "a", RequestsPerMinute: 2}
	other := &City{ID: "b", RequestsPerMinute: 2}

	if _, ok := g.allow(c); !ok {
		t.Fatal("first refused")
	}
	now = now.Add(30 * time.Second)
	if _, ok := g.allow(c); !ok {
		t.Fatal("second refused")
	}
	if wait, ok := g.allow(c); ok || wait <= 0 || wait > 10*time.Second {
		t.Fatalf("third: ok=%v wait=%v", ok, wait)
	}
	if _, ok := g.allow(other); !ok {
		t.Fatal("another city was limited")
	}
	// The first request leaves the window a minute after it was made.
	now = now.Add(31 * time.Second)
	if _, ok := g.allow(c); !ok {
		t.Fatal("refused after the first left the window")
	}
	c.RequestsPerMinute = 3
	if _, ok := g.allow(c); !ok {
		t.Fatal("raised limit not applied")
	}
}
