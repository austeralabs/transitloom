package feeds

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// MaxRealtimeURLLength is the longest live-data address that may be stored.
const MaxRealtimeURLLength = 2000

// shortcut: a name can change its addresses after the check; PublicOnlyDialer covers connections, not the stored text.

// IsAcceptableRealtimeURL reports whether an address may be stored: an http(s) address with a public host, no
// spaces, control characters, quotes or user details.
func IsAcceptableRealtimeURL(raw string) bool {
	if len(raw) > MaxRealtimeURLLength || strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r) || r == '"'
	}) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return false
	}

	host := strings.ToLower(u.Hostname())
	if addr, err := netip.ParseAddr(host); err == nil {
		return !nonPublic(addr)
	}
	return strings.Contains(host, ".") && host != "localhost" && !strings.HasSuffix(host, ".localhost")
}

// ResolvesToNonPublic reports whether the address's host resolves to a private, loopback, link-local or similar
// address. A host that does not resolve counts as public: the reachability check reports it.
func ResolvesToNonPublic(ctx context.Context, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if nonPublic(a) {
			return true
		}
	}
	return false
}

// PublicOnlyDialer connects only to public addresses. Control sees each address the connection is about to use,
// so it also covers redirects and names whose addresses changed after they were checked.
var PublicOnlyDialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: refuseNonPublic}

func refuseNonPublic(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if nonPublic(ap.Addr()) {
		return fmt.Errorf("%s is not a public address", ap.Addr())
	}
	return nil
}

// nonPublicPrefixes are the ranges the Internet reserves that the prefix checks in nonPublic do not cover.
var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("::/96"),         // deprecated IPv4-compatible form, which no public address uses
	netip.MustParsePrefix("fec0::/10"),     // deprecated site-local
}

func nonPublic(a netip.Addr) bool {
	a = a.Unmap()
	if a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() || a.IsPrivate() || a.IsLinkLocalUnicast() {
		return true
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

var probeClient = &http.Client{Transport: &http.Transport{DialContext: PublicOnlyDialer.DialContext}}

// ProbeRealtime tells the panel whether a live-data address answers, and whether what it sends looks like GTFS-RT:
// a FeedMessage starts with its header field, tag byte 0x0A.
func (m *Module) ProbeRealtime(ctx context.Context, url string) (reachable, realtime bool) {
	return probe(ctx, probeClient, url)
}

func probe(ctx context.Context, client *http.Client, url string) (reachable, realtime bool) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return false, false
	}
	first := make([]byte, 1)
	n, _ := io.ReadFull(resp.Body, first)
	return true, n == 1 && first[0] == 0x0A
}
