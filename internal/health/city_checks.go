package health

import (
	"context"
	"log/slog"
	"math"
	"slices"

	"github.com/austeralabs/transitloom/internal/cities"
)

// cityState is what the checks remember about one city between runs.
type cityState struct {
	failures     int
	engineDown   bool
	dryChecks    int
	liveDown     bool
	liveCoverage *float64
}

// stateOf returns the city's state, making it on first use. The caller holds mu.
func (m *Module) stateOf(cityID string) *cityState {
	st := m.engines[cityID]
	if st == nil {
		st = &cityState{}
		m.engines[cityID] = st
	}
	return st
}

// observeEngine records one engine check and returns the message to send, or "" when there is none. An alert
// goes out once when the engine has failed engineFailuresToAlert times in a row, and once when it answers again.
func (s *cityState) observeEngine(up bool) string {
	if up {
		s.failures = 0
		if s.engineDown {
			s.engineDown = false
			return "The routing engine is responding again."
		}
		return ""
	}
	s.failures++
	if s.failures >= engineFailuresToAlert && !s.engineDown {
		s.engineDown = true
		return "The routing engine is not responding. Riders cannot get routes."
	}
	return ""
}

// observeLive records the trip counts from the engine's metrics. Trips that run with live data but none do is a dry
// check; an alert goes out after dryChecksToAlert of them in a row.
func (s *cityState) observeLive(running, withRealtime float64) string {
	if running > 0 {
		coverage := math.RoundToEven(withRealtime / running * 100)
		s.liveCoverage = &coverage
	} else {
		s.liveCoverage = nil
	}
	if running > 0 && withRealtime == 0 {
		s.dryChecks++
		if s.dryChecks >= dryChecksToAlert && !s.liveDown {
			s.liveDown = true
			return "Live data cannot be received, or its trip numbers do not match the published data. Riders see scheduled times."
		}
		return ""
	}
	s.dryChecks = 0
	if withRealtime > 0 && s.liveDown {
		s.liveDown = false
		return "Live data is being received again."
	}
	return ""
}

// checkCities runs the engine and live-data checks for every city.
func (m *Module) checkCities(ctx context.Context) {
	list, err := m.cities.List(ctx)
	if err != nil {
		slog.Error("health check could not list the cities", "err", err)
		return
	}
	for _, city := range list {
		if ctx.Err() != nil {
			return
		}
		m.checkCity(ctx, city)
	}
}

// checkCity skips a city with no active release, and one whose publish is moving it to a new engine.
func (m *Module) checkCity(ctx context.Context, city *cities.City) {
	names, active, err := m.publishing.ActiveFeedNames(ctx, city.ID)
	if err != nil {
		slog.Error("health check could not read the active release", "city", city.ID, "err", err)
		return
	}
	if !active {
		return
	}
	pending, err := m.publishing.PublishPending(ctx, city.ID)
	if err != nil {
		slog.Error("health check could not read the publish state", "city", city.ID, "err", err)
		return
	}
	if pending {
		return
	}

	_, up := m.get(ctx, city.EngineURL+"/api/v1/map/initial", requestTimeout)
	var msgs []string
	m.mu.Lock()
	msgs = appendIf(msgs, m.stateOf(city.ID).observeEngine(up))
	m.mu.Unlock()

	live, err := m.hasLiveFeed(ctx, city.ID, names)
	switch {
	case err != nil:
		slog.Error("health check could not read the feeds", "city", city.ID, "err", err)
	case !live:
		m.mu.Lock()
		m.stateOf(city.ID).liveCoverage = nil
		m.mu.Unlock()
	default:
		msgs = appendIf(msgs, m.checkLive(ctx, city))
	}

	if len(msgs) > 0 {
		if err := m.publishing.Raise(ctx, city.ID, city.Name, msgs); err != nil {
			slog.Error("could not raise city alerts", "city", city.ID, "err", err)
		}
	}
}

// hasLiveFeed reports whether a feed of the active release has a live-data address.
func (m *Module) hasLiveFeed(ctx context.Context, cityID string, names []string) (bool, error) {
	list, err := m.feeds.ByCity(ctx, cityID)
	if err != nil {
		return false, err
	}
	for _, f := range list {
		if f.RealtimeURL != nil && slices.Contains(names, f.Name) {
			return true, nil
		}
	}
	return false, nil
}

// checkLive reads the engine's metrics. A failed read counts neither way: the engine check reports a dead engine.
func (m *Module) checkLive(ctx context.Context, city *cities.City) string {
	text, ok := m.get(ctx, city.EngineURL+"/metrics", requestTimeout)
	if !ok {
		return ""
	}
	sums := sumByName(text, runningMetric, withRealtimeMetric)
	running, hasRunning := sums[runningMetric]
	withRealtime, hasWith := sums[withRealtimeMetric]
	if !hasRunning || !hasWith {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stateOf(city.ID).observeLive(running, withRealtime)
}
