package publishing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/platform/ids"
)

// Alert is something an operator should look at. CityID is "" for messages about the install itself.
type Alert struct {
	ID      string
	CityID  string
	At      time.Time
	Message string
}

// serverLabel names the install in messages that belong to no one city.
const serverLabel = "Server"

// Raise stores messages about a city and sends them to the alert webhook, if one is set.
func (m *Module) Raise(ctx context.Context, cityID, label string, messages []string) error {
	return m.raise(ctx, cityID, label, messages)
}

// RaiseInstall stores messages about the install itself, which the panel of every city shows.
func (m *Module) RaiseInstall(ctx context.Context, messages []string) error {
	return m.raise(ctx, "", serverLabel, messages)
}

func (m *Module) raise(ctx context.Context, cityID, label string, messages []string) error {
	if len(messages) == 0 {
		return nil
	}
	var city *string
	if cityID != "" {
		city = &cityID
	}
	now := time.Now().UTC()
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, msg := range messages {
		if _, err := tx.Exec(ctx, `INSERT INTO publishing.alerts (id, city_id, at, message) VALUES ($1, $2, $3, $4)`,
			ids.New(), city, now, msg); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	m.send(ctx, label, messages)
	return nil
}

// Recent lists the newest alerts of a city and the install, newest first.
func (m *Module) Recent(ctx context.Context, cityID string, limit int) ([]Alert, error) {
	rows, err := m.pool.Query(ctx, `SELECT id, city_id, at, message FROM publishing.alerts
		WHERE city_id = $1 OR city_id IS NULL ORDER BY at DESC, id DESC LIMIT $2`, cityID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		var a Alert
		var city *string
		if err := rows.Scan(&a.ID, &city, &a.At, &a.Message); err != nil {
			return nil, err
		}
		if city != nil {
			a.CityID = *city
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// send posts the messages to the webhook as {"text": ...}. A failure is logged: the alert is already stored.
func (m *Module) send(ctx context.Context, label string, messages []string) {
	if m.cfg.AlertWebhook == "" {
		return
	}
	host := ""
	if u, err := url.Parse(m.cfg.AlertWebhook); err == nil {
		host = u.Host
	}
	text := fmt.Sprintf("Transitloom (%s):\n- %s", label, strings.Join(messages, "\n- "))
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		slog.Error("could not encode alert", "error", err)
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.cfg.AlertWebhook, bytes.NewReader(body))
	if err != nil {
		slog.Error("alert webhook address is invalid", "host", host)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := m.webhook.Do(req)
	if err != nil {
		slog.Error("alert webhook failed", "host", host, "error", err)
		return
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		slog.Error("alert webhook returned an error status", "host", host, "status", res.StatusCode)
	}
}
