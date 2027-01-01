// Transitloom Enterprise License: see ee/LICENSE.

// Package approval is the four-eyes publish approval: agency editors ask for a publish with a note, and a
// city administrator reviews it and either publishes it or returns it for changes.
package approval

import (
	"context"
	"embed"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/db"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/publishing"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Migrations() db.Migrations { return db.Migrations{Module: "approval", Files: db.Sub(migrations)} }

const (
	recentLimit = 20
	maxNoteLen  = 500
	pending     = "pending"
)

// Accounts is what approval calls on the accounts module, to write the audit log.
type Accounts interface {
	Record(ctx context.Context, cityID, actor string, feedID *string, action, subject string, details any) error
}

// Feeds is what approval calls on the feeds module.
type Feeds interface {
	Names(ctx context.Context, feedIDs []string) ([]string, error)
}

// Drafts is what approval calls on the editing module: the city's feeds that have changes not yet published.
type Drafts interface {
	Unpublished(ctx context.Context, cityID string) ([]*feeds.Feed, error)
}

// Publisher is the publishing module's panel publish, which approval reuses so an approved request is checked and
// published exactly as the publish button does it.
type Publisher interface {
	PublishForUser(ctx context.Context, user *auth.User, onActive func(context.Context, *publishing.Release) error) (*publishing.PanelResult, error)
}

type Module struct {
	pool      *pgxpool.Pool
	accounts  Accounts
	feeds     Feeds
	drafts    Drafts
	publisher Publisher
	now       func() time.Time
}

func New(pool *pgxpool.Pool, accounts Accounts, feeds Feeds, drafts Drafts, publisher Publisher) *Module {
	return &Module{pool: pool, accounts: accounts, feeds: feeds, drafts: drafts, publisher: publisher, now: time.Now}
}

// Routes serves the publish requests. requireUser is the accounts module's RequireUser; gate answers
// license_required without a license.
func (m *Module) Routes(mux *http.ServeMux, requireUser httpx.Middleware, gate httpx.Middleware) {
	mux.Handle("GET /admin/v1/publish-requests", requireUser(gate(http.HandlerFunc(m.handleList))))
	mux.Handle("POST /admin/v1/publish-requests", requireUser(gate(http.HandlerFunc(m.handleRequest))))
	mux.Handle("POST /admin/v1/publish-requests/{requestID}/approve", requireUser(gate(auth.AdminOnly(http.HandlerFunc(m.handleApprove)))))
	mux.Handle("POST /admin/v1/publish-requests/{requestID}/reject", requireUser(gate(auth.AdminOnly(http.HandlerFunc(m.handleReject)))))
}

type requestRow struct {
	ID          string     `json:"id"`
	RequestedBy string     `json:"requestedBy"`
	RequestedAt time.Time  `json:"requestedAt"`
	Feeds       []string   `json:"feeds"`
	Note        string     `json:"note"`
	Status      string     `json:"status"`
	ReviewedBy  *string    `json:"reviewedBy"`
	ReviewedAt  *time.Time `json:"reviewedAt"`
	ReviewNote  *string    `json:"reviewNote"`
}

const selectColumns = `id, requested_by, requested_at, feed_names, note, status, decided_by, decided_at, review_note`

func scanRow(row interface{ Scan(dest ...any) error }) (requestRow, error) {
	var r requestRow
	err := row.Scan(&r.ID, &r.RequestedBy, &r.RequestedAt, &r.Feeds, &r.Note, &r.Status, &r.ReviewedBy, &r.ReviewedAt, &r.ReviewNote)
	return r, err
}

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	rows, err := m.pool.Query(ctx, `SELECT `+selectColumns+` FROM approval.requests
		WHERE city_id = $1 ORDER BY status <> 'pending', requested_at DESC LIMIT $2`, u.CityID, recentLimit)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	defer rows.Close()
	var list []requestRow
	for rows.Next() {
		row, err := scanRow(rows)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// Editors see their own requests and those for feeds they may change; the limit applies before this filter, as before.
	mine, err := m.editableNames(ctx, u)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	out := []requestRow{}
	for _, row := range list {
		if u.IsAdmin() || row.RequestedBy == u.Email || slices.ContainsFunc(row.Feeds, func(n string) bool { return slices.Contains(mine, n) }) {
			out = append(out, row)
		}
	}
	httpx.OK(w, out)
}

func (m *Module) handleRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note *string `json:"note"`
	}
	if !httpx.Decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	note := ""
	if req.Note != nil {
		note = strings.TrimSpace(*req.Note)
	}
	if len(note) > maxNoteLen {
		httpx.BadRequest(w, "The note cannot be longer than 500 characters.")
		return
	}
	feedNames, err := m.unpublishedNames(ctx, u)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(feedNames) == 0 {
		httpx.BadRequest(w, "There are no unpublished changes to send for approval.")
		return
	}

	id, err := m.upsertPending(ctx, u, feedNames, note)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var details any
	if note != "" {
		details = map[string]string{"note": note}
	}
	if err := m.accounts.Record(ctx, u.CityID, u.Email, nil, "publish_requested", strings.Join(feedNames, ", "), details); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	row, err := m.get(ctx, u.CityID, id)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, row)
}

// upsertPending replaces the user's open request, or opens one, and returns its id.
func (m *Module) upsertPending(ctx context.Context, u *auth.User, feedNames []string, note string) (string, error) {
	now := m.now()
	var id string
	err := m.pool.QueryRow(ctx, `SELECT id FROM approval.requests WHERE city_id = $1 AND requested_by = $2 AND status = 'pending' LIMIT 1`,
		u.CityID, u.Email).Scan(&id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		id = ids.New()
		_, err = m.pool.Exec(ctx, `INSERT INTO approval.requests (id, city_id, requested_by, requested_at, feed_names, note, status)
			VALUES ($1, $2, $3, $4, $5, $6, 'pending')`, id, u.CityID, u.Email, now, feedNames, note)
	case err == nil:
		_, err = m.pool.Exec(ctx, `UPDATE approval.requests SET feed_names = $2, note = $3, requested_at = $4 WHERE id = $1`,
			id, feedNames, note, now)
	}
	return id, err
}

func (m *Module) handleApprove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("requestID")
	if !ids.Valid(id) {
		httpx.NotFound(w)
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	req, err := m.get(ctx, u.CityID, ids.Normal(id))
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if req.Status != pending {
		httpx.Error(w, http.StatusConflict, "This publish request was already handled.")
		return
	}

	result, err := m.publisher.PublishForUser(context.WithoutCancel(ctx), u, func(ctx context.Context, release *publishing.Release) error {
		approved, err := m.approve(ctx, u, release)
		if err != nil || !slices.Contains(approved, req.ID) {
			return err
		}
		return m.accounts.Record(ctx, u.CityID, u.Email, nil, "publish_approved", req.RequestedBy, map[string][]string{"feeds": req.Feeds})
	})
	publishing.WritePublishResult(w, r, result, err)
}

// ApproveCovered closes the requests whose changes reached the active release.
func (m *Module) ApproveCovered(ctx context.Context, u *auth.User, release *publishing.Release) error {
	_, err := m.approve(ctx, u, release)
	return err
}

func (m *Module) approve(ctx context.Context, u *auth.User, release *publishing.Release) ([]string, error) {
	// A rejected feed can still appear in the release with its old file.
	drafts, err := m.drafts.Unpublished(ctx, u.CityID)
	if err != nil {
		return nil, err
	}
	waiting := make(map[string]bool, len(drafts))
	for _, f := range drafts {
		waiting[f.Name] = true
	}
	names := make([]string, 0, len(release.Feeds))
	for _, f := range release.Feeds {
		if !waiting[f.Name] {
			names = append(names, f.Name)
		}
	}
	rows, err := m.pool.Query(ctx, `UPDATE approval.requests
		SET status = 'approved', decided_by = $2, decided_at = $3, release_id = $4, error = NULL
		WHERE city_id = $1 AND status = 'pending' AND feed_names <@ $5::text[] RETURNING id::text`,
		u.CityID, u.Email, m.now(), nullable(release.ID), names)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (m *Module) handleReject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("requestID")
	if !ids.Valid(id) {
		httpx.NotFound(w)
		return
	}
	var body struct {
		Note *string `json:"note"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	note := ""
	if body.Note != nil {
		note = strings.TrimSpace(*body.Note)
	}
	if note == "" || len(note) > maxNoteLen {
		httpx.BadRequest(w, "Enter a short note explaining what needs to be changed (at most 500 characters).")
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	req, err := m.get(ctx, u.CityID, ids.Normal(id))
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if req.Status != pending {
		httpx.Error(w, http.StatusConflict, "This publish request was already handled.")
		return
	}
	tag, err := m.pool.Exec(ctx, `UPDATE approval.requests SET status = 'rejected', decided_by = $2, decided_at = $3, review_note = $4
		WHERE id = $1 AND status = 'pending'`, req.ID, u.Email, m.now(), note)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusConflict, "This publish request was already handled.")
		return
	}
	if err := m.accounts.Record(ctx, u.CityID, u.Email, nil, "publish_rejected", req.RequestedBy, map[string]any{"feeds": req.Feeds, "note": note}); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// get reads one request of the city; pgx.ErrNoRows when there is none.
func (m *Module) get(ctx context.Context, cityID, id string) (requestRow, error) {
	return scanRow(m.pool.QueryRow(ctx, `SELECT `+selectColumns+` FROM approval.requests WHERE id = $1 AND city_id = $2`, id, cityID))
}

// unpublishedNames are the names of the feeds with unpublished changes that the user may change, sorted.
func (m *Module) unpublishedNames(ctx context.Context, u *auth.User) ([]string, error) {
	list, err := m.drafts.Unpublished(ctx, u.CityID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range list {
		if u.CanEditFeed(f.ID) {
			out = append(out, f.Name)
		}
	}
	slices.Sort(out)
	return out, nil
}

// editableNames are the names of the feeds the user may change; an admin may change all, so it has none to match.
func (m *Module) editableNames(ctx context.Context, u *auth.User) ([]string, error) {
	if u.IsAdmin() || len(u.FeedIDs) == 0 {
		return nil, nil
	}
	return m.feeds.Names(ctx, u.FeedIDs)
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
