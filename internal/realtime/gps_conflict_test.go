package realtime

import (
	"maps"
	"path/filepath"
	"testing"
	"time"
)

func TestGPSConflictingDeparturesNeedFreshConfirmation(t *testing.T) {
	files := maps.Clone(sampleGTFS)
	files["trips.txt"] += "R1,W,T2\nR1,W,T3\n"
	files["stop_times.txt"] += "T2,09:13:00,09:13:00,S1,1\nT3,09:16:00,09:16:00,S1,1\n"
	path := filepath.Join(t.TempDir(), "gtfs.zip")
	writeZip(t, path, files)
	now := t0
	store := NewStore(func() time.Time { return now })
	push := func(after time.Duration, trip, want string) {
		t.Helper()
		now = now.Add(after)
		r := report("bus", 38.4189, 27.1287)
		r.TripID = trip
		r.StartDate = "20261125"
		r.StartTime = map[string]string{"T1": "09:10:00", "T2": "09:13:00", "T3": "09:16:00"}[trip]
		accepted, matched := store.Upsert("feed", path, []VehicleReport{r})
		got := store.ForSchedule("feed", path)
		if accepted != 1 || len(got) != 1 || got[0].Timestamp != now || got[0].Latitude != r.Latitude ||
			got[0].TripID != want || (matched == 1) != (want != "") {
			t.Fatalf("reported %q, want %q, got %+v, counts %d/%d", trip, want, got, accepted, matched)
		}
		v := got[0]
		if want == "" && (v.CurrentStopID != "" || v.CurrentStopSequence != 0 || v.DelaySeconds != nil || len(v.StopUpdates) != 0) {
			t.Fatalf("conflicting trip details: %+v", v)
		}
	}
	push(0, "T1", "T1")
	push(15*time.Second, "T2", "")
	push(0, "T2", "") // Duplicate measurement cannot confirm a change.
	push(15*time.Second, "T1", "T1")
	push(15*time.Second, "T2", "")
	push(15*time.Second, "T3", "") // A third departure cannot confirm T2.
	push(15*time.Second, "T3", "T3")
	push(continuityGap+time.Second, "T1", "T1")
}

func TestGPSRejectsTripWithoutUniquePlausibleDeparture(t *testing.T) {
	for name, edit := range map[string]func(map[string]string){
		"duplicate trip ID": func(files map[string]string) {
			files["trips.txt"] += "R1,W,T1\n"
		},
		"frequency template without start time": func(files map[string]string) {
			files["frequencies.txt"] = "trip_id,start_time,end_time,headway_secs\nT1,09:10:00,10:10:00,180\n"
		},
		"still in trip window but at a stop due an hour ago": func(files map[string]string) {
			files["stop_times.txt"] = "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1,08:10:00,08:10:00,S1,1\nT1,09:20:00,09:20:00,S2,2\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			files := maps.Clone(sampleGTFS)
			edit(files)
			path := filepath.Join(t.TempDir(), "gtfs.zip")
			writeZip(t, path, files)
			store := NewStore(func() time.Time { return t0 })
			r := report("bus", 38.4189, 27.1287)
			r.TripID = "T1"
			accepted, matched := store.Upsert("feed", path, []VehicleReport{r})
			got := store.ForSchedule("feed", path)
			if accepted != 1 || matched != 0 || len(got) != 1 || got[0].ID != r.ID || got[0].TripID != "" ||
				got[0].RouteID != "" || got[0].CurrentStopID != "" || got[0].DelaySeconds != nil || len(got[0].StopUpdates) != 0 {
				t.Fatalf("expected only a position, got %+v", got)
			}
		})
	}
}

func neutralConflictSchedule(t *testing.T) (string, time.Time) {
	t.Helper()
	files := map[string]string{
		"agency.txt":   "agency_id,agency_name,agency_url,agency_timezone\nA1,Transit,https://example.invalid,UTC\n",
		"stops.txt":    "stop_id,stop_name,stop_lat,stop_lon\nST1,North Station,10.0000,20.0000\nST2,South Station,10.0100,20.0100\n",
		"routes.txt":   "route_id,route_short_name,route_long_name,route_type\nL1,10,North - South,3\nL2,20,East - West,3\n",
		"calendar.txt": "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nSVC,1,1,1,1,1,1,1,20260101,20271231\n",
		"trips.txt":    "route_id,service_id,trip_id\nL1,SVC,TRIP_A\nL1,SVC,TRIP_B\nL2,SVC,TRIP_C\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"TRIP_A,10:00:00,10:00:00,ST1,1\nTRIP_A,10:15:00,10:15:00,ST2,2\n" +
			"TRIP_B,10:03:00,10:03:00,ST1,1\nTRIP_B,10:18:00,10:18:00,ST2,2\n" +
			"TRIP_C,10:05:00,10:05:00,ST1,1\nTRIP_C,10:20:00,10:20:00,ST2,2\n",
	}
	path := filepath.Join(t.TempDir(), "neutral.zip")
	writeZip(t, path, files)
	return path, time.Date(2026, 6, 15, 10, 2, 0, 0, time.UTC)
}

func neutralReport(tripID string, at time.Time) VehicleReport {
	bearing, speed := float32(90), float32(36)
	ts := at
	return VehicleReport{
		GPSContext: GPSContext{StartDate: "20260615", StartTime: map[string]string{"TRIP_A": "10:00:00", "TRIP_B": "10:03:00", "TRIP_C": "10:05:00"}[tripID]},
		ID:         "veh-1",
		Latitude:   10.0,
		Longitude:  20.0,
		TripID:     tripID,
		Bearing:    &bearing,
		SpeedKmh:   &speed,
		RecordedAt: &ts,
	}
}

func assertPositionOnlyVehicle(t *testing.T, v Vehicle, wantTime time.Time) {
	t.Helper()
	assertUnmatchedPublic(t, v)
	if v.ID != "veh-1" || v.Latitude != 10.0 || v.Longitude != 20.0 || !v.Timestamp.Equal(wantTime) ||
		v.Bearing == nil || *v.Bearing != 90 || v.SpeedMetersPerSecond == nil ||
		v.RouteID != "" || v.RouteLabel != "" {
		t.Fatalf("expected position-only vehicle at %v, got %+v", wantTime, v)
	}
}

func TestGPSSimultaneousConflictColdStartAndRecovery(t *testing.T) {
	path, base := neutralConflictSchedule(t)

	for _, tc := range []struct {
		name      string
		sameBatch bool
		first     string
		second    string
		recover   string
	}{
		{"same batch A then B", true, "TRIP_A", "TRIP_B", "TRIP_A"},
		{"same batch B then A", true, "TRIP_B", "TRIP_A", "TRIP_A"},
		{"separate calls A then B", false, "TRIP_A", "TRIP_B", "TRIP_B"},
		{"separate calls B then A", false, "TRIP_B", "TRIP_A", "TRIP_B"},
		{"cross-route same batch A then C", true, "TRIP_A", "TRIP_C", "TRIP_C"},
		{"cross-route separate C then A", false, "TRIP_C", "TRIP_A", "TRIP_A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := base
			store := NewStore(func() time.Time { return now })

			r1, r2 := neutralReport(tc.first, now), neutralReport(tc.second, now)
			if tc.sameBatch {
				accepted, matched := store.Upsert("feed", path, []VehicleReport{r1, r2})
				if accepted != 2 || matched != 0 {
					t.Fatalf("simultaneous batch: accepted=%d matched=%d, want 2/0", accepted, matched)
				}
			} else {
				if accepted, matched := store.Upsert("feed", path, []VehicleReport{r1}); accepted != 1 || matched != 1 {
					t.Fatalf("first report: accepted=%d matched=%d, want 1/1", accepted, matched)
				}
				if accepted, matched := store.Upsert("feed", path, []VehicleReport{r2}); accepted != 1 || matched != 0 {
					t.Fatalf("conflicting report: accepted=%d matched=%d, want 1/0", accepted, matched)
				}
			}

			for _, view := range [][]Vehicle{store.Active("feed"), store.ForSchedule("feed", path)} {
				if len(view) != 1 {
					t.Fatalf("want 1 vehicle, got %d", len(view))
				}
				assertPositionOnlyVehicle(t, view[0], base)
			}
			if active, matched := store.Counts("feed"); active != 1 || matched != 0 {
				t.Fatalf("counts=%d/%d, want 1/0", active, matched)
			}

			// Repeats at the contested timestamp cannot restore a trip or confirm a switch.
			for _, repeatTrip := range []string{tc.first, tc.second, "", tc.first, "TRIP_C", tc.second} {
				accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport(repeatTrip, base)})
				if accepted != 1 || matched != 0 {
					t.Fatalf("repeat %q at contested time: accepted=%d matched=%d, want 1/0", repeatTrip, accepted, matched)
				}
				assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], base)
			}

			// A fresh reliable report at a newer measurement time recovers.
			now = base.Add(15 * time.Second)
			accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport(tc.recover, now)})
			if accepted != 1 || matched != 1 {
				t.Fatalf("fresh recovery %q: accepted=%d matched=%d, want 1/1", tc.recover, accepted, matched)
			}
			got := store.ForSchedule("feed", path)
			if len(got) != 1 || got[0].TripID != tc.recover || got[0].CurrentStopID != "ST1" || got[0].DelaySeconds == nil {
				t.Fatalf("recovered vehicle = %+v, want trip %q", got, tc.recover)
			}
			// Schedule guard still strips trip data for a different schedule path.
			other := store.ForSchedule("feed", path+".other")
			if len(other) != 1 || other[0].TripID != "" || other[0].RouteID != "" {
				t.Fatalf("schedule guard leaked trip: %+v", other)
			}
		})
	}
}

func TestGPSSimultaneousConflictAfterConfirmedTrip(t *testing.T) {
	path, base := neutralConflictSchedule(t)

	for _, tc := range []struct {
		name      string
		sameBatch bool
		first     string
		second    string
	}{
		{"same batch confirmed then rival", true, "TRIP_A", "TRIP_B"},
		{"same batch rival then confirmed", true, "TRIP_B", "TRIP_A"},
		{"separate calls confirmed then rival", false, "TRIP_A", "TRIP_B"},
		{"separate calls rival then confirmed", false, "TRIP_B", "TRIP_A"},
		{"separate calls two rivals", false, "TRIP_B", "TRIP_C"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, recoverMode := range []string{"restorePrior", "switchToRival", "afterContinuityGap"} {
				t.Run(recoverMode, func(t *testing.T) {
					now := base
					store := NewStore(func() time.Time { return now })

					// Establish confirmed TRIP_A at base.
					if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_A", now)}); accepted != 1 || matched != 1 {
						t.Fatalf("initial TRIP_A: accepted=%d matched=%d", accepted, matched)
					}

					// Simultaneous conflicting observations at contestedTime.
					contestedTime := base.Add(15 * time.Second)
					now = contestedTime
					r1, r2 := neutralReport(tc.first, contestedTime), neutralReport(tc.second, contestedTime)
					if tc.sameBatch {
						accepted, matched := store.Upsert("feed", path, []VehicleReport{r1, r2})
						if accepted != 2 || matched != 0 {
							t.Fatalf("contested batch: accepted=%d matched=%d, want 2/0", accepted, matched)
						}
					} else {
						store.Upsert("feed", path, []VehicleReport{r1})
						accepted, matched := store.Upsert("feed", path, []VehicleReport{r2})
						if accepted != 1 || matched != 0 {
							t.Fatalf("second contested call: accepted=%d matched=%d, want 1/0", accepted, matched)
						}
					}
					assertPositionOnlyVehicle(t, store.Active("feed")[0], contestedTime)
					assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], contestedTime)

					// Repeats at contestedTime cannot restore TRIP_A or confirm a switch.
					for _, repeatTrip := range []string{"TRIP_A", "TRIP_B", "TRIP_C", "", "TRIP_A", "TRIP_B"} {
						accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport(repeatTrip, contestedTime)})
						if accepted != 1 || matched != 0 {
							t.Fatalf("repeat %q at contested time: accepted=%d matched=%d, want 1/0", repeatTrip, accepted, matched)
						}
						assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], contestedTime)
					}

					switch recoverMode {
					case "restorePrior":
						now = contestedTime.Add(15 * time.Second)
						accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_A", now)})
						if accepted != 1 || matched != 1 || store.ForSchedule("feed", path)[0].TripID != "TRIP_A" {
							t.Fatalf("fresh prior trip did not recover: accepted=%d matched=%d got=%+v", accepted, matched, store.ForSchedule("feed", path))
						}
					case "switchToRival":
						// Contested observation at contestedTime cannot serve as the first step of a switch.
						now = contestedTime.Add(15 * time.Second)
						if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_B", now)}); accepted != 1 || matched != 0 {
							t.Fatalf("first fresh rival should require confirmation: accepted=%d matched=%d", accepted, matched)
						}
						assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], now)

						// Second fresh reliable report confirms the switch.
						now = now.Add(15 * time.Second)
						if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_B", now)}); accepted != 1 || matched != 1 {
							t.Fatalf("second fresh rival did not confirm switch: accepted=%d matched=%d", accepted, matched)
						}
						if got := store.ForSchedule("feed", path)[0]; got.TripID != "TRIP_B" || got.CurrentStopID != "ST1" {
							t.Fatalf("switched vehicle = %+v, want TRIP_B", got)
						}
					case "afterContinuityGap":
						// Contested time must not have extended prior confirmedAt beyond base.
						now = base.Add(continuityGap + time.Second)
						if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_B", now)}); accepted != 1 || matched != 1 {
							t.Fatalf("fresh report after continuity gap did not recover: accepted=%d matched=%d", accepted, matched)
						}
						if got := store.ForSchedule("feed", path)[0]; got.TripID != "TRIP_B" {
							t.Fatalf("post-gap vehicle = %+v, want TRIP_B", got)
						}
					}
				})
			}
		})
	}
}

func TestGPSSimultaneousConflictDuringPendingSwitchAndEdgeCases(t *testing.T) {
	path, base := neutralConflictSchedule(t)

	for _, order := range [][2]string{{"TRIP_B", "TRIP_A"}, {"TRIP_A", "TRIP_B"}, {"TRIP_B", "TRIP_C"}, {"TRIP_C", "TRIP_B"}} {
		t.Run("pending_switch_"+order[0]+"_then_"+order[1], func(t *testing.T) {
			now := base
			store := NewStore(func() time.Time { return now })

			// Confirm TRIP_A, then seed pending switch TRIP_B.
			store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_A", now)})
			now = base.Add(15 * time.Second)
			if _, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_B", now)}); matched != 0 {
				t.Fatal("first rival report should stay pending")
			}

			// At t+30s, conflicting observations arrive at the same measurement time.
			contestedTime := base.Add(30 * time.Second)
			now = contestedTime
			store.Upsert("feed", path, []VehicleReport{neutralReport(order[0], contestedTime)})
			if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport(order[1], contestedTime)}); accepted != 1 || matched != 0 {
				t.Fatalf("second conflicting report: accepted=%d matched=%d, want 1/0", accepted, matched)
			}
			assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], contestedTime)

			// Repeats at contestedTime cannot confirm TRIP_B or restore TRIP_A.
			for _, trip := range []string{"TRIP_B", "TRIP_A", "TRIP_C"} {
				if _, matched := store.Upsert("feed", path, []VehicleReport{neutralReport(trip, contestedTime)}); matched != 0 {
					t.Fatalf("repeat %q at contested time unexpectedly matched", trip)
				}
				assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], contestedTime)
			}

			// Fresh TRIP_A recovers prior confirmed trip.
			now = contestedTime.Add(15 * time.Second)
			if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_A", now)}); accepted != 1 || matched != 1 || store.ForSchedule("feed", path)[0].TripID != "TRIP_A" {
				t.Fatalf("fresh TRIP_A did not recover: accepted=%d matched=%d got=%+v", accepted, matched, store.ForSchedule("feed", path))
			}
		})
	}

	t.Run("intervening empty trip and equivalent timezone instant", func(t *testing.T) {
		now := base
		store := NewStore(func() time.Time { return now })
		plusTwo := time.FixedZone("UTC+2", 2*3600)
		sameInstant := base.In(plusTwo)

		// TRIP_A, then empty trip, then TRIP_B at the same instant in a different zone.
		if _, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_A", base)}); matched != 1 {
			t.Fatal("initial TRIP_A did not match")
		}
		if _, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("", base)}); matched != 0 {
			t.Fatal("empty trip unexpectedly matched")
		}
		if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_B", sameInstant)}); accepted != 1 || matched != 0 {
			t.Fatalf("conflicting trip in other zone: accepted=%d matched=%d, want 1/0", accepted, matched)
		}
		assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], base)

		// Repeat of TRIP_A at contested instant cannot restore it.
		if _, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_A", base)}); matched != 0 {
			t.Fatal("repeat TRIP_A restored trip at contested instant")
		}
		assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], base)

		// Same-batch equivalent instants in different zones also yield position-only with matched=0.
		now = base.Add(15 * time.Second)
		accepted, matched := store.Upsert("feed", path, []VehicleReport{
			neutralReport("TRIP_A", now),
			neutralReport("TRIP_B", now.In(plusTwo)),
		})
		if accepted != 2 || matched != 0 {
			t.Fatalf("cross-zone batch conflict: accepted=%d matched=%d, want 2/0", accepted, matched)
		}
		assertPositionOnlyVehicle(t, store.ForSchedule("feed", path)[0], now)

		// Fresh report recovers.
		now = now.Add(15 * time.Second)
		if accepted, matched := store.Upsert("feed", path, []VehicleReport{neutralReport("TRIP_B", now)}); accepted != 1 || matched != 1 || store.ForSchedule("feed", path)[0].TripID != "TRIP_B" {
			t.Fatalf("fresh recovery failed: accepted=%d matched=%d got=%+v", accepted, matched, store.ForSchedule("feed", path))
		}
	})

	t.Run("omitted recordedAt batch conflict omits GTFS-RT trip data until recovery", func(t *testing.T) {
		now := base
		store := NewStore(func() time.Time { return now })
		rA, rB := neutralReport("TRIP_A", base), neutralReport("TRIP_B", base)
		rA.RecordedAt, rB.RecordedAt = nil, nil

		accepted, matched := store.Upsert("feed", path, []VehicleReport{rA, rB})
		if accepted != 2 || matched != 0 {
			t.Fatalf("omitted RecordedAt conflict: accepted=%d matched=%d, want 2/0", accepted, matched)
		}
		raw := WriteFeedMessage(now, nil, store.ForSchedule("feed", path))
		entities := findAll(decode(t, raw), 2)
		if len(entities) != 1 {
			t.Fatalf("contested GTFS-RT feed emitted %d entities, want only 1 VehiclePosition", len(entities))
		}
		vp := decode(t, find(t, decode(t, entities[0].b), 4).b)
		if len(findAll(vp, 1)) != 0 || len(findAll(vp, 3)) != 0 || len(findAll(vp, 7)) != 0 {
			t.Fatalf("contested VehiclePosition leaked trip or stop fields: %+v", vp)
		}

		// Fresh report recovers both VehiclePosition trip descriptor and TripUpdate.
		now = base.Add(15 * time.Second)
		if accepted, matched := store.Upsert("feed", path, []VehicleReport{rA}); accepted != 1 || matched != 1 {
			t.Fatalf("fresh recovery: accepted=%d matched=%d, want 1/1", accepted, matched)
		}
		raw = WriteFeedMessage(now, nil, store.ForSchedule("feed", path))
		if entities := findAll(decode(t, raw), 2); len(entities) != 2 {
			t.Fatalf("recovered GTFS-RT feed emitted %d entities, want VehiclePosition and TripUpdate", len(entities))
		}
	})
}

func TestGPSRequiresUnambiguousDispatchAtSameTime(t *testing.T) {
	for _, tc := range []struct {
		name, direction string
		supply, ok      bool
	}{
		{"different directions", "1", true, true},
		{"direction omitted", "1", false, false},
		{"same direction", "0", true, false},
		{"other direction unknown", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := maps.Clone(sampleGTFS)
			files["trips.txt"] = "route_id,service_id,trip_id,direction_id\nL,S,A,0\nL,S,B," + tc.direction + "\n"
			files["routes.txt"] = "route_id,route_short_name,route_type\nL,10,3\n"
			files["stops.txt"] = "stop_id,stop_name,stop_lat,stop_lon\nfirst,First,10,20\n"
			files["calendar.txt"] = "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nS,1,1,1,1,1,1,1,20260101,20261231\n"
			files["stop_times.txt"] = "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nA,09:10:00,09:10:00,first,0\nB,09:10:00,09:10:00,first,0\n"
			path := filepath.Join(t.TempDir(), "service.zip")
			writeZip(t, path, files)
			s := NewStore(func() time.Time { return t0 })
			r := VehicleReport{ID: "bus", Latitude: 10, Longitude: 20, TripID: "A"}
			r.StartTime, r.StartDate = "09:10:00", "20261125"
			if tc.supply {
				r.DirectionID = new(int)
			}
			accepted, matched := s.Upsert("feed", path, []VehicleReport{r})
			if accepted != 1 || (matched == 1) != tc.ok {
				t.Fatalf("accepted=%d matched=%d", accepted, matched)
			}
			if !tc.ok {
				assertUnmatchedPublic(t, s.ForSchedule("feed", path)[0])
			}
		})
	}
}
