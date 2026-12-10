package publicfeeds

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
)

const (
	// However many apps read the copy, the source is asked at most this often.
	liveKeptFor  = 15 * time.Second
	liveTimeout  = 10 * time.Second
	maxLiveBytes = 20 << 20
)

// liveEntry is a live-data address's last answer. Its mutex is held while fetching, so readers wait for one
// request rather than each asking the source.
type liveEntry struct {
	mu      sync.Mutex
	message []byte
	until   time.Time
}

// publicClient connects only to public addresses, so a source cannot reach the server's own network.
func publicClient() *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: feeds.PublicOnlyDialer.DialContext}}
}

// liveMessage returns the source's GTFS-Realtime message, or nil when it failed. Failures are kept as long as answers.
func (m *Module) liveMessage(rawURL, feedID string) []byte {
	m.mu.Lock()
	e, ok := m.live[rawURL]
	if !ok {
		e = &liveEntry{}
		m.live[rawURL] = e
	}
	m.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if time.Now().Before(e.until) {
		return e.message
	}
	e.message = m.fetchLive(rawURL, feedID)
	e.until = time.Now().Add(liveKeptFor)
	return e.message
}

// fetchLive is not tied to the reader's request: one reader leaving must not cancel the answer that serves all.
// The address was checked when saved, but its name may point elsewhere since, so it is checked again.
func (m *Module) fetchLive(rawURL, feedID string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	u, err := url.Parse(rawURL)
	if err != nil || !feeds.IsAcceptableRealtimeURL(rawURL) || feeds.ResolvesToNonPublic(ctx, rawURL) {
		return nil
	}
	// Only the host is logged: the address often carries a key.
	host := u.Hostname()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil
	}
	resp, err := m.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		slog.Warn("live data source failed", "feed", feedID, "host", host, "err", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		slog.Warn("live data source answered", "feed", feedID, "host", host, "status", resp.StatusCode)
		return nil
	}
	if resp.ContentLength > maxLiveBytes {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxLiveBytes+1))
	if err != nil {
		slog.Warn("live data source failed", "feed", feedID, "host", host, "err", err)
		return nil
	}
	if len(body) > maxLiveBytes {
		return nil
	}
	return body
}
