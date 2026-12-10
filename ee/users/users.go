// Transitloom Enterprise License: see ee/LICENSE.

// Package users lets a city's admins manage its panel users: add them, change their role and data, close
// or reopen them, and reset their passwords. Every change is recorded in the audit log.
package users

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"slices"
	"strings"

	"github.com/austeralabs/transitloom/internal/accounts"
	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

// Accounts is what users calls on the accounts module.
type Accounts interface {
	Users(ctx context.Context, cityID string) ([]accounts.PanelAccount, error)
	CreateUser(ctx context.Context, cityID, email, role string, feedIDs []string) (string, error)
	ChangeUser(ctx context.Context, cityID, userID, role string, feedIDs []string, disabled bool) (accounts.PanelAccount, error)
	ResetUserPassword(ctx context.Context, cityID, userID string) (string, string, error)
	Record(ctx context.Context, cityID, actor string, feedID *string, action, subject string, details any) error
}

// Feeds is what users calls on the feeds module: the city's feeds, to turn the names the panel sends into ids.
type Feeds interface {
	ByCity(ctx context.Context, cityID string) ([]*feeds.Feed, error)
}

type Module struct {
	accounts Accounts
	feeds    Feeds
}

func New(accounts Accounts, feeds Feeds) *Module {
	return &Module{accounts: accounts, feeds: feeds}
}

// Routes serves the user management. requireUser is the accounts module's RequireUser; gate answers
// license_required without a license.
func (m *Module) Routes(mux *http.ServeMux, requireUser httpx.Middleware, gate httpx.Middleware) {
	guard := func(h http.HandlerFunc) http.Handler { return requireUser(gate(auth.AdminOnly(h))) }
	mux.Handle("GET /admin/v1/users", guard(m.handleList))
	mux.Handle("POST /admin/v1/users", guard(m.handleCreate))
	mux.Handle("PUT /admin/v1/users/{userID}", guard(m.handleChange))
	mux.Handle("POST /admin/v1/users/{userID}/password", guard(m.handleResetPassword))
}

type access struct {
	Role      string   `json:"role"`
	FeedNames []string `json:"feedNames"`
}

type userRow struct {
	ID        string   `json:"id"`
	Email     string   `json:"email"`
	Role      string   `json:"role"`
	FeedNames []string `json:"feedNames"`
	Disabled  bool     `json:"disabled"`
	Locked    bool     `json:"locked"`
	Self      bool     `json:"self"`
}

const (
	selfProblem = `You cannot change your own account here. Use the "Password" button for your password.`
	roleProblem = "Choose a valid role."
	feedProblem = "Assign at least one dataset to an agency editor."
	unknownFeed = "One of the chosen datasets is not in this city."
)

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	list, err := m.accounts.Users(ctx, u.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	names, err := m.feedNames(ctx, u.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	rows := []userRow{}
	for _, a := range list {
		row := userRow{ID: a.ID, Email: a.Email, Role: a.Role, FeedNames: []string{}, Disabled: a.Disabled, Locked: a.Locked, Self: a.ID == u.ID}
		for _, id := range a.FeedIDs {
			if name, ok := names[id]; ok {
				row.FeedNames = append(row.FeedNames, name)
			}
		}
		rows = append(rows, row)
	}
	httpx.OK(w, rows)
}

func (m *Module) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		access
	}
	if !httpx.Decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		httpx.BadRequest(w, "Enter a valid email address.")
		return
	}
	feedIDs, problem, err := m.feedAccess(ctx, u.CityID, req.Role, req.FeedNames)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if problem != "" {
		httpx.BadRequest(w, problem)
		return
	}
	granted := grantedNames(req.Role, req.FeedNames)

	password, err := m.accounts.CreateUser(ctx, u.CityID, email, req.Role, feedIDs)
	if errors.Is(err, accounts.ErrEmailTaken) {
		httpx.Error(w, http.StatusConflict, "This email address cannot be used.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := m.accounts.Record(ctx, u.CityID, u.Email, nil, "user_created", email, map[string]any{"role": req.Role, "feeds": granted}); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, map[string]string{"password": password})
}

func (m *Module) handleChange(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userID")
	if !ids.Valid(userID) {
		httpx.NotFound(w)
		return
	}
	var req struct {
		access
		Disabled bool `json:"disabled"`
	}
	if !httpx.Decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	userID = ids.Normal(userID)
	if userID == u.ID {
		httpx.BadRequest(w, selfProblem)
		return
	}
	feedIDs, problem, err := m.feedAccess(ctx, u.CityID, req.Role, req.FeedNames)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if problem != "" {
		httpx.BadRequest(w, problem)
		return
	}
	granted := grantedNames(req.Role, req.FeedNames)

	before, err := m.accounts.ChangeUser(ctx, u.CityID, userID, req.Role, feedIDs, req.Disabled)
	if errors.Is(err, accounts.ErrNotFound) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if before.Disabled != req.Disabled {
		action := "user_enabled"
		if req.Disabled {
			action = "user_disabled"
		}
		if err := m.accounts.Record(ctx, u.CityID, u.Email, nil, action, before.Email, nil); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	if before.Role != req.Role || !sameIDs(before.FeedIDs, feedIDs) {
		if err := m.accounts.Record(ctx, u.CityID, u.Email, nil, "user_changed", before.Email, map[string]any{"role": req.Role, "feeds": granted}); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	httpx.NoContent(w)
}

func (m *Module) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userID")
	if !ids.Valid(userID) {
		httpx.NotFound(w)
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	userID = ids.Normal(userID)
	if userID == u.ID {
		httpx.BadRequest(w, selfProblem)
		return
	}
	email, password, err := m.accounts.ResetUserPassword(ctx, u.CityID, userID)
	if errors.Is(err, accounts.ErrNotFound) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := m.accounts.Record(ctx, u.CityID, u.Email, nil, "user_password_reset", email, nil); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, map[string]string{"password": password})
}

// feedAccess checks a role and its feed names and returns the ids of the feeds. An admin has no feeds. A
// non-empty problem is the message to show.
func (m *Module) feedAccess(ctx context.Context, cityID, role string, feedNames []string) ([]string, string, error) {
	switch role {
	case auth.RoleAdmin:
		return []string{}, "", nil
	case auth.RoleEditor:
	default:
		return nil, roleProblem, nil
	}
	if len(feedNames) == 0 {
		return nil, feedProblem, nil
	}
	byName, err := m.feedsByName(ctx, cityID)
	if err != nil {
		return nil, "", err
	}
	feedIDs := []string{}
	seen := map[string]bool{}
	for _, name := range feedNames {
		id, ok := byName[name]
		if !ok {
			return nil, unknownFeed, nil
		}
		if !seen[id] {
			seen[id] = true
			feedIDs = append(feedIDs, id)
		}
	}
	return feedIDs, "", nil
}

func (m *Module) feedsByName(ctx context.Context, cityID string) (map[string]string, error) {
	list, err := m.feeds.ByCity(ctx, cityID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, f := range list {
		out[f.Name] = f.ID
	}
	return out, nil
}

// feedNames maps feed ids to names for the city's feeds.
func (m *Module) feedNames(ctx context.Context, cityID string) (map[string]string, error) {
	list, err := m.feeds.ByCity(ctx, cityID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, f := range list {
		out[f.ID] = f.Name
	}
	return out, nil
}

// grantedNames is what the audit log records as the feeds granted: none for an admin, the distinct names otherwise.
func grantedNames(role string, feedNames []string) []string {
	out := []string{}
	if role == auth.RoleAdmin {
		return out
	}
	seen := map[string]bool{}
	for _, name := range feedNames {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func sameIDs(a, b []string) bool {
	x := slices.Clone(a)
	y := slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}
