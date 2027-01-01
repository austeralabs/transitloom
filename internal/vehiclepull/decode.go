// Package vehiclepull reads full vehicle snapshots from agency APIs.
package vehiclepull

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/austeralabs/transitloom/internal/realtime"
)

// MaxSnapshotBytes applies to the decompressed response.
const MaxSnapshotBytes = 5 << 20

var (
	ErrInvalidSnapshot    = errors.New("invalid vehicle snapshot")
	ErrSnapshotTooLarge   = errors.New("vehicle snapshot exceeds the size limit")
	ErrNoCurrentPositions = errors.New("all vehicle positions are outside the time window")
)

// Stats counts measurements before and after filtering, then the matching decisions about the resulting list.
type Stats struct {
	Total     int `json:"total"`
	Valid     int `json:"valid"`
	Stale     int `json:"stale"`
	Future    int `json:"future"`
	Matched   int `json:"matched"`
	Uncertain int `json:"uncertain"`
	Unmatched int `json:"unmatched"`
	OffDuty   int `json:"offDuty"`
}

// CountDecisions replaces the matching totals with those of the given list.
func (s *Stats) CountDecisions(positions []realtime.Vehicle) {
	s.Matched, s.Uncertain, s.Unmatched, s.OffDuty = 0, 0, 0, 0
	for _, v := range positions {
		switch v.MatchStatus {
		case realtime.Matched:
			s.Matched++
		case realtime.Unmatched:
			s.Unmatched++
		case realtime.OffDuty:
			s.OffDuty++
		default:
			s.Uncertain++
		}
	}
}

// Matcher prepares positions without updating the public GPS store.
type Matcher interface {
	Prepare(context.Context, string, []realtime.VehicleReport, time.Time) ([]realtime.Vehicle, error)
	PrepareFleet(context.Context, string, []realtime.VehicleReport, time.Time, map[string]realtime.Vehicle) ([]realtime.Vehicle, error)
}

// PrepareFleetSnapshot decodes and matches an agency list without publishing it. previous holds the last vehicles
// matched against the same schedule, by ID.
func PrepareFleetSnapshot(ctx context.Context, matcher Matcher, zipPath string, body []byte, received time.Time, previous map[string]realtime.Vehicle) ([]realtime.Vehicle, Stats, error) {
	positions, stats, err := prepareSnapshot(ctx, body, received, func(reports []realtime.VehicleReport) ([]realtime.Vehicle, error) {
		return matcher.PrepareFleet(ctx, zipPath, reports, received, previous)
	})
	stats.CountDecisions(positions)
	return positions, stats, err
}

// PrepareSnapshot preserves the original stateless matcher for pilot comparisons.
func PrepareSnapshot(ctx context.Context, matcher Matcher, zipPath string, body []byte, received time.Time) ([]realtime.Vehicle, Stats, error) {
	positions, stats, err := prepareSnapshot(ctx, body, received, func(reports []realtime.VehicleReport) ([]realtime.Vehicle, error) {
		return matcher.Prepare(ctx, zipPath, reports, received)
	})
	for _, v := range positions {
		if v.TripID != "" {
			stats.Matched++
		}
	}
	return positions, stats, err
}

// The same clock reading validates and matches the list.
func prepareSnapshot(ctx context.Context, body []byte, received time.Time, match func([]realtime.VehicleReport) ([]realtime.Vehicle, error)) ([]realtime.Vehicle, Stats, error) {
	if err := ctx.Err(); err != nil {
		return nil, Stats{}, err
	}
	reports, stats, err := DecodeSnapshot(body, received)
	if err != nil {
		return nil, stats, err
	}
	if len(reports) == 0 {
		if err := ctx.Err(); err != nil {
			return nil, stats, err
		}
		return []realtime.Vehicle{}, stats, nil
	}
	positions, err := match(reports)
	if err != nil {
		return nil, stats, err
	}
	if len(positions) != stats.Valid {
		return nil, stats, ErrInvalidSnapshot
	}
	return positions, stats, nil
}

// DecodeSnapshot returns a complete list or no reports. Only an explicit empty array clears a fleet.
func DecodeSnapshot(body []byte, now time.Time) ([]realtime.VehicleReport, Stats, error) {
	if len(body) > MaxSnapshotBytes {
		return nil, Stats{}, ErrSnapshotTooLarge
	}
	if !utf8.Valid(body) {
		return nil, Stats{}, ErrInvalidSnapshot
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var reports []realtime.VehicleReport
	var stats Stats
	err := readObject(dec, func(key string) error {
		if key != "vehicles" {
			return dec.Decode(new(json.RawMessage))
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
			return ErrInvalidSnapshot
		}
		reports = []realtime.VehicleReport{}
		seen := make(map[string]bool)
		for dec.More() {
			if stats.Total >= realtime.MaxVehiclesPerFeed {
				return ErrSnapshotTooLarge
			}
			r, err := readReport(dec)
			if err != nil || seen[r.ID] {
				return ErrInvalidSnapshot
			}
			seen[r.ID] = true
			stats.Total++
			switch {
			case now.Sub(*r.RecordedAt) > realtime.StaleAfter:
				stats.Stale++
			case r.RecordedAt.Sub(now) > realtime.MaxFutureSkew:
				stats.Future++
			default:
				reports = append(reports, r)
			}
		}
		_, err := dec.Token()
		return err
	})
	if errors.Is(err, ErrSnapshotTooLarge) {
		return nil, Stats{}, err
	}
	if err != nil || reports == nil {
		return nil, Stats{}, ErrInvalidSnapshot
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, Stats{}, ErrInvalidSnapshot
	}
	stats.Valid = len(reports)
	if stats.Total > 0 && stats.Valid == 0 {
		return nil, stats, ErrNoCurrentPositions
	}
	return reports, stats, nil
}

// Go's RFC3339 parser also accepts single-digit hours, comma fractions and offsets like +24:00.
var timestampFormat = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func readReport(dec *json.Decoder) (realtime.VehicleReport, error) {
	var r realtime.VehicleReport
	var lat, lon *float64
	var recorded string
	var speed, bearing, status json.RawMessage
	err := readObject(dec, func(key string) error {
		switch key {
		case "id":
			return dec.Decode(&r.ID)
		case "latitude":
			return dec.Decode(&lat)
		case "longitude":
			return dec.Decode(&lon)
		case "recordedAt":
			return dec.Decode(&recorded)
		case "line":
			return dec.Decode(&r.Line)
		case "tripId":
			return dec.Decode(&r.TripID)
		case "serviceStatus":
			return dec.Decode(&status)
		case "speedKmh":
			return dec.Decode(&speed)
		case "bearing":
			return dec.Decode(&bearing)
		default:
			return dec.Decode(new(json.RawMessage))
		}
	})
	if err != nil || lat == nil || lon == nil || strings.TrimSpace(r.ID) != r.ID ||
		!realtime.ValidPosition(r.ID, *lat, *lon) || !timestampFormat.MatchString(recorded) {
		return r, ErrInvalidSnapshot
	}
	at, err := time.Parse(time.RFC3339, recorded)
	if err != nil {
		return r, ErrInvalidSnapshot
	}
	r.Latitude, r.Longitude, r.RecordedAt = *lat, *lon, &at
	r.SpeedKmh = motion(speed, realtime.MaxSpeedKmh)
	r.Bearing = motion(bearing, realtime.MaxBearing)
	r.ServiceStatus = serviceStatus(status)
	return r, nil
}

// Keep the position even when the provider's duty flag cannot be trusted.
func serviceStatus(raw json.RawMessage) string {
	if len(raw) == 0 {
		return realtime.ServiceUnknown
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		switch value {
		case realtime.ServiceUnknown, realtime.InService, realtime.OutOfService:
			return value
		}
	}
	return "invalid"
}

func motion(raw json.RawMessage, limit float64) *float32 {
	var value *float64
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil || value == nil || *value < 0 || *value > limit {
		return nil
	}
	v := float32(*value)
	return &v
}

// Reject duplicate keys instead of letting a later value silently replace the list or an identity.
func readObject(dec *json.Decoder, read func(string) error) error {
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ErrInvalidSnapshot
	}
	seen := make(map[string]bool)
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || seen[key] {
			return ErrInvalidSnapshot
		}
		seen[key] = true
		if err := read(key); err != nil {
			return err
		}
	}
	_, err := dec.Token()
	return err
}
