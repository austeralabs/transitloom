package accounts

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// PanelAccount is a panel user as the Enterprise user screens show it.
type PanelAccount struct {
	ID       string
	Email    string
	Role     string
	FeedIDs  []string
	Disabled bool
	Locked   bool
}

// HistoryEntry is one audit row as the Enterprise history screens show it. Target and Details are nil when empty.
type HistoryEntry struct {
	At      time.Time
	User    string
	Action  string
	Target  *string
	Details *string
}

// Users lists the city's panel users by email.
func (m *Module) Users(ctx context.Context, cityID string) ([]PanelAccount, error) {
	rows, err := m.pool.Query(ctx, `SELECT id, email, role, feed_ids::text[], disabled, locked_until
		FROM accounts.users WHERE city_id = $1 ORDER BY email`, cityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := m.now()
	out := []PanelAccount{}
	for rows.Next() {
		var a PanelAccount
		var locked *time.Time
		if err := rows.Scan(&a.ID, &a.Email, &a.Role, &a.FeedIDs, &a.Disabled, &locked); err != nil {
			return nil, err
		}
		a.Locked = locked != nil && locked.After(now)
		out = append(out, a)
	}
	return out, rows.Err()
}

// ChangeUser sets a city's user's role and feeds, and closes or reopens the account. It returns the account as
// it was before. Closing ends its sessions; a new role applies from the next request. ErrNotFound if the city has no such user.
func (m *Module) ChangeUser(ctx context.Context, cityID, userID, role string, feedIDs []string, disabled bool) (PanelAccount, error) {
	if feedIDs == nil {
		feedIDs = []string{}
	}
	var before PanelAccount
	err := pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		var locked *time.Time
		err := tx.QueryRow(ctx, `SELECT id, email, role, feed_ids::text[], disabled, locked_until
			FROM accounts.users WHERE id = $1 AND city_id = $2 FOR UPDATE`, userID, cityID).
			Scan(&before.ID, &before.Email, &before.Role, &before.FeedIDs, &before.Disabled, &locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts.users SET role = $2, feed_ids = $3, disabled = $4 WHERE id = $1`,
			userID, role, feedIDs, disabled); err != nil {
			return err
		}
		if disabled {
			_, err = tx.Exec(ctx, `DELETE FROM accounts.sessions WHERE user_id = $1`, userID)
		}
		return err
	})
	return before, err
}

// ResetUserPassword gives a city's user a new random password, ends their sessions and returns the email and the
// password once. ErrNotFound if the city has no such user.
func (m *Module) ResetUserPassword(ctx context.Context, cityID, userID string) (string, string, error) {
	var email string
	err := m.pool.QueryRow(ctx, `SELECT email FROM accounts.users WHERE id = $1 AND city_id = $2`, userID, cityID).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	password := randomPassword()
	if err := m.setPassword(ctx, `id = $2`, userID, hashPassword(password)); err != nil {
		return "", "", err
	}
	return email, password, nil
}

// FeedHistory returns the newest audit rows for one feed, newest first.
func (m *Module) FeedHistory(ctx context.Context, cityID, feedID string, limit int) ([]HistoryEntry, error) {
	return m.history(ctx, `city_id = $1 AND feed_id = $2`, limit, cityID, feedID)
}

// AccountHistory returns the newest audit rows about accounts rather than any one feed, newest first.
func (m *Module) AccountHistory(ctx context.Context, cityID string, limit int) ([]HistoryEntry, error) {
	return m.history(ctx, `city_id = $1 AND feed_id IS NULL`, limit, cityID)
}

func (m *Module) history(ctx context.Context, where string, limit int, args ...any) ([]HistoryEntry, error) {
	args = append(args, limit)
	rows, err := m.pool.Query(ctx, `SELECT at, actor, action, subject, details::text FROM accounts.audit
		WHERE `+where+` ORDER BY at DESC LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var e HistoryEntry
		var subject string
		if err := rows.Scan(&e.At, &e.User, &e.Action, &subject, &e.Details); err != nil {
			return nil, err
		}
		if subject != "" {
			e.Target = &subject
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
