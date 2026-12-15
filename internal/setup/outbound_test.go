package setup

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/austeralabs/transitloom/internal/platform/config"
)

func TestOutboundGoesThroughTheProxyAndOtherwiseOnlyToPublicAddresses(t *testing.T) {
	// The proxy settings are read once per process, so this runs in one of its own.
	if os.Getenv("OUTBOUND_TEST_CHILD") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), "OUTBOUND_TEST_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "maps.example" {
			t.Errorf("asked for %q", r.Host)
		}
	}))
	defer srv.Close()
	t.Setenv("HTTP_PROXY", srv.URL)
	t.Setenv("NO_PROXY", "")
	client := New(config.Config{}, nil, nil).HTTP

	resp, err := client.Get("http://maps.example/map.osm.pbf")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	// A loopback address never goes through a proxy.
	if resp, err := client.Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Fatal("connected to a loopback address")
	}
}
