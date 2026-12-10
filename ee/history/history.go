// Transitloom Enterprise License: see ee/LICENSE.

// Package history shows who changed what: a feed's history for the editors who may change the feed, and the
// city's account history for its admins. The changes are recorded in the core either way.
package history

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/austeralabs/transitloom/internal/accounts"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

const (
	feedLimit    = 200
	accountLimit = 50
)

// Accounts is what history calls on the accounts module.
type Accounts interface {
	FeedHistory(ctx context.Context, cityID, feedID string, limit int) ([]accounts.HistoryEntry, error)
	AccountHistory(ctx context.Context, cityID string, limit int) ([]accounts.HistoryEntry, error)
}

// Feeds is what history calls on the feeds module.
type Feeds interface {
	ByID(ctx context.Context, id string) (*feeds.Feed, error)
}

type Module struct {
	accounts Accounts
	feeds    Feeds
}

func New(accounts Accounts, feeds Feeds) *Module {
	return &Module{accounts: accounts, feeds: feeds}
}

// Routes serves a feed's history and the account history. requireUser is the accounts module's RequireUser;
// gate answers license_required without a license.
func (m *Module) Routes(mux *http.ServeMux, requireUser httpx.Middleware, gate httpx.Middleware) {
	mux.Handle("GET /admin/v1/feeds/{feedID}/history", requireUser(gate(http.HandlerFunc(m.handleFeed))))
	mux.Handle("GET /admin/v1/users/history", requireUser(gate(auth.AdminOnly(http.HandlerFunc(m.handleAccounts)))))
}

type entry struct {
	At      time.Time `json:"at"`
	User    string    `json:"user"`
	Action  string    `json:"action"`
	Target  *string   `json:"target"`
	Details *string   `json:"details"`
}

func (m *Module) handleFeed(w http.ResponseWriter, r *http.Request) {
	feedID := r.PathValue("feedID")
	if !ids.Valid(feedID) {
		httpx.NotFound(w)
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	feedID = ids.Normal(feedID)
	feed, err := m.feeds.ByID(ctx, feedID)
	if errors.Is(err, feeds.ErrNotFound) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// Editors see the history only of feeds they may change; anything else looks the same as a missing feed.
	if feed.CityID != u.CityID || !u.CanEditFeed(feed.ID) {
		httpx.NotFound(w)
		return
	}
	list, err := m.accounts.FeedHistory(ctx, u.CityID, feed.ID, feedLimit)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	writeEntries(w, r, list)
}

func (m *Module) handleAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := m.accounts.AccountHistory(r.Context(), auth.UserFrom(r.Context()).CityID, accountLimit)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	writeEntries(w, r, list)
}

func writeEntries(w http.ResponseWriter, r *http.Request, list []accounts.HistoryEntry) {
	out := make([]entry, 0, len(list))
	for _, e := range list {
		out = append(out, entry{At: e.At, User: e.User, Action: e.Action, Target: e.Target, Details: e.Details})
	}
	httpx.OK(w, out)
}
