// Package license checks Enterprise licenses offline. The core runs without one; a license opens the
// features under ee/ (panel user management, history, publish approval) and more than one city.
//
// A license is "base64url(payload JSON).base64url(Ed25519 signature of those payload bytes)". Nothing is
// sent anywhere to check it.
package license

import (
	"context"
	"crypto/ed25519"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/transitloom/transitloom/internal/platform/db"
	"github.com/transitloom/transitloom/internal/platform/httpx"
	"github.com/transitloom/transitloom/internal/platform/ids"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Migrations() db.Migrations { return db.Migrations{Module: "license", Files: db.Sub(migrations)} }

// publicKey verifies licenses. It is compiled in on purpose: a setting could be swapped for one's own key.
var publicKey = mustKey("FPXbGRd+nQPjOsrWfPaKgIwd5BFKQPynM4j0lIAwevU=")

// GraceDays is how long a license keeps working after it expires.
const GraceDays = 14

type Payload struct {
	Organization string    `json:"organization"`
	Email        string    `json:"email"`
	IssuedAt     time.Time `json:"issuedAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

// Issue signs a license with the private key's 32-byte seed.
func Issue(seed []byte, p Payload) (string, error) {
	if len(seed) != ed25519.SeedSize {
		return "", errors.New("the private key must be a 32-byte Ed25519 seed")
	}
	body, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), body)
	return enc(body) + "." + enc(sig), nil
}

// Verify checks the signature only; the caller decides about expiry.
func Verify(token string) (Payload, bool) {
	return verify(publicKey, token)
}

func verify(key ed25519.PublicKey, token string) (Payload, bool) {
	var p Payload
	body, sig, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok {
		return p, false
	}
	b, err1 := base64.RawURLEncoding.DecodeString(body)
	s, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil || !ed25519.Verify(key, b, s) || json.Unmarshal(b, &p) != nil {
		return Payload{}, false
	}
	return p, true
}

// Status is what the panel's license screen shows. Required is always true on a self-hosted install:
// it tells the screen that the Enterprise features wait for a license.
type Status struct {
	Required      bool       `json:"required"`
	Restricted    bool       `json:"restricted"`
	Organization  *string    `json:"organization"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	InGracePeriod bool       `json:"inGracePeriod"`
}

// State reads the newest installed license, cached for a minute.
type State struct {
	pool *pgxpool.Pool
	now  func() time.Time

	mu       sync.Mutex
	cached   *Payload
	cachedAt time.Time
}

func NewState(pool *pgxpool.Pool) *State { return &State{pool: pool, now: time.Now} }

// Licensed reports whether Enterprise features are open now.
func (s *State) Licensed(ctx context.Context) bool {
	p, err := s.current(ctx)
	return err == nil && p != nil && !s.now().After(p.ExpiresAt.AddDate(0, 0, GraceDays))
}

func (s *State) Status(ctx context.Context) (Status, error) {
	p, err := s.current(ctx)
	if err != nil {
		return Status{}, err
	}
	st := Status{Required: true, Restricted: true}
	if p != nil {
		now := s.now()
		usable := !now.After(p.ExpiresAt.AddDate(0, 0, GraceDays))
		st.Restricted = !usable
		st.Organization, st.ExpiresAt = &p.Organization, &p.ExpiresAt
		st.InGracePeriod = usable && now.After(p.ExpiresAt)
	}
	return st, nil
}

// ErrInvalid means the token does not verify or ran out more than GraceDays ago.
var ErrInvalid = errors.New("the license is invalid or expired long ago")

func (s *State) Install(ctx context.Context, token string) (Payload, error) {
	token = strings.TrimSpace(token)
	p, ok := Verify(token)
	if !ok || s.now().After(p.ExpiresAt.AddDate(0, 0, GraceDays)) {
		return Payload{}, ErrInvalid
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO license.installed (id, token, installed_at) VALUES ($1, $2, $3)`,
		ids.New(), token, s.now()); err != nil {
		return Payload{}, err
	}
	s.mu.Lock()
	s.cached, s.cachedAt = nil, time.Time{}
	s.mu.Unlock()
	return p, nil
}

func (s *State) current(ctx context.Context) (*Payload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cachedAt.IsZero() && s.now().Sub(s.cachedAt) < time.Minute {
		return s.cached, nil
	}
	var token string
	err := s.pool.QueryRow(ctx, `SELECT token FROM license.installed ORDER BY installed_at DESC LIMIT 1`).Scan(&token)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	s.cached = nil
	if p, ok := Verify(token); ok {
		s.cached = &p
	}
	s.cachedAt = s.now()
	return s.cached, nil
}

// Required answers 403 {"error":"license_required"}, which the panel turns into its license notice.
func Required(w http.ResponseWriter) { httpx.Error(w, http.StatusForbidden, "license_required") }

// Gate lets a request through only while a license is in force.
func (s *State) Gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Licensed(r.Context()) {
			Required(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Routes serves GET and POST /admin/v1/license. signedIn is the accounts module's RequireUser; adminOnly checks the role.
func (s *State) Routes(mux *http.ServeMux, signedIn, adminOnly httpx.Middleware) {
	mux.Handle("GET /admin/v1/license", signedIn(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st, err := s.Status(r.Context())
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		httpx.OK(w, st)
	})))
	mux.Handle("POST /admin/v1/license", signedIn(adminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Token string `json:"token"`
		}
		if !httpx.Decode(w, r, &body) {
			return
		}
		if _, err := s.Install(r.Context(), body.Token); err != nil {
			if errors.Is(err, ErrInvalid) {
				httpx.BadRequest(w, "The license is invalid or expired long ago.")
			} else {
				httpx.Internal(w, r, err)
			}
			return
		}
		st, err := s.Status(r.Context())
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		httpx.OK(w, st)
	}))))
}

func enc(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func mustKey(b64 string) ed25519.PublicKey {
	k, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(k) != ed25519.PublicKeySize {
		panic("license: bad public key")
	}
	return k
}
