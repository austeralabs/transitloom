package realtime

import (
	"math"
	"strconv"
)

// An ID can name the wrong run even if the vehicle is close to a stop
// and within the time window. Check the trip against dispatch independently.
func (s *batchMatcher) departureConfirmed(c tripCandidate, r GPSContext) bool {
	t := c.trip
	if r.ScheduleRelationship != "" && r.ScheduleRelationship != "SCHEDULED" {
		return false
	}
	if r.StartDate != "" && strconv.Itoa(c.day) != r.StartDate {
		return false
	}
	if r.StartTime != "" && (len(r.StartTime) > 9 || t.stops[0].scheduled < 0 || parseClock(r.StartTime) != t.first) {
		return false
	}
	if r.DirectionID != nil && (*r.DirectionID < 0 || *r.DirectionID > 1 || t.direction != strconv.Itoa(*r.DirectionID)) {
		return false
	}
	active := s.servicesOn(c.day)
	for _, other := range s.byRoute[t.routeID] {
		if other == t || !active[other.serviceID] {
			continue
		}
		// For multiple runs, the identifier alone cannot corroborate a departure.
		if r.StartTime == "" || r.StartDate == "" {
			return false
		}
		if other.first == t.first && (r.DirectionID == nil || other.direction == "" || other.direction == t.direction) {
			return false
		}
	}
	if r.StartTime != "" && r.StartDate != "" {
		return true
	}
	// A run of the adjacent service day can be on the road at the same moment,
	// such as Friday's 24:00 and Saturday's 00:03 departures.
	date := civil(c.day)
	for _, offset := range [...]int{-1, 1} {
		clock := c.clock - offset*secondsPerDay
		adjacent := s.servicesOn(dayKey(date.AddDate(0, 0, offset)))
		for _, other := range s.byRoute[t.routeID] {
			if !adjacent[other.serviceID] || len(other.stops) == 0 {
				continue
			}
			if clock >= other.first-earlyWindow && clock <= other.last+lateWindow {
				return false
			}
		}
	}
	return true
}

// The nearest stop may be behind a moving vehicle. A reported next stop
// must belong to this very visit or the next leg, even on circular routes.
func (s *batchMatcher) assignPublic(v *Vehicle, r GPSContext, c tripCandidate) {
	if !s.departureConfirmed(c, r) {
		return
	}
	moving := r.CurrentStatus == "IN_TRANSIT_TO" || r.CurrentStatus == "INCOMING_AT"
	if r.CurrentStatus != "" && !moving && r.CurrentStatus != "STOPPED_AT" {
		return
	}
	if r.CurrentStatus != "" && r.StopID == "" && r.CurrentStopSequence == nil {
		return
	}
	matches := func(st stopTime) bool {
		return (r.StopID == "" || r.StopID == st.stopID) && (r.CurrentStopSequence == nil || *r.CurrentStopSequence == st.sequence)
	}
	delay := c.lateness(v)
	if !matches(c.stop()) {
		if !moving || c.index+1 >= len(c.trip.stops) {
			return
		}
		c.index++
		if !matches(c.stop()) || !c.stop().hasCoord || c.stop().scheduled < 0 {
			return
		}
	}
	if r.CurrentStatus == "STOPPED_AT" && c.distance > 250 {
		return
	}
	v.ServiceDay = c.day
	v.CurrentStatus = r.CurrentStatus
	s.assign(v, c, false)
	// A vehicle travelling to the next stop has not yet arrived. Estimate
	// its delay along the leg instead of using the next departure as "now".
	if moving {
		seconds := int(math.Round(delay))
		v.DelaySeconds = &seconds
		for i := range v.StopUpdates {
			v.StopUpdates[i].DelaySeconds = seconds
		}
	}
}
