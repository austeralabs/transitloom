package publicfeeds

import (
	"archive/zip"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/transitloom/transitloom/internal/platform/gtfs"
	"github.com/transitloom/transitloom/internal/routing"
)

const (
	stopsWait     = 3 * time.Second
	stopsKeptFor  = time.Hour
	addedStopLead = "tl-" // ids the panel made up start with this; they are not codes
)

// stopIndex is one release's stops by code and sign, lower-cased. It is ready once done is closed.
type stopIndex struct {
	done  chan struct{}
	stops map[string][]routing.CodedStop
	until time.Time
}

// StopCodes finds stops by code or sign number in the active release. The index is read once per release.
func (m *Module) StopCodes() routing.StopCodes { return stopCodes{m} }

// Alerts lists the city's service alerts on the routing engine's ids.
func (m *Module) Alerts() routing.Alerts { return localAlerts{m} }

type stopCodes struct{ m *Module }

func (c stopCodes) Find(ctx context.Context, cityID, engineURL, text string) ([]routing.CodedStop, error) {
	idx, err := c.m.stopIndexFor(ctx, cityID, engineURL)
	if err != nil {
		return nil, err
	}
	return idx.stops[strings.ToLower(text)], nil
}

// stopIndexFor returns the index for the engine URL, which changes with every release. It waits at most stopsWait.
// The release lookup is part of that wait; the file reading is not, and a read that never ends costs only its codes.
func (m *Module) stopIndexFor(ctx context.Context, cityID, engineURL string) (*stopIndex, error) {
	wait, cancel := context.WithTimeout(ctx, stopsWait)
	defer cancel()

	m.mu.Lock()
	idx, ok := m.stops[engineURL]
	m.mu.Unlock()
	if !ok || time.Now().After(idx.until) {
		list, err := m.releases.ActiveFeeds(wait, cityID)
		if err != nil {
			return nil, err
		}
		ix := &stopIndex{done: make(chan struct{}), until: time.Now().Add(stopsKeptFor)}
		go func() {
			ix.stops = readStops(list)
			close(ix.done)
		}()
		m.mu.Lock()
		for k, v := range m.stops {
			if time.Now().After(v.until) {
				delete(m.stops, k)
			}
		}
		m.stops[engineURL] = ix
		m.mu.Unlock()
		idx = ix
	}

	select {
	case <-idx.done:
		return idx, nil
	case <-wait.Done():
		return nil, wait.Err()
	}
}

// readStops indexes each feed's stops by code and by sign. A file that cannot be read ends the index there.
func readStops(list []NamedFeed) map[string][]routing.CodedStop {
	index := map[string][]routing.CodedStop{}
	for _, f := range list {
		if err := readStopFile(index, f); err != nil {
			slog.Error("could not read the stops of a feed", "feed", f.Name, "err", err)
			break
		}
	}
	return index
}

func readStopFile(index map[string][]routing.CodedStop, f NamedFeed) error {
	zr, err := zip.OpenReader(f.Path)
	if err != nil {
		return err
	}
	defer zr.Close()
	return gtfs.Rows(&zr.Reader, "stops.txt", func(row map[string]string) error {
		id := row["stop_id"]
		code := id
		if strings.HasPrefix(id, addedStopLead) {
			code = ""
		}
		sign := row["stop_code"]
		stop := routing.CodedStop{
			Code: code, Sign: sign, Name: row["stop_name"],
			// The engine names a feed's stops by the feed's position in the release.
			EngineID: fmt.Sprintf("feed%d_%s", f.Index, id),
		}
		keys := []string{code, sign}
		if sign == code {
			keys = keys[:1]
		}
		for _, k := range keys {
			if k != "" {
				lk := strings.ToLower(k)
				index[lk] = append(index[lk], stop)
			}
		}
		return nil
	})
}

type localAlerts struct{ m *Module }

func (a localAlerts) ForCity(ctx context.Context, cityID string) ([]routing.EngineBoundAlert, error) {
	m := a.m
	list, err := m.feeds.ActiveAlertsForCity(ctx, cityID, time.Now())
	if err != nil || len(list) == 0 {
		return nil, err
	}
	all, err := m.feeds.ByCity(ctx, cityID)
	if err != nil {
		return nil, err
	}
	active, err := m.releases.ActiveFeeds(ctx, cityID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, f := range all {
		names[f.ID] = f.Name
	}
	byName := map[string]NamedFeed{}
	for _, f := range active {
		byName[f.Name] = f
	}

	var out []routing.EngineBoundAlert
	for _, a := range list {
		name, ok := names[a.FeedID]
		if !ok {
			continue
		}
		f, ok := byName[name]
		if !ok {
			continue
		}
		prefix := fmt.Sprintf("feed%d_", f.Index)
		out = append(out, routing.EngineBoundAlert{
			FeedPrefix:  prefix,
			RouteID:     prefixed(prefix, a.RouteID),
			StopID:      prefixed(prefix, a.StopID),
			Title:       a.Title,
			Description: a.Description,
		})
	}
	return out, nil
}

// prefixed keeps an empty id empty, which means every route or no particular stop.
func prefixed(prefix, id string) string {
	if id == "" {
		return ""
	}
	return prefix + id
}
