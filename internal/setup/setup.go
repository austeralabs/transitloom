// Package setup is the first-run wizard of a self-hosted install: it creates the city, its administrator and
// its map, then closes for good. It is open only with the setup token and until the wizard is finished.
package setup

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/process"
)

// Accounts is what the wizard needs from the accounts module.
type Accounts interface {
	AnyUsers(ctx context.Context, cityID string) (bool, error)
	CreateUserWithPassword(ctx context.Context, cityID, email, password string) error // admin role
}

const (
	tokenHeader          = "X-Setup-Token"
	cityFile             = "setup-city.json"
	finishedMarker       = "setup-finished"
	placeholderEngineURL = "http://engine-not-published.invalid"
	defaultIndexURL      = "https://download.geofabrik.de/index-v1.json"
	defaultSearchURL     = "https://nominatim.openstreetmap.org/search"
	defaultOsmium        = "osmium"
	userAgent            = "Transitloom/1.0"
	maxText              = 200
	maxEmail             = 254
	minPassword          = 12
	extractTimeout       = 30 * time.Minute
	searchTimeout        = 15 * time.Second
)

// packageModes are the modes a self-hosted city is created with: every mode but Other.
var packageModes = []cities.Mode{cities.Bus, cities.Subway, cities.Tram, cities.Rail, cities.Ferry, cities.Funicular, cities.AerialLift}

type mapState string

const (
	stateMissing     mapState = "missing"
	stateDownloading mapState = "downloading"
	stateExtracting  mapState = "extracting"
	stateReady       mapState = "ready"
	stateFailed      mapState = "failed"
)

type mapStatus struct {
	State           mapState `json:"state"`
	DownloadedBytes int64    `json:"downloadedBytes"`
	TotalBytes      *int64   `json:"totalBytes"`
	Error           *string  `json:"error"`
}

type setupStatus struct {
	CityCreated    bool      `json:"cityCreated"`
	AccountCreated bool      `json:"accountCreated"`
	Map            mapStatus `json:"map"`
}

type place struct {
	Name      string  `json:"name"`
	Label     string  `json:"label"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// cityLocation is what the city file holds.
type cityLocation struct {
	Latitude  float64
	Longitude float64
}

// mapFailure is a problem to show the person as it is.
type mapFailure struct{ msg string }

func (f mapFailure) Error() string { return f.msg }

// Module serves the wizard and prepares the city's map. HTTP fetches the map, the region index and the place
// search; the other fields are where those and the osmium command are, so tests can point them elsewhere.
type Module struct {
	cfg      config.Config
	cities   *cities.Store
	accounts Accounts

	HTTP       *http.Client
	IndexURL   string
	SearchURL  string
	OsmiumPath string

	mu       sync.Mutex
	progress mapStatus
}

func New(cfg config.Config, cities *cities.Store, accounts Accounts) *Module {
	return &Module{
		cfg:        cfg,
		cities:     cities,
		accounts:   accounts,
		HTTP:       &http.Client{Timeout: 2 * time.Hour, Transport: outbound{&http.Transport{DialContext: feeds.PublicOnlyDialer.DialContext}}},
		IndexURL:   defaultIndexURL,
		SearchURL:  defaultSearchURL,
		OsmiumPath: defaultOsmium,
		progress:   mapStatus{State: stateMissing},
	}
}

// outbound connects only to public addresses. Behind a proxy set in the environment the proxy makes the connection,
// and is itself often on a private address, so those requests take the standard transport.
type outbound struct{ direct *http.Transport }

func (o outbound) RoundTrip(r *http.Request) (*http.Response, error) {
	if proxy, err := http.ProxyFromEnvironment(r); proxy != nil || err != nil {
		return http.DefaultTransport.RoundTrip(r)
	}
	return o.direct.RoundTrip(r)
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.Handle("GET /setup/v1/status", m.guard(m.status))
	mux.Handle("GET /setup/v1/places", m.guard(m.places))
	mux.Handle("POST /setup/v1/city", m.guard(m.createCity))
	mux.Handle("POST /setup/v1/map", m.guard(m.prepareMap))
	mux.Handle("POST /setup/v1/account", m.guard(m.createAccount))
	mux.Handle("POST /setup/v1/finish", m.guard(m.finish))
}

// guard answers 404 when the wizard is not configured or finished, 401 without the right token.
func (m *Module) guard(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.cfg.SetupToken == "" || m.finished() {
			httpx.NotFound(w)
			return
		}
		// Hashed first, so that the comparison takes the same time whatever the length of the guess.
		given := sha256.Sum256([]byte(r.Header.Get(tokenHeader)))
		want := sha256.Sum256([]byte(m.cfg.SetupToken))
		if subtle.ConstantTimeCompare(given[:], want[:]) != 1 {
			httpx.Unauthorized(w)
			return
		}
		next(w, r)
	})
}

func (m *Module) finished() bool {
	_, err := os.Stat(filepath.Join(m.cfg.MapsDir(), finishedMarker))
	return err == nil
}

func (m *Module) dir() (string, error) {
	d := m.cfg.MapsDir()
	return d, os.MkdirAll(d, 0o755)
}

func (m *Module) status(w http.ResponseWriter, r *http.Request) {
	c, err := m.firstCity(r.Context())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	accountCreated := false
	if c != nil {
		if accountCreated, err = m.accounts.AnyUsers(r.Context(), c.ID); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	httpx.OK(w, setupStatus{CityCreated: c != nil, AccountCreated: accountCreated, Map: m.mapOf(c)})
}

// places finds settlements by name in one country, using one search per request as the public service asks.
func (m *Module) places(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	country := r.URL.Query().Get("country")
	if !validLength(q, 2) || len(country) != 2 || !isLetters(country) {
		httpx.BadRequest(w, "A country and a city name of at least two letters are required.")
		return
	}

	query := url.Values{}
	query.Set("format", "jsonv2")
	query.Set("limit", "8")
	query.Set("featureType", "settlement")
	query.Set("countrycodes", strings.ToLower(country))
	query.Set("q", q)

	lang := strings.Split(r.Header.Get("Accept-Language"), ",")[0]
	if lang == "" {
		lang = "en"
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()
	resp, err := m.get(ctx, m.SearchURL+"?"+query.Encode(), lang)
	if err != nil {
		m.searchFailed(w, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		m.searchFailed(w, fmt.Errorf("HTTP %d", resp.StatusCode))
		return
	}
	var found []struct {
		Name        string  `json:"name"`
		DisplayName *string `json:"display_name"`
		Lat         string  `json:"lat"`
		Lon         string  `json:"lon"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&found); err != nil {
		m.searchFailed(w, err)
		return
	}
	out := []place{}
	for _, p := range found {
		lat, errLat := strconv.ParseFloat(p.Lat, 64)
		lon, errLon := strconv.ParseFloat(p.Lon, 64)
		if p.Name == "" || errLat != nil || errLon != nil {
			continue
		}
		label := p.Name
		if p.DisplayName != nil {
			label = *p.DisplayName
		}
		out = append(out, place{Name: p.Name, Label: label, Latitude: lat, Longitude: lon})
	}
	httpx.OK(w, out)
}

func (m *Module) searchFailed(w http.ResponseWriter, err error) {
	slog.Warn("the city search failed", "err", redact(err))
	httpx.Error(w, http.StatusBadGateway, "City search is not answering. Try again or enter the location by hand.")
}

func (m *Module) createCity(w http.ResponseWriter, r *http.Request) {
	var in struct {
		City      string   `json:"city"`
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
		MapURL    string   `json:"mapUrl"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.City)
	mapURL := strings.TrimSpace(in.MapURL)
	if !validLength(name, 1) || in.Latitude == nil || math.Abs(*in.Latitude) > 90 || in.Longitude == nil || math.Abs(*in.Longitude) > 180 || (mapURL != "" && !isMapURL(mapURL)) {
		httpx.BadRequest(w, "A city name, a location and, if given, a map address starting with https are required.")
		return
	}
	if m.cfg.SiteHost != "" {
		if _, ok := cities.NormalHost(m.cfg.SiteHost); !ok {
			httpx.Error(w, http.StatusInternalServerError, "TRANSITLOOM_SITE_HOST must be the host name the panel is served on.")
			return
		}
	}

	ctx := r.Context()
	n, err := m.cities.Count(ctx)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if n > 0 {
		httpx.Error(w, http.StatusConflict, "The city was already created in this install.")
		return
	}
	if err := m.writeCity(cityLocation{Latitude: *in.Latitude, Longitude: *in.Longitude}); err != nil {
		httpx.Internal(w, r, err)
		return
	}

	// The API key is not returned: the wizard does not hand it out, and the key can be rotated from the panel.
	c, _, err := m.cities.Create(ctx, name, placeholderEngineURL, packageModes)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if m.cfg.SiteHost != "" {
		if err := m.cities.SetHost(ctx, c.ID, m.cfg.SiteHost); err != nil {
			// Undone by hand: otherwise a retry would be refused for good.
			if derr := m.cities.Delete(ctx, c.ID); derr != nil {
				slog.Error("could not remove a city whose host failed", "err", derr)
			}
			httpx.Internal(w, r, err)
			return
		}
	}

	m.start(c.ID, *in.Latitude, *in.Longitude, mapURL)
	httpx.NoContent(w)
}

func (m *Module) createAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !isEmail(email) || utf8.RuneCountInString(in.Password) < minPassword {
		httpx.BadRequest(w, "A valid email and a password of at least 12 characters are required.")
		return
	}

	ctx := r.Context()
	c, err := m.firstCity(ctx)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if c == nil {
		httpx.Error(w, http.StatusConflict, "Create the city first.")
		return
	}
	// Only the first account: the setup link must not be a way to add administrators later.
	hasUsers, err := m.accounts.AnyUsers(ctx, c.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if hasUsers {
		httpx.Error(w, http.StatusConflict, "The administrator account already exists.")
		return
	}
	if err := m.accounts.CreateUserWithPassword(ctx, c.ID, email, in.Password); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (m *Module) prepareMap(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MapURL string `json:"mapUrl"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	mapURL := strings.TrimSpace(in.MapURL)
	if mapURL != "" && !isMapURL(mapURL) {
		httpx.BadRequest(w, "The map address must be a valid address starting with https.")
		return
	}

	c, err := m.firstCity(r.Context())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	loc, err := m.readCity()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	state := m.mapOf(c).State
	if c == nil || loc == nil || (state != stateMissing && state != stateFailed) {
		httpx.Error(w, http.StatusConflict, "The map cannot be prepared again now: it is ready or being prepared.")
		return
	}
	if !m.start(c.ID, loc.Latitude, loc.Longitude, mapURL) {
		httpx.Error(w, http.StatusConflict, "The map is already being prepared.")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (m *Module) finish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := m.firstCity(ctx)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// Closing the wizard earlier would leave an install nobody can sign in to or finish.
	hasUsers := false
	if c != nil {
		if hasUsers, err = m.accounts.AnyUsers(ctx, c.ID); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	if c == nil || !hasUsers || m.mapOf(c).State != stateReady {
		httpx.Error(w, http.StatusConflict, "The account and the map must be ready before the setup can finish.")
		return
	}
	dir, err := m.dir()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, finishedMarker), nil, 0o644); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (m *Module) firstCity(ctx context.Context) (*cities.City, error) {
	list, err := m.cities.List(ctx)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// mapOf reports a city's map: a saved map counts as ready even after a restart has lost the job's state.
func (m *Module) mapOf(c *cities.City) mapStatus {
	if c != nil && c.MapPath != "" {
		return mapStatus{State: stateReady}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.progress
}

func (m *Module) set(s mapStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.progress = s
}

// start begins the map job unless one is running. The job outlives the request that started it.
func (m *Module) start(cityID string, latitude, longitude float64, mapURL string) bool {
	m.mu.Lock()
	if s := m.progress.State; s == stateDownloading || s == stateExtracting {
		m.mu.Unlock()
		return false
	}
	m.progress = mapStatus{State: stateDownloading}
	m.mu.Unlock()
	go m.run(cityID, latitude, longitude, mapURL)
	return true
}

func (m *Module) run(cityID string, latitude, longitude float64, mapURL string) {
	source := filepath.Join(m.cfg.MapsDir(), "source.osm.pbf")
	defer os.Remove(source)
	err := m.prepare(context.Background(), source, cityID, latitude, longitude, mapURL)
	if err == nil {
		return
	}
	msg := "The map could not be prepared. Try again."
	var fail mapFailure
	if errors.As(err, &fail) {
		msg = fail.msg
	} else {
		slog.Error("preparing the city's map failed", "err", redact(err))
	}
	m.set(mapStatus{State: stateFailed, Error: &msg})
}

func (m *Module) prepare(ctx context.Context, source, cityID string, latitude, longitude float64, mapURL string) error {
	dir, err := m.dir()
	if err != nil {
		return err
	}
	if mapURL == "" {
		if mapURL, err = m.findRegion(ctx, latitude, longitude); err != nil {
			return err
		}
	}
	if err := m.download(ctx, mapURL, source); err != nil {
		return err
	}
	m.set(mapStatus{State: stateExtracting})

	output := filepath.Join(dir, cityID+".osm.pbf")
	res, err := process.Run(ctx, m.OsmiumPath, []string{"extract", "--bbox", boundingBox(latitude, longitude), "--overwrite", "-o", output, source}, extractTimeout)
	if err != nil {
		return fmt.Errorf("running osmium: %w", err)
	}
	if res.ExitCode != 0 || !exists(output) {
		slog.Error("osmium did not extract the map", "error", res.Error)
		return mapFailure{"The map could not be cut to the city."}
	}
	if err := m.cities.SetMapPath(ctx, cityID, output); err != nil {
		return err
	}
	m.set(mapStatus{State: stateReady})
	return nil
}

func (m *Module) findRegion(ctx context.Context, latitude, longitude float64) (string, error) {
	resp, err := m.get(ctx, m.IndexURL, "")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", mapFailure{fmt.Sprintf("The map regions could not be fetched (HTTP %d). Try again.", resp.StatusCode)}
	}
	var index regionIndex
	if err := json.NewDecoder(resp.Body).Decode(&index); err != nil {
		return "", err
	}
	if found := regionURL(index, latitude, longitude); found != "" {
		return found, nil
	}
	return "", mapFailure{"No map region was found for this location. Enter a map address under Advanced."}
}

func (m *Module) download(ctx context.Context, mapURL, dest string) error {
	resp, err := m.get(ctx, mapURL, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return mapFailure{fmt.Sprintf("The map could not be downloaded (HTTP %d). Check the address and try again.", resp.StatusCode)}
	}
	var total *int64
	if resp.ContentLength >= 0 {
		n := resp.ContentLength
		total = &n
	}
	m.set(mapStatus{State: stateDownloading, TotalBytes: total})
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.MultiWriter(f, &progress{m: m, total: total}), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// progress counts the bytes of a download into the module's state.
type progress struct {
	m     *Module
	total *int64
	done  int64
}

func (p *progress) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	p.m.set(mapStatus{State: stateDownloading, DownloadedBytes: p.done, TotalBytes: p.total})
	return len(b), nil
}

func (m *Module) get(ctx context.Context, target, acceptLanguage string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if acceptLanguage != "" {
		req.Header.Set("Accept-Language", acceptLanguage)
	}
	return m.HTTP.Do(req)
}

func (m *Module) readCity() (*cityLocation, error) {
	data, err := os.ReadFile(filepath.Join(m.cfg.MapsDir(), cityFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var loc cityLocation
	if err := json.Unmarshal(data, &loc); err != nil {
		return nil, err
	}
	return &loc, nil
}

func (m *Module) writeCity(loc cityLocation) error {
	dir, err := m.dir()
	if err != nil {
		return err
	}
	data, err := json.Marshal(loc)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, cityFile), data, 0o644)
}

// regionIndex is the part of the Geofabrik region index the map search reads.
type regionIndex struct {
	Features []struct {
		Properties struct {
			ID     string  `json:"id"`
			Parent *string `json:"parent"`
			URLs   struct {
				PBF *string `json:"pbf"`
			} `json:"urls"`
		} `json:"properties"`
		Geometry json.RawMessage `json:"geometry"`
	} `json:"features"`
}

// regionURL is the download of the most specific region holding the point, so Bavaria is fetched and not all of Germany.
func regionURL(index regionIndex, latitude, longitude float64) string {
	parents := map[string]string{}
	for _, f := range index.Features {
		if f.Properties.Parent != nil {
			parents[f.Properties.ID] = *f.Properties.Parent
		}
	}
	depth := func(id string) int {
		n := 0
		for p, ok := parents[id]; ok && n < 64; p, ok = parents[p] {
			n++
		}
		return n
	}

	best, bestDepth := "", -1
	for _, f := range index.Features {
		pbf := f.Properties.URLs.PBF
		if pbf == nil || !holds(f.Geometry, latitude, longitude) {
			continue
		}
		// Strictly deeper only: on a tie the first region in the index wins.
		if d := depth(f.Properties.ID); d > bestDepth {
			best, bestDepth = *pbf, d
		}
	}
	return best
}

// holds reports whether a GeoJSON polygon or multipolygon covers the point; holes are excluded.
func holds(geometry json.RawMessage, latitude, longitude float64) bool {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if json.Unmarshal(geometry, &g) != nil {
		return false
	}
	var polygons [][][][2]float64
	if g.Type == "Polygon" {
		var p [][][2]float64
		if json.Unmarshal(g.Coordinates, &p) != nil {
			return false
		}
		polygons = append(polygons, p)
	} else if json.Unmarshal(g.Coordinates, &polygons) != nil {
		return false
	}
	for _, rings := range polygons {
		if len(rings) == 0 || !ringHolds(rings[0], latitude, longitude) {
			continue
		}
		inHole := false
		for _, hole := range rings[1:] {
			inHole = inHole || ringHolds(hole, latitude, longitude)
		}
		if !inHole {
			return true
		}
	}
	return false
}

// ringHolds is the even-odd rule over a ring of [longitude, latitude] points.
func ringHolds(ring [][2]float64, latitude, longitude float64) bool {
	inside := false
	for i, j := 0, len(ring)-1; i < len(ring); i, j = i+1, i {
		xi, yi := ring[i][0], ring[i][1]
		xj, yj := ring[j][0], ring[j][1]
		if (yi > latitude) != (yj > latitude) && longitude < (xj-xi)*(latitude-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}

// boundingBox is the area osmium cuts out: about 50 km each way, widened in longitude for the latitude.
func boundingBox(latitude, longitude float64) string {
	dLat := 0.45
	dLon := 0.45 / math.Cos(latitude*math.Pi/180)
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return f(longitude-dLon) + "," + f(latitude-dLat) + "," + f(longitude+dLon) + "," + f(latitude+dLat)
}

// isMapURL accepts an https address whose text is a public host, as the live-data addresses are.
// The name is not resolved here: the connection itself is refused when it points at a private address.
func isMapURL(raw string) bool {
	if len(raw) < len("https://") || !strings.EqualFold(raw[:len("https://")], "https://") {
		return false
	}
	if len(raw) > 2000 || strings.ContainsAny(raw, "\"") {
		return false
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		return !nonPublic(ip)
	}
	return strings.Contains(host, ".") && host != "localhost" && !strings.HasSuffix(host, ".localhost")
}

func nonPublic(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		return v4[0] == 0
	}
	// The deprecated IPv4-compatible ::/96 and the site-local fec0::/10 are not public either.
	allZero := true
	for _, b := range ip[:12] {
		allZero = allZero && b == 0
	}
	return allZero || (ip[0] == 0xfe && ip[1]&0xc0 == 0xc0)
}

func isEmail(email string) bool {
	if len(email) > maxEmail {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return false
	}
	return strings.Contains(email[strings.LastIndex(email, "@")+1:], ".")
}

// validLength reports whether s has between min and maxText characters.
func validLength(s string, min int) bool {
	n := utf8.RuneCountInString(s)
	return n >= min && n <= maxText
}

func isLetters(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// redact drops the address a failed request was made for: map and search addresses can carry keys.
func redact(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
