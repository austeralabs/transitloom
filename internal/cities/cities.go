// Package cities owns the city: its API key, the modes it serves, its host and request limit, and what the
// running engine reported about itself. A self-hosted install has one city; more need a license.
package cities

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/platform/db"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Migrations() db.Migrations { return db.Migrations{Module: "cities", Files: db.Sub(migrations)} }

const DefaultRequestsPerMinute = 600

type City struct {
	ID                string
	Name              string
	EngineURL         string
	AllowedModes      []Mode
	RequestsPerMinute int
	// PublishedModes is nil until the first release reports what the engine has data for.
	PublishedModes    []Mode
	CarRoutes         []string
	ApproximateRoutes []string
	SiteHost          string
	MapPath           string
}

// Allows reports whether the city's modes include m.
func (c *City) Allows(m Mode) bool { return containsMode(c.AllowedModes, m) }

var (
	ErrNotFound  = errors.New("city not found")
	ErrNameTaken = errors.New("a city with this name already exists")
	ErrHostTaken = errors.New("this host is already used by another city")
	// ErrLicense means a second city was asked for without a license.
	ErrLicense = errors.New("a license is required for a second city")
)

// GenerateKey makes an API key: "tl_" and 32 random bytes in base64url.
func GenerateKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "tl_" + base64.RawURLEncoding.EncodeToString(b)
}

// HashKey is how keys are stored. Keys are 256-bit random, so a fast hash is enough.
func HashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// Store reads and writes cities. Licensed tells whether more than one city is allowed.
type Store struct {
	pool     *pgxpool.Pool
	Licensed func(context.Context) bool
}

func NewStore(pool *pgxpool.Pool, licensed func(context.Context) bool) *Store {
	return &Store{pool: pool, Licensed: licensed}
}

const columns = `id, name, engine_url, allowed_modes, requests_per_minute, published_modes, car_routes,
	approximate_routes, coalesce(site_host, ''), coalesce(map_path, '')`

func scan(row pgx.Row) (*City, error) {
	var c City
	var allowed, published []string
	err := row.Scan(&c.ID, &c.Name, &c.EngineURL, &allowed, &c.RequestsPerMinute, &published, &c.CarRoutes,
		&c.ApproximateRoutes, &c.SiteHost, &c.MapPath)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.AllowedModes = toModes(allowed)
	if published != nil {
		c.PublishedModes = toModes(published)
	}
	return &c, nil
}

func (s *Store) one(ctx context.Context, where string, arg any) (*City, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+columns+` FROM cities.cities WHERE `+where, arg))
}

func (s *Store) ByID(ctx context.Context, id string) (*City, error) {
	if !ids.Valid(id) {
		return nil, ErrNotFound
	}
	return s.one(ctx, `id = $1`, id)
}

func (s *Store) ByName(ctx context.Context, name string) (*City, error) {
	return s.one(ctx, `name = $1`, name)
}

func (s *Store) ByKeyHash(ctx context.Context, hash string) (*City, error) {
	return s.one(ctx, `api_key_hash = $1`, hash)
}

func (s *Store) ByHost(ctx context.Context, host string) (*City, error) {
	return s.one(ctx, `site_host = $1`, strings.ToLower(host))
}

func (s *Store) List(ctx context.Context) ([]*City, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM cities.cities ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*City
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) Count(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM cities.cities`).Scan(&n)
	return n, err
}

// Create adds a city and returns it with its API key; only the key's hash is stored, so it cannot be shown again.
func (s *Store) Create(ctx context.Context, name, engineURL string, modes []Mode) (*City, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", errors.New("a city name is required")
	}
	if err := checkEngineURL(engineURL); err != nil {
		return nil, "", err
	}
	if len(modes) == 0 {
		return nil, "", errors.New("a city needs at least one mode")
	}
	if n, err := s.Count(ctx); err != nil {
		return nil, "", err
	} else if n > 0 && (s.Licensed == nil || !s.Licensed(ctx)) {
		return nil, "", ErrLicense
	}
	key := GenerateKey()
	id := ids.New()
	_, err := s.pool.Exec(ctx, `INSERT INTO cities.cities (id, name, api_key_hash, engine_url, allowed_modes)
		VALUES ($1, $2, $3, $4, $5)`, id, name, HashKey(key), strings.TrimRight(engineURL, "/"), modeStrings(modes))
	if unique(err) {
		return nil, "", ErrNameTaken
	}
	if err != nil {
		return nil, "", err
	}
	c, err := s.ByID(ctx, id)
	return c, key, err
}

// Delete removes a city, used when its first admin could not be made so that setup can be tried again.
func (s *Store) Delete(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM cities.cities WHERE id = $1`, id)
	return err
}

// RotateKey replaces the API key; the old one stops working at once (within the key cache's lifetime).
func (s *Store) RotateKey(ctx context.Context, name string) (string, error) {
	key := GenerateKey()
	return key, s.update(ctx, `UPDATE cities.cities SET api_key_hash = $2 WHERE name = $1`, name, HashKey(key))
}

func (s *Store) SetModes(ctx context.Context, name string, modes []Mode) error {
	if len(modes) == 0 {
		return errors.New("a city needs at least one mode")
	}
	return s.update(ctx, `UPDATE cities.cities SET allowed_modes = $2 WHERE name = $1`, name, modeStrings(modes))
}

func (s *Store) SetLimit(ctx context.Context, name string, perMinute int) error {
	if perMinute <= 0 {
		return errors.New("the limit must be a positive number of requests per minute")
	}
	return s.update(ctx, `UPDATE cities.cities SET requests_per_minute = $2 WHERE name = $1`, name, perMinute)
}

var hostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// NormalHost lower-cases and checks a bare host name such as harita.example.org.
func NormalHost(host string) (string, bool) {
	h := strings.ToLower(strings.TrimSpace(host))
	return h, len(h) <= 253 && hostPattern.MatchString(h)
}

// SetHost binds the host the panel is served on; an empty host unbinds it.
func (s *Store) SetHost(ctx context.Context, id, host string) error {
	if strings.TrimSpace(host) == "" {
		return s.update(ctx, `UPDATE cities.cities SET site_host = NULL WHERE id = $1`, id)
	}
	h, ok := NormalHost(host)
	if !ok {
		return errors.New("the host must be a bare host name, such as harita.example.org")
	}
	err := s.update(ctx, `UPDATE cities.cities SET site_host = $2 WHERE id = $1`, id, h)
	if unique(err) {
		return ErrHostTaken
	}
	return err
}

func (s *Store) SetMapPath(ctx context.Context, id, path string) error {
	return s.update(ctx, `UPDATE cities.cities SET map_path = $2 WHERE id = $1`, id, path)
}

// SetEngine records the engine a publish switched the city to, and what that engine reported.
func (s *Store) SetEngine(ctx context.Context, id, engineURL string, published []Mode, carRoutes, approximateRoutes []string) error {
	return s.update(ctx, `UPDATE cities.cities SET engine_url = $2, published_modes = $3, car_routes = $4,
		approximate_routes = $5 WHERE id = $1`, id, strings.TrimRight(engineURL, "/"), modeStrings(published),
		nonNil(carRoutes), nonNil(approximateRoutes))
}

// Healthy reports whether the database answers within three seconds; /healthz uses it.
func (s *Store) Healthy(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return s.pool.Ping(ctx) == nil
}

func (s *Store) update(ctx context.Context, sql string, args ...any) error {
	tag, err := s.pool.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func checkEngineURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("the engine address must be an absolute http(s) URL")
	}
	return nil
}

func unique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func toModes(list []string) []Mode {
	out := make([]Mode, 0, len(list))
	for _, s := range list {
		if m, ok := ParseMode(s); ok {
			out = append(out, m)
		}
	}
	return out
}

func modeStrings(list []Mode) []string {
	out := make([]string, len(list))
	for i, m := range list {
		out[i] = string(m)
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
