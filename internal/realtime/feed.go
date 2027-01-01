package realtime

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"time"
)

// WriteFeedMessage returns a full GTFS-Realtime FeedMessage (v2.0) holding the alerts and vehicles.
func WriteFeedMessage(now time.Time, alerts []Alert, vehicles []Vehicle) []byte {
	var header pbuf
	header.str(1, "2.0")
	header.varint(2, 0) // incrementality FULL_DATASET
	header.varint(3, unixSeconds(now))

	var msg pbuf
	msg.bytes(1, header.b)
	appendEntities(&msg, alerts, vehicles)
	return msg.b
}

// Kind is one kind of live data: the number of the FeedEntity field that holds it.
type Kind int

const (
	TripUpdates      Kind = 3
	VehiclePositions Kind = 4
	Alerts           Kind = 5
)

// Only returns the FeedMessage with one kind of live data left in it, or false when msg is not a FeedMessage.
func Only(msg []byte, kind Kind) ([]byte, bool) {
	out := pbuf{b: make([]byte, 0, len(msg))}
	ok := eachField(msg, func(field int, raw, value []byte) bool {
		if field != 2 {
			out.b = append(out.b, raw...)
			return true
		}
		var entity pbuf
		found := false
		ok := eachField(value, func(field int, raw, _ []byte) bool {
			switch k := Kind(field); {
			case k == kind:
				found = true
			case k == TripUpdates || k == VehiclePositions || k == Alerts:
				return true
			}
			entity.b = append(entity.b, raw...)
			return true
		})
		if found {
			out.bytes(2, entity.b)
		}
		return ok
	})
	return out.b, ok && len(msg) > 0
}

// eachField calls fn with each field of a message: its number, its bytes with the tag, and the content of a
// length-delimited one. It returns false when the bytes are not a message or fn does.
func eachField(b []byte, fn func(field int, raw, value []byte) bool) bool {
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 || tag>>3 == 0 {
			return false
		}
		var value []byte
		size := 0
		switch tag & 7 {
		case 0:
			if _, size = binary.Uvarint(b[n:]); size <= 0 {
				return false
			}
		case 1:
			size = 8
		case 2:
			length, m := binary.Uvarint(b[n:])
			if m <= 0 || length > uint64(len(b)-n-m) {
				return false
			}
			size = m + int(length)
			value = b[n+m : n+size]
		case 5:
			size = 4
		default:
			return false
		}
		if n+size > len(b) || !fn(int(tag>>3), b[:n+size], value) {
			return false
		}
		b = b[n+size:]
	}
	return true
}

// AppendEntities adds the alerts and vehicles after an upstream FeedMessage's entities. The upstream bytes stay a prefix.
func AppendEntities(upstream []byte, alerts []Alert, vehicles []Vehicle) []byte {
	if len(alerts) == 0 && len(vehicles) == 0 {
		return upstream
	}
	out := pbuf{b: append(make([]byte, 0, len(upstream)+512), upstream...)}
	appendEntities(&out, alerts, vehicles)
	return out.b
}

// Entity IDs carry a prefix so consumers can tell our entities from the upstream's.
func appendEntities(msg *pbuf, alerts []Alert, vehicles []Vehicle) {
	for _, a := range alerts {
		var e pbuf
		e.str(1, "tl-alert-"+a.ID)
		e.bytes(5, encodeAlert(a))
		msg.bytes(2, e.b)
	}
	for _, v := range vehicles {
		var p pbuf
		p.str(1, "tl-vp-"+v.ID)
		p.bytes(4, encodeVehiclePosition(v))
		msg.bytes(2, p.b)

		if v.TripID != "" && len(v.StopUpdates) > 0 {
			var t pbuf
			t.str(1, "tl-tu-"+v.ID)
			t.bytes(3, encodeTripUpdate(v))
			msg.bytes(2, t.b)
		}
	}
}

func encodeAlert(a Alert) []byte {
	var w pbuf

	var period pbuf
	period.varint(1, unixSeconds(a.CreatedAt))
	if a.EndsAt != nil {
		period.varint(2, unixSeconds(*a.EndsAt))
	}
	w.bytes(1, period.b)

	if a.RouteID != "" || a.StopID != "" {
		var sel pbuf
		if a.RouteID != "" {
			sel.str(2, a.RouteID)
		}
		if a.StopID != "" {
			sel.str(5, a.StopID)
		}
		w.bytes(5, sel.b)
	} else {
		// Every standard GTFS mode, so consumers match all routes without knowing the agency_id.
		for _, routeType := range []uint64{0, 1, 2, 3, 4, 5, 6, 7, 11, 12} {
			var sel pbuf
			sel.varint(3, routeType)
			w.bytes(5, sel.b)
		}
	}

	w.varint(6, 1) // UNKNOWN_CAUSE
	w.varint(7, effect(a.Effect))
	w.bytes(10, translated(a.Title))
	if strings.TrimSpace(a.Description) != "" {
		w.bytes(11, translated(a.Description))
	}
	return w.b
}

func effect(e string) uint64 {
	switch e {
	case "no_service":
		return 1
	case "reduced_service":
		return 2
	case "delays":
		return 3
	case "detour":
		return 4
	case "modified_service":
		return 6
	default:
		return 8 // UNKNOWN_EFFECT
	}
}

func translated(text string) []byte {
	var t pbuf
	t.str(1, text)
	var c pbuf
	c.bytes(1, t.b)
	return c.b
}

func encodeVehiclePosition(v Vehicle) []byte {
	var w pbuf
	if v.TripID != "" || v.RouteID != "" {
		w.bytes(1, tripDescriptor(v))
	}

	var pos pbuf
	pos.float(1, float32(v.Latitude))
	pos.float(2, float32(v.Longitude))
	if v.Bearing != nil {
		pos.float(3, *v.Bearing)
	}
	if v.SpeedMetersPerSecond != nil {
		pos.float(5, *v.SpeedMetersPerSecond)
	}
	w.bytes(2, pos.b)

	// A scheduled first stop can have sequence zero. Position-only
	// reports have neither a trip nor a stop and must omit the field.
	if v.CurrentStopSequence > 0 || (v.CurrentStopSequence == 0 && v.TripID != "" && v.CurrentStopID != "") {
		w.varint(3, uint64(v.CurrentStopSequence))
	}
	switch v.CurrentStatus {
	case "INCOMING_AT":
		w.varint(4, 0)
	case "STOPPED_AT":
		w.varint(4, 1)
	case "IN_TRANSIT_TO":
		w.varint(4, 2)
	}
	w.varint(5, unixSeconds(v.Timestamp))
	if v.CurrentStopID != "" {
		w.str(7, v.CurrentStopID)
	}
	w.bytes(8, vehicleDescriptor(v.ID))
	return w.b
}

func encodeTripUpdate(v Vehicle) []byte {
	var w pbuf
	w.bytes(1, tripDescriptor(v))

	for _, s := range v.StopUpdates {
		var event pbuf
		event.int32(1, s.DelaySeconds)

		var stu pbuf
		stu.varint(1, uint64(s.StopSequence))
		stu.bytes(2, event.b) // arrival
		stu.bytes(3, event.b) // departure
		stu.str(4, s.StopID)
		w.bytes(2, stu.b)
	}

	w.bytes(3, vehicleDescriptor(v.ID))
	w.varint(4, unixSeconds(v.Timestamp))
	if v.DelaySeconds != nil {
		w.int32(5, *v.DelaySeconds)
	}
	return w.b
}

func tripDescriptor(v Vehicle) []byte {
	var w pbuf
	if v.TripID != "" {
		w.str(1, v.TripID)
		if v.ServiceDay != 0 {
			w.str(3, strconv.Itoa(v.ServiceDay)) // start_date, including overnight trips
		}
	}
	if v.RouteID != "" {
		w.str(5, v.RouteID)
	}
	return w.b
}

func vehicleDescriptor(id string) []byte {
	var w pbuf
	w.str(1, id)
	w.str(2, id)
	return w.b
}

func unixSeconds(t time.Time) uint64 {
	if s := t.Unix(); s > 0 {
		return uint64(s)
	}
	return 0
}

// pbuf appends Protocol Buffers fields to b.
type pbuf struct{ b []byte }

func (w *pbuf) tag(field int, wire uint64) {
	w.b = binary.AppendUvarint(w.b, (uint64(field)<<3)|wire)
}

func (w *pbuf) varint(field int, v uint64) {
	w.tag(field, 0)
	w.b = binary.AppendUvarint(w.b, v)
}

// int32 writes a negative value sign-extended to 64 bits, as protobuf does.
func (w *pbuf) int32(field int, v int) {
	w.varint(field, uint64(int64(v)))
}

func (w *pbuf) float(field int, v float32) {
	w.tag(field, 5)
	w.b = binary.LittleEndian.AppendUint32(w.b, math.Float32bits(v))
}

func (w *pbuf) bytes(field int, p []byte) {
	w.tag(field, 2)
	w.b = binary.AppendUvarint(w.b, uint64(len(p)))
	w.b = append(w.b, p...)
}

func (w *pbuf) str(field int, s string) {
	w.bytes(field, []byte(s))
}
