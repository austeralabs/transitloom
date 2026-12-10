package feeds

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/austeralabs/transitloom/internal/platform/ids"
)

// Alert is a live service alert shown in GTFS-Realtime and on matching routes or stops.
type Alert struct {
	ID          string
	CityID      string
	FeedID      string
	Title       string
	Description string
	// Effect is one of the values in alertEffects.
	Effect    string
	RouteID   string
	StopID    string
	CreatedAt time.Time
	EndsAt    *time.Time
}

const alertTitleMax, alertDescriptionMax = 200, 1000

var alertEffects = map[string]bool{"delays": true, "detour": true, "no_service": true, "modified_service": true}

const alertColumns = `id, city_id, feed_id, title, coalesce(description, ''), effect, coalesce(route_id, ''),
	coalesce(stop_id, ''), created_at, ends_at`

// AddAlert validates and stores an alert for a feed of the city, and returns it with its ID. The route and stop
// IDs are not checked against the feed's files here.
func (m *Module) AddAlert(ctx context.Context, a Alert) (*Alert, error) {
	now := time.Now().UTC()
	a.Title = strings.TrimSpace(a.Title)
	a.Description = strings.TrimSpace(a.Description)
	a.Effect = strings.ToLower(strings.TrimSpace(a.Effect))
	a.RouteID = strings.TrimSpace(a.RouteID)
	a.StopID = strings.TrimSpace(a.StopID)
	if a.Title == "" || utf8.RuneCountInString(a.Title) > alertTitleMax ||
		utf8.RuneCountInString(a.Description) > alertDescriptionMax || !alertEffects[a.Effect] ||
		(a.EndsAt != nil && !a.EndsAt.After(now)) {
		return nil, ErrInvalidAlert
	}

	a.ID = ids.New()
	a.CreatedAt = now
	tag, err := m.pool.Exec(ctx, `INSERT INTO feeds.service_alerts (id, city_id, feed_id, title, description, effect,
		route_id, stop_id, created_at, ends_at)
		SELECT $1, f.city_id, f.id, $4, $5, $6, $7, $8, $9, $10 FROM feeds.feeds f WHERE f.id = $3 AND f.city_id = $2`,
		a.ID, a.CityID, a.FeedID, a.Title, nilIfEmpty(a.Description), a.Effect, nilIfEmpty(a.RouteID),
		nilIfEmpty(a.StopID), a.CreatedAt, a.EndsAt)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return &a, nil
}

// RemoveAlert deletes an alert of the city.
func (m *Module) RemoveAlert(ctx context.Context, cityID, alertID string) error {
	if !ids.Valid(alertID) {
		return ErrNotFound
	}
	return m.exec(ctx, `DELETE FROM feeds.service_alerts WHERE id = $1 AND city_id = $2`, alertID, cityID)
}

// Alert returns one of the feed's alerts, ended or not; ErrNotFound when the feed has no such alert.
func (m *Module) Alert(ctx context.Context, feedID, alertID string) (*Alert, error) {
	if !ids.Valid(alertID) {
		return nil, ErrNotFound
	}
	var a Alert
	err := m.pool.QueryRow(ctx, `SELECT `+alertColumns+` FROM feeds.service_alerts WHERE feed_id = $1 AND id = $2`, feedID, alertID).
		Scan(&a.ID, &a.CityID, &a.FeedID, &a.Title, &a.Description, &a.Effect, &a.RouteID, &a.StopID, &a.CreatedAt, &a.EndsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// ActiveAlerts lists a feed's alerts that have not ended by now, newest first.
func (m *Module) ActiveAlerts(ctx context.Context, feedID string, now time.Time) ([]Alert, error) {
	return m.alerts(ctx, `feed_id = $1`, feedID, now)
}

// ActiveAlertsForCity lists the city's alerts that have not ended by now, newest first.
func (m *Module) ActiveAlertsForCity(ctx context.Context, cityID string, now time.Time) ([]Alert, error) {
	return m.alerts(ctx, `city_id = $1`, cityID, now)
}

func (m *Module) alerts(ctx context.Context, where string, arg string, now time.Time) ([]Alert, error) {
	rows, err := m.pool.Query(ctx, `SELECT `+alertColumns+` FROM feeds.service_alerts
		WHERE `+where+` AND (ends_at IS NULL OR ends_at > $2) ORDER BY created_at DESC`, arg, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.ID, &a.CityID, &a.FeedID, &a.Title, &a.Description, &a.Effect, &a.RouteID, &a.StopID,
			&a.CreatedAt, &a.EndsAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
