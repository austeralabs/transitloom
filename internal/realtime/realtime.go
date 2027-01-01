// Package realtime holds what a city knows live: service alerts, and vehicle positions pushed by the agency's
// devices and matched to trips of the published GTFS. Output is GTFS-Realtime Protocol Buffers, written by hand.
package realtime

import "time"

// Alert is a service alert for riders. Empty RouteID and StopID mean the whole feed.
type Alert struct {
	ID          string
	Title       string
	Description string
	Effect      string // no_service, reduced_service, delays, detour or modified_service; anything else is unknown
	RouteID     string
	StopID      string
	CreatedAt   time.Time
	EndsAt      *time.Time
}

// Vehicle is a position as published. Empty strings, zero sequences and nil pointers are left out of the feed.
type Vehicle struct {
	ID                   string
	Latitude             float64
	Longitude            float64
	Bearing              *float32
	SpeedMetersPerSecond *float32
	Timestamp            time.Time
	RouteID              string
	RouteLabel           string
	TripID               string
	ServiceDay           int `json:"-"` // Local GTFS service date, yyyymmdd.
	CurrentStatus        string
	CurrentStopSequence  int
	CurrentStopID        string
	CurrentStopName      string
	DelaySeconds         *int
	StopUpdates          []StopTimeUpdate

	// Private fleet decisions never enter the public GPS feed.
	MatchStatus string
	MatchMethod string
	MatchReason string
}

// StopTimeUpdate is the delay estimate for one upcoming stop of a trip.
type StopTimeUpdate struct {
	StopSequence int
	StopID       string
	DelaySeconds int
}

// GPSContext carries independent dispatch and progress information. Empty
// fields mean no evidence, never permission to infer a different departure.
type GPSContext struct {
	StartDate            string `json:"startDate,omitempty"`
	StartTime            string `json:"startTime,omitempty"`
	DirectionID          *int   `json:"directionId,omitempty"`
	ScheduleRelationship string `json:"scheduleRelationship,omitempty"`
	StopID               string `json:"stopId,omitempty"`
	CurrentStopSequence  *int   `json:"currentStopSequence,omitempty"`
	CurrentStatus        string `json:"currentStatus,omitempty"`
}

// VehicleReport is one position as an agency device pushes it.
type VehicleReport struct {
	GPSContext
	ID            string     `json:"id"`
	Latitude      float64    `json:"latitude"`
	Longitude     float64    `json:"longitude"`
	Line          string     `json:"line,omitempty"`
	TripID        string     `json:"tripId,omitempty"`
	Bearing       *float32   `json:"bearing,omitempty"`
	SpeedKmh      *float32   `json:"speedKmh,omitempty"`
	RecordedAt    *time.Time `json:"recordedAt,omitempty"`
	ServiceStatus string     `json:"-"` // Supplied separately by the GPS and agency decoders.
}
