package realtime

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"
)

// field is one decoded Protocol Buffers field: varint and fixed32 values in v, length-delimited ones in b.
type field struct {
	num, wire int
	v         uint64
	b         []byte
}

func decode(t *testing.T, b []byte) []field {
	t.Helper()
	var out []field
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			t.Fatal("bad tag")
		}
		b = b[n:]
		f := field{num: int(key >> 3), wire: int(key & 7)}
		switch f.wire {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				t.Fatal("bad varint")
			}
			f.v, b = v, b[n:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || uint64(len(b)-n) < l {
				t.Fatal("bad length")
			}
			f.b, b = b[n:n+int(l)], b[n+int(l):]
		case 5:
			if len(b) < 4 {
				t.Fatal("short fixed32")
			}
			f.v, b = uint64(binary.LittleEndian.Uint32(b[:4])), b[4:]
		default:
			t.Fatalf("wire type %d", f.wire)
		}
		out = append(out, f)
	}
	return out
}

func find(t *testing.T, fs []field, num int) field {
	t.Helper()
	for _, f := range fs {
		if f.num == num {
			return f
		}
	}
	t.Fatalf("field %d missing", num)
	return field{}
}

func findAll(fs []field, num int) []field {
	var out []field
	for _, f := range fs {
		if f.num == num {
			out = append(out, f)
		}
	}
	return out
}

func text(t *testing.T, fs []field, num int) string { return string(find(t, fs, num).b) }

// translatedText reads a TranslatedString's first translation text.
func translatedText(t *testing.T, fs []field, num int) string {
	t.Helper()
	container := decode(t, find(t, fs, num).b)
	return text(t, decode(t, find(t, container, 1).b), 1)
}

func TestFeedMessageHeaderAlertAndVehicle(t *testing.T) {
	now := time.Date(2026, 11, 25, 3, 12, 0, 0, time.UTC)
	ends := now.Add(time.Hour)
	bearing, speed, delay := float32(90), float32(10), -120
	b := WriteFeedMessage(now,
		[]Alert{{ID: "a1", Title: "Bridge closed", Description: "Use line 2", Effect: "detour", RouteID: "R1", StopID: "S1", CreatedAt: now.Add(-time.Hour), EndsAt: &ends}},
		[]Vehicle{{
			ID: "35-104", Latitude: 38.4189, Longitude: 27.1287, Bearing: &bearing, SpeedMetersPerSecond: &speed, Timestamp: now,
			RouteID: "R1", TripID: "T1", CurrentStopSequence: 1, CurrentStopID: "S1", DelaySeconds: &delay,
			StopUpdates: []StopTimeUpdate{{StopSequence: 1, StopID: "S1", DelaySeconds: -120}, {StopSequence: 2, StopID: "S2", DelaySeconds: -120}},
		}})

	if b[0] != 0x0A {
		t.Fatalf("first byte %x, want the header field tag 0x0A", b[0])
	}
	msg := decode(t, b)
	header := decode(t, find(t, msg, 1).b)
	if text(t, header, 1) != "2.0" || find(t, header, 2).v != 0 || find(t, header, 3).v != uint64(now.Unix()) {
		t.Fatalf("header %v", header)
	}

	entities := findAll(msg, 2)
	if len(entities) != 3 {
		t.Fatalf("entities %d, want alert, position and trip update", len(entities))
	}

	alertEntity := decode(t, entities[0].b)
	if text(t, alertEntity, 1) != "tl-alert-a1" {
		t.Fatalf("alert id %q", text(t, alertEntity, 1))
	}
	alert := decode(t, find(t, alertEntity, 5).b)
	period := decode(t, find(t, alert, 1).b)
	if find(t, period, 1).v != uint64(now.Add(-time.Hour).Unix()) || find(t, period, 2).v != uint64(ends.Unix()) {
		t.Fatalf("active period %v", period)
	}
	selector := decode(t, find(t, alert, 5).b)
	if text(t, selector, 2) != "R1" || text(t, selector, 5) != "S1" {
		t.Fatalf("selector %v", selector)
	}
	if find(t, alert, 6).v != 1 || find(t, alert, 7).v != 4 {
		t.Fatalf("cause/effect %v", alert)
	}
	if translatedText(t, alert, 10) != "Bridge closed" || translatedText(t, alert, 11) != "Use line 2" {
		t.Fatal("alert texts")
	}

	vehicleEntity := decode(t, entities[1].b)
	if text(t, vehicleEntity, 1) != "tl-vp-35-104" {
		t.Fatalf("position id %q", text(t, vehicleEntity, 1))
	}
	vp := decode(t, find(t, vehicleEntity, 4).b)
	trip := decode(t, find(t, vp, 1).b)
	if text(t, trip, 1) != "T1" || text(t, trip, 5) != "R1" {
		t.Fatalf("trip descriptor %v", trip)
	}
	pos := decode(t, find(t, vp, 2).b)
	if math.Float32frombits(uint32(find(t, pos, 1).v)) != float32(38.4189) ||
		math.Float32frombits(uint32(find(t, pos, 2).v)) != float32(27.1287) ||
		math.Float32frombits(uint32(find(t, pos, 3).v)) != 90 ||
		math.Float32frombits(uint32(find(t, pos, 5).v)) != 10 {
		t.Fatalf("position %v", pos)
	}
	if find(t, vp, 3).v != 1 || text(t, vp, 7) != "S1" || find(t, vp, 5).v != uint64(now.Unix()) {
		t.Fatal("stop sequence, stop or timestamp")
	}
	if text(t, decode(t, find(t, vp, 8).b), 1) != "35-104" {
		t.Fatal("vehicle descriptor")
	}

	tripEntity := decode(t, entities[2].b)
	if text(t, tripEntity, 1) != "tl-tu-35-104" {
		t.Fatalf("trip update id %q", text(t, tripEntity, 1))
	}
	tu := decode(t, find(t, tripEntity, 3).b)
	updates := findAll(tu, 2)
	if len(updates) != 2 {
		t.Fatalf("stop time updates %d", len(updates))
	}
	first := decode(t, updates[0].b)
	if find(t, first, 1).v != 1 || text(t, first, 4) != "S1" {
		t.Fatalf("first update %v", first)
	}
	if got := int64(find(t, decode(t, find(t, first, 2).b), 1).v); got != -120 {
		t.Fatalf("negative delay decoded as %d", got)
	}
	if got := int64(find(t, tu, 5).v); got != -120 {
		t.Fatalf("trip delay %d", got)
	}
}

func TestWholeFeedAlertSelectsEveryMode(t *testing.T) {
	b := WriteFeedMessage(time.Unix(1, 0), []Alert{{ID: "a", Title: "Strike", Effect: "no_service", CreatedAt: time.Unix(1, 0)}}, nil)
	alert := decode(t, find(t, decode(t, find(t, decode(t, b), 2).b), 5).b)
	var types []uint64
	for _, sel := range findAll(alert, 5) {
		types = append(types, find(t, decode(t, sel.b), 3).v)
	}
	if want := []uint64{0, 1, 2, 3, 4, 5, 6, 7, 11, 12}; !equal(types, want) {
		t.Fatalf("route types %v", types)
	}
	if find(t, alert, 7).v != 1 {
		t.Fatal("no_service effect")
	}
}

func TestAppendEntitiesKeepsUpstreamAsPrefix(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	upstream := WriteFeedMessage(now, nil, []Vehicle{{ID: "u", Latitude: 1, Longitude: 2, Timestamp: now}})

	if out := AppendEntities(upstream, nil, nil); !bytes.Equal(out, upstream) {
		t.Fatal("nothing to append must return the upstream unchanged")
	}

	out := AppendEntities(upstream, []Alert{{ID: "a", Title: "Late", CreatedAt: now}}, nil)
	if !bytes.HasPrefix(out, upstream) {
		t.Fatal("upstream bytes are not a prefix")
	}
	entities := findAll(decode(t, out), 2)
	if len(entities) != 2 || text(t, decode(t, entities[1].b), 1) != "tl-alert-a" {
		t.Fatalf("entities after append: %d", len(entities))
	}
}

func TestOnlyKeepsOneKindOfASharedEntityAndRefusesOtherBytes(t *testing.T) {
	var entity, msg pbuf
	entity.str(1, "both")
	entity.bytes(3, []byte{0x20, 0x01})
	entity.bytes(4, []byte{0x28, 0x01})
	msg.bytes(1, []byte{0x08, 0x01})
	msg.bytes(2, entity.b)

	out, ok := Only(msg.b, VehiclePositions)
	if !ok {
		t.Fatal("refused a valid message")
	}
	kept := decode(t, find(t, decode(t, out), 2).b)
	if len(kept) != 2 || text(t, kept, 1) != "both" || kept[1].num != 4 {
		t.Fatalf("entity fields %+v", kept)
	}
	if out, ok = Only(msg.b, Alerts); !ok || len(findAll(decode(t, out), 2)) != 0 {
		t.Fatal("kept an entity without alerts")
	}
	for _, bad := range [][]byte{nil, []byte("<html>not found</html>"), msg.b[:len(msg.b)-1]} {
		if _, ok := Only(bad, Alerts); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestFeedMessageAndOnlyOmitUnmatchedTripData(t *testing.T) {
	store, _, path := newTestStore(t)
	accepted, matched := store.Upsert("feed", path, []VehicleReport{
		report("no-trip", 38.4189, 27.1287),
		tripReport("bad-trip", "unknown", 38.4189, 27.1287),
		tripReport("good-trip", "T1", 38.4189, 27.1287),
	})
	if accepted != 3 || matched != 1 {
		t.Fatalf("accepted %d matched %d, want 3 and 1", accepted, matched)
	}

	raw := WriteFeedMessage(t0, nil, store.ForSchedule("feed", path))
	entities := findAll(decode(t, raw), 2)
	if len(entities) != 4 {
		t.Fatalf("entities %d, want 3 positions and 1 trip update", len(entities))
	}

	byID := map[string][]field{}
	for _, e := range entities {
		fs := decode(t, e.b)
		byID[text(t, fs, 1)] = fs
	}
	for _, id := range []string{"no-trip", "bad-trip"} {
		if _, exists := byID["tl-tu-"+id]; exists {
			t.Fatalf("unexpected trip update for %s", id)
		}
		vpEntity, exists := byID["tl-vp-"+id]
		if !exists {
			t.Fatalf("missing vehicle position for %s", id)
		}
		vp := decode(t, find(t, vpEntity, 4).b)
		if len(findAll(vp, 1)) != 0 {
			t.Fatalf("%s leaked a trip descriptor: %+v", id, vp)
		}
		if len(findAll(vp, 3)) != 0 || len(findAll(vp, 7)) != 0 {
			t.Fatalf("%s leaked stop fields: %+v", id, vp)
		}
	}

	goodVP := decode(t, find(t, byID["tl-vp-good-trip"], 4).b)
	goodTrip := decode(t, find(t, goodVP, 1).b)
	if text(t, goodTrip, 1) != "T1" || find(t, goodVP, 3).v != 1 || text(t, goodVP, 7) != "S1" {
		t.Fatalf("good-trip vehicle position: %+v", goodVP)
	}
	if _, exists := byID["tl-tu-good-trip"]; !exists {
		t.Fatal("missing trip update for good-trip")
	}

	onlyVP, ok := Only(raw, VehiclePositions)
	if !ok || len(findAll(decode(t, onlyVP), 2)) != 3 {
		t.Fatalf("Only(VehiclePositions): ok=%v entities=%d", ok, len(findAll(decode(t, onlyVP), 2)))
	}
	onlyTU, ok := Only(raw, TripUpdates)
	if !ok {
		t.Fatal("Only(TripUpdates) failed")
	}
	tuEntities := findAll(decode(t, onlyTU), 2)
	if len(tuEntities) != 1 || text(t, decode(t, tuEntities[0].b), 1) != "tl-tu-good-trip" {
		t.Fatalf("Only(TripUpdates) unexpected entities: %d", len(tuEntities))
	}

	// A feed with only unmatched vehicles emits positions without trip updates.
	unmatchedOnly := NewStore(func() time.Time { return t0 })
	unmatchedOnly.Upsert("feed", path, []VehicleReport{
		{ID: "plain", Latitude: 38.4189, Longitude: 27.1287},
		tripReport("bad", "unknown", 38.4189, 27.1287),
	})
	rawUnmatched := WriteFeedMessage(t0, nil, unmatchedOnly.ForSchedule("feed", path))
	tuEmpty, ok := Only(rawUnmatched, TripUpdates)
	if !ok || len(findAll(decode(t, tuEmpty), 2)) != 0 {
		t.Fatalf("unmatched feed produced trip updates: ok=%v", ok)
	}
	vpOnly, ok := Only(rawUnmatched, VehiclePositions)
	if !ok || len(findAll(decode(t, vpOnly), 2)) != 2 {
		t.Fatalf("unmatched feed lost vehicle positions: ok=%v", ok)
	}
	plainVP := decode(t, find(t, decode(t, findAll(decode(t, vpOnly), 2)[1].b), 4).b)
	if len(findAll(plainVP, 1)) != 0 || len(findAll(plainVP, 3)) != 0 || len(findAll(plainVP, 7)) != 0 {
		t.Fatalf("plain vehicle leaked trip or stop fields: %+v", plainVP)
	}
}

func equal(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestGPSZeroStopSequenceSurvivesPublication(t *testing.T) {
	v := Vehicle{ID: "bus", TripID: "scheduled", CurrentStopID: "first", CurrentStopSequence: 0, CurrentStatus: "STOPPED_AT"}
	pos := decode(t, encodeVehiclePosition(v))
	if find(t, pos, 3).v != 0 || find(t, pos, 4).v != 1 {
		t.Fatal("missing sequence zero or stopped status")
	}
	pos = decode(t, encodeVehiclePosition(positionOnly(v)))
	if len(findAll(pos, 3))+len(findAll(pos, 4))+len(findAll(pos, 7)) != 0 {
		t.Fatal("invented stop on an unmatched position")
	}
}
