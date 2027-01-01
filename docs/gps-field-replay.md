# Passenger GPS bridge field replay

On 31 December 2026 we captured 12 pairs of [MBTA vehicle positions and
trip updates](https://www.mbta.com/developers/gtfs-realtime) and the
[matching GTFS schedule](https://www.mbta.com/developers/gtfs). Vehicle
feed timestamps span 16:22:45–16:26:14 UTC. The sample contains 527 vehicles,
6,237 observations and 5,121 distinct vehicle and measurement-time pairs.
Repeated snapshots count separately in the table. The bridge accepted 6,146
observations and discarded 91 older than five minutes.

| Observation count | Previous bridge | Revised bridge |
| --- | ---: | ---: |
| Assigned to a trip | 5,428 | 5,075 |
| Position only | 718 | 1,071 |
| Assigned stop ID or sequence disagreed with the vehicle report | 1,264 | 0 |
| Assigned with a unique TripUpdates reference | 3,290 | 3,156 |
| Trip ID disagreements with those references | 0 | 0 |
| Assigned after injecting a wrong trip ID in 5,302 accepted observations | 2,856 | 0 |

## What changed

The previous bridge received positions, timestamps, route and trip IDs. Its
nearest stop disagreed with 913 in-transit, 154 incoming and 197 stopped
observations. The revised bridge also consumes the reported service day,
scheduled start, direction, schedule relationship, stop, sequence and status.
It checks the reported visit against the timetable, allows the upcoming
stop while moving and preserves stop sequence zero in the passenger feed.
It withheld trip details on 353 more observations overall.

For the negative control we replaced only the trip ID with another scheduled
departure observed on the same route in the same snapshot at a different
start time. The revised bridge also withheld all of these assignments when
the extra context was removed. These are deliberately corrupted inputs.
They do not measure the natural frequency of incorrect trip IDs.

## How to interpret the check

The replay uses the vehicle feed timestamp as the clock and checks both the
store and the serialized GTFS-RT passenger feed. For each vehicle it looks
for a single scheduled TripUpdate whose first stop ID and sequence agree
with the position, whose observation is within 60 seconds and whose first
arrival (or departure if absent) is within five minutes of the measurement.
The reference selection does not use the reported trip ID, route or day.

Of 3,439 accepted observations with a unique reference, 3,156 received
assignments (2,653 distinct vehicle and timestamp pairs). All agreed on
trip, route and service day. The other 1,919 assignments lacked a unique
reference. Both feeds come from one operator and could share an upstream
error. The replay cannot detect a consistently wrong trip and matching
dispatch metadata. A longer comparison against independent dispatch records
across changes of trip and service day remains open.

## Repeat locally

The original capture is local and excluded from Git. Re-fetching the live
endpoints produces a different sample. To replay a capture, put the static
GTFS archive in `schedule.zip` and paired MBTA JSON snapshots in chronological
order as `01-v.json` and `01-t.json`, then `02-v.json` and `02-t.json`, etc.
Use the [vehicle](https://cdn.mbta.com/realtime/VehiclePositions.json),
[trip update](https://cdn.mbta.com/realtime/TripUpdates.json) and
[schedule](https://cdn.mbta.com/MBTA_GTFS.zip) endpoints.

```sh
export TRANSITLOOM_GPS_FIELD="$PWD/.data/gps-field/mbta-20261231"
(cd "$TRANSITLOOM_GPS_FIELD" && shasum -a 256 -c SHA256SUMS)
go test -count=1 -tags field ./internal/realtime -run '^TestGPSFieldReplay$' -v
```

The original `SHA256SUMS` file has SHA-256 digest
`e48b3c48eae4bc4ed1f85802f39d6f7c0d5040fdc8e502eebc1cb7e274a69bc2`.
The schedule digest is
`a21264e080294e9515cc8ef5a1953a3534eec7c5cae65d8843ea6f27c379efde`.

The separate synthetic pilot needs no capture. It tests known departures,
delays, missing IDs and incorrect IDs.

```sh
go test -count=1 -tags pilot ./internal/vehiclepull -run '^TestPilotGPSBridge$' -v
```

## Compare against independent dispatch records

The MBTA replay above checks consistency within one operator's feeds. The
separate dispatch replay scores published assignments against effective
vehicle assignments exported by dispatch. A second copy of the GPS feed,
a timetable lookup using the claimed trip ID, or a TripUpdates export cannot
establish which vehicle actually ran the trip.

Use one private directory per agency and timetable version. Use the same
pseudonym for a vehicle in both exports. Omit driver names, keys and
unrelated data. Preserve the original device observations, arrival order
and batch boundaries, including missing fields and conflicting observations.
Use the actual assignment intervals after substitutions and cancellations.

- `schedule.zip` contains the published GTFS in force during the capture.
- `pushes.jsonl` contains one object per request, with RFC 3339 `receivedAt`
  and the original `vehicles` array. Include `recordedAt` on every observation.
- `assignments.jsonl` contains one object per dispatch interval. Use
  `vehicleId`, RFC 3339 `from` (inclusive) and `until` (exclusive), `tripId`,
  `routeId`, GTFS `startDate` and scheduled `startTime`. Include the operator's
  measured `delaySeconds` when available. For a confirmed off-duty interval,
  supply the vehicle, interval and `"offDuty":true` only.

For example, these two **synthetic** rows illustrate the two formats.
The scheduled departure at midnight belongs to the preceding service day.

`pushes.jsonl`

```json
{"receivedAt":"2026-06-16T00:02:03Z","vehicles":[{"id":"v","latitude":10,"longitude":20,"tripId":"FIRST","recordedAt":"2026-06-16T00:02:00Z","startDate":"20260615","startTime":"24:00:00"}]}
```

`assignments.jsonl`

```json
{"vehicleId":"v","from":"2026-06-15T23:55:00Z","until":"2026-06-16T00:03:00Z","tripId":"FIRST","routeId":"L1","startDate":"20260615","startTime":"24:00:00","delaySeconds":80}
```

Run the scorer regression cases without any private data, then run the
comparison with the real directory.

```sh
go test -count=1 -tags field ./internal/realtime -run '^TestDispatchScoring$' -v
TRANSITLOOM_GPS_DISPATCH="$PWD/.data/gps-dispatch" \
  go test -count=1 -tags field ./internal/realtime -run '^TestGPSDispatchReplay$' -v
```

The replay passes only the device reports to the bridge and checks the
serialized passenger feed. It scores one resulting observation per vehicle
per push, including retries. It joins by vehicle and measurement time only.
Reports that were rejected or superseded within a batch count as ignored.
The other counts are position only, correct, wrong and unverified. Zero or
multiple applicable intervals leave a published assignment unverified.
Publishing a trip during an explicit off-duty interval is wrong.

The check fails on any wrong or unverified assignment. It also requires
observations with matching device and dispatch start fields covering trip
changes, service-day changes on the same vehicle and a recorded delay.
It cannot verify the origin of files or fields. Before closing #29, document
how devices obtained both fields independently of the reported trip ID,
capture a longer interval than the earlier replay, inspect gaps and
position-only coverage, and report aggregate results without raw traces.
