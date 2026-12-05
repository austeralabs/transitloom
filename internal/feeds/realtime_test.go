package feeds

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestPublicAddressesAreAccepted(t *testing.T) {
	for _, u := range []string{
		"https://example.com/trip-updates.pb",
		"http://feeds.example.org:8080/rt?key=abc",
		"https://203.0.113.7/trip-updates.pb",
		"https://[2001:db8::1]/trip-updates.pb",
	} {
		if !IsAcceptableRealtimeURL(u) {
			t.Errorf("%s refused", u)
		}
	}
}

func TestAddressOfMaximumLengthIsAcceptedAndOneLongerIsNot(t *testing.T) {
	prefix := "https://example.com/"
	if !IsAcceptableRealtimeURL(prefix + strings.Repeat("a", MaxRealtimeURLLength-len(prefix))) {
		t.Fatal("maximum length refused")
	}
	if IsAcceptableRealtimeURL(prefix + strings.Repeat("a", MaxRealtimeURLLength-len(prefix)+1)) {
		t.Fatal("one character too long accepted")
	}
}

func TestAddressesThatCannotBeStoredAreRejected(t *testing.T) {
	for _, u := range []string{
		"ftp://example.com/trip-updates.pb",
		"example.com/trip-updates.pb",
		"/trip-updates.pb",
		"https://user:secret@example.com/trip-updates.pb",
		"https://example.com/a b",
		"https://example.com/a\tb",
		"https://example.com/a\"b",
		"https://live.example.com/trips\n  evil: 1",
		"https://localhost/trip-updates.pb",
		"https://api.localhost/trip-updates.pb",
		"https://intranet/trip-updates.pb",
		"https://127.0.0.1/trip-updates.pb",
		"https://127.1.2.3/trip-updates.pb",
		"https://10.1.2.3/trip-updates.pb",
		"https://172.16.0.1/trip-updates.pb",
		"https://172.31.255.255/trip-updates.pb",
		"https://192.168.1.1/trip-updates.pb",
		"https://169.254.169.254/latest",
		"https://100.64.0.1/trip-updates.pb",
		"https://0.0.0.0/trip-updates.pb",
		"https://2130706433/trip-updates.pb",
		"https://[::1]/trip-updates.pb",
		"https://[::]/trip-updates.pb",
		"https://[fe80::1]/trip-updates.pb",
		"https://[fd00::1]/trip-updates.pb",
		"https://[fc00::1]/trip-updates.pb",
		"https://[::ffff:127.0.0.1]/trip-updates.pb",
		"https://[::ffff:10.0.0.1]/trip-updates.pb",
		"https://[::ffff:7f00:1]/trip-updates.pb",
		"https://[::127.0.0.1]/trip-updates.pb",
	} {
		if IsAcceptableRealtimeURL(u) {
			t.Errorf("%q accepted", u)
		}
	}
}

func TestNonPublicAddresses(t *testing.T) {
	for addr, want := range map[string]bool{
		"10.1.2.3":           true,
		"::ffff:192.168.1.1": true,
		"169.254.169.254":    true,
		"100.100.1.1":        true,
		"224.0.0.1":          true,
		"8.8.8.8":            false,
		"2606:4700::1111":    false,
	} {
		if got := nonPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("nonPublic(%s) = %v", addr, got)
		}
	}
}

func TestResolvedAddressesAreJudged(t *testing.T) {
	ctx := context.Background()
	if !ResolvesToNonPublic(ctx, "https://127.0.0.1/trips.pb") {
		t.Error("loopback literal counted as public")
	}
	if ResolvesToNonPublic(ctx, "https://203.0.113.7/trips.pb") {
		t.Error("public literal counted as non-public")
	}
}

func TestProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rt":
			w.Write([]byte{0x0A, 0x02})
		case "/html":
			w.Write([]byte("<html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for path, want := range map[string][2]bool{"/rt": {true, true}, "/html": {true, false}, "/missing": {false, false}} {
		reachable, realtime := probe(t.Context(), srv.Client(), srv.URL+path)
		if reachable != want[0] || realtime != want[1] {
			t.Errorf("%s: got %v %v, want %v", path, reachable, realtime, want)
		}
	}
	// The panel's probe refuses private addresses, the test server's included.
	m := &Module{}
	if reachable, _ := m.ProbeRealtime(t.Context(), srv.URL+"/rt"); reachable {
		t.Error("probe reached a loopback address")
	}
}
