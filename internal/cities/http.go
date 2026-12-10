package cities

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/transitloom/transitloom/internal/platform/httpx"
)

// KeyHeader carries the API key on /v1 requests.
const KeyHeader = "X-Api-Key"

type cityKey struct{}

// From returns the city RequireKey put on the request.
func From(ctx context.Context) *City {
	c, _ := ctx.Value(cityKey{}).(*City)
	return c
}

func WithCity(ctx context.Context, c *City) context.Context {
	return context.WithValue(ctx, cityKey{}, c)
}

// SessionCity returns the city of the panel user signed in on r, for the panel's route preview, which sends no key.
type SessionCity func(r *http.Request) (cityID string, ok bool)

// Gatekeeper lets /v1 requests through with a valid key or panel session and within the city's limit.
//
// Cities it has recognised are kept for a day, so riders keep getting routes while the database is away:
// engines do not need it. A key revoked just before an outage works until the outage ends.
type Gatekeeper struct {
	store   *Store
	session SessionCity
	now     func() time.Time

	mu      sync.Mutex
	known   map[string]knownCity
	retryAt time.Time
	windows map[string]*window
}

type knownCity struct {
	city *City
	at   time.Time
}

const (
	keptFor        = 24 * time.Hour
	noRetryFor     = 30 * time.Second
	lookupTimeout  = 2 * time.Second
	unknownTimeout = 30 * time.Second
)

func NewGatekeeper(store *Store, session SessionCity) *Gatekeeper {
	return &Gatekeeper{store: store, session: session, now: time.Now, known: map[string]knownCity{}, windows: map[string]*window{}}
}

// RequireKey answers 401 without a valid key or session, and 429 over the city's limit, before the handler runs.
func (g *Gatekeeper) RequireKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var city *City
		if key := r.Header.Get(KeyHeader); key != "" {
			hash := HashKey(key)
			city = g.find(r.Context(), "key:"+hash, func(ctx context.Context) (*City, error) { return g.store.ByKeyHash(ctx, hash) })
		} else if g.session != nil {
			// A city's host alone lets nothing through: only a signed-in panel user does.
			if id, ok := g.session(r); ok {
				city = g.find(r.Context(), "id:"+id, func(ctx context.Context) (*City, error) { return g.store.ByID(ctx, id) })
			}
		}
		if city == nil {
			httpx.Unauthorized(w)
			return
		}
		if wait, ok := g.allow(city); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			httpx.Error(w, http.StatusTooManyRequests, "Too many requests.")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithCity(r.Context(), city)))
	})
}

func (g *Gatekeeper) find(ctx context.Context, key string, lookup func(context.Context) (*City, error)) *City {
	now := g.now()
	g.mu.Lock()
	entry, had := g.known[key]
	known := had && now.Sub(entry.at) < keptFor
	backingOff := now.Before(g.retryAt)
	g.mu.Unlock()
	if known && backingOff {
		return entry.city
	}

	limit := unknownTimeout
	if known {
		limit = lookupTimeout
	}
	type answer struct {
		city *City
		err  error
	}
	// The query runs apart from the request: a connection to a silent server does not stop on cancel.
	done := make(chan answer, 1)
	go func() {
		lctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		c, err := lookup(lctx)
		done <- answer{c, err}
	}()
	var a answer
	select {
	case a = <-done:
	case <-time.After(limit):
		a.err = context.DeadlineExceeded
	case <-ctx.Done():
		return nil
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case a.err == nil:
		g.known[key] = knownCity{a.city, now}
		return a.city
	case errors.Is(a.err, ErrNotFound):
		delete(g.known, key)
		return nil
	case known:
		g.retryAt = now.Add(noRetryFor)
		return entry.city
	}
	return nil
}

// A sliding window of six ten-second segments per city; counts[5] is the current segment. The limit is read
// on every request, so a changed limit applies at once.
// shortcut: per process, so two API copies allow twice the limit; share the counts if the API is ever scaled out.
type window struct {
	current time.Time
	counts  [6]int
}

func (g *Gatekeeper) allow(c *City) (time.Duration, bool) {
	const segment = 10 * time.Second
	now := g.now()
	cur := now.Truncate(segment)
	g.mu.Lock()
	defer g.mu.Unlock()
	w := g.windows[c.ID]
	if w == nil {
		w = &window{current: cur}
		g.windows[c.ID] = w
	}
	if steps := int(cur.Sub(w.current) / segment); steps >= len(w.counts) {
		w.counts = [6]int{}
	} else if steps > 0 {
		copy(w.counts[:], w.counts[steps:])
		clear(w.counts[len(w.counts)-steps:])
	}
	w.current = cur
	total := 0
	for _, n := range w.counts {
		total += n
	}
	if total >= c.RequestsPerMinute {
		// The oldest segment leaves the window when the current one ends.
		return cur.Add(segment).Sub(now), false
	}
	w.counts[len(w.counts)-1]++
	return 0, true
}

// HostAllowed reports whether this install serves host, so a certificate may be obtained for it: the setup
// host before any city exists, or a city's bound host.
func (s *Store) HostAllowed(ctx context.Context, setupHost, host string) bool {
	host, ok := NormalHost(host)
	if !ok {
		return false
	}
	if setupHost != "" && host == setupHost {
		return true
	}
	_, err := s.ByHost(ctx, host)
	return err == nil
}
