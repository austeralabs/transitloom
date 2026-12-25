package editing

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/gtfs"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

const defaultAgencyURL = "https://transitloom.com"

// Fixed entry time, so identical upstream data and edits make the same archive.
var zipEntryTime = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

var timeZonePattern = regexp.MustCompile(`^(UTC|[A-Za-z_]+(/[A-Za-z0-9_+-]+)+)$`)

// buildPlan is what the stored edits say about the built file.
type buildPlan struct {
	removeBroken    bool
	fixStopTimes    bool
	removed         map[string]bool
	removedCalDates map[string]bool
	carChoices      map[string]string
	byFile          map[string]map[string]map[string]string
}

func planFrom(stored []storedEdit) (buildPlan, error) {
	p := buildPlan{removed: map[string]bool{}, removedCalDates: map[string]bool{}, carChoices: map[string]string{}, byFile: map[string]map[string]map[string]string{}}
	for _, e := range stored {
		if e.File == repairsFile {
			switch {
			case e.RowID == removeBrokenFlag:
				p.removeBroken = true
			case e.RowID == fixStopTimesFlag:
				p.fixStopTimes = true
			case strings.HasPrefix(e.RowID, removedTripPrefix):
				p.removed[e.RowID[len(removedTripPrefix):]] = true
			case strings.HasPrefix(e.RowID, removedCalendarDatePrefix):
				p.removedCalDates[e.RowID[len(removedCalendarDatePrefix):]] = true
			case strings.HasPrefix(e.RowID, carRoutePrefix):
				choice, err := decodeChoice(e.Values)
				if err != nil {
					return buildPlan{}, err
				}
				p.carChoices[e.RowID[len(carRoutePrefix):]] = choice
			}
			continue
		}
		values, err := decodeValues(e.Values)
		if err != nil {
			return buildPlan{}, err
		}
		if p.byFile[e.File] == nil {
			p.byFile[e.File] = map[string]map[string]string{}
		}
		p.byFile[e.File][e.RowID] = values
	}
	return p, nil
}

// Build writes the feed's file with its corrections applied to a new file under the feeds directory, and returns
// its absolute path. It returns "" when the feed has no file to correct. The caller removes the file when done.
func (m *Module) Build(ctx context.Context, feedID string) (string, error) {
	upstream, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil || upstream == "" {
		return "", err
	}
	stored, err := m.storedEdits(ctx, feedID, "")
	if err != nil {
		return "", err
	}
	plan, err := planFrom(stored)
	if err != nil {
		return "", err
	}
	output, err := m.tempFile("panel")
	if err != nil {
		return "", err
	}
	if err := m.writeBuilt(upstream, output, plan); err != nil {
		os.Remove(output)
		return "", err
	}
	return output, nil
}

// writeBuilt writes the corrected feed to output. Files without corrections are copied as they are.
func (m *Module) writeBuilt(upstream, output string, plan buildPlan) error {
	out, err := os.Create(output)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	err = withZip(upstream, func(zr *zip.Reader) error {
		var usable, validStops map[string]bool
		if plan.removeBroken {
			if usable, validStops, err = usableTrips(zr, plan); err != nil {
				return err
			}
		}
		repaired := map[string]RepairedTime{}
		if plan.fixStopTimes {
			if repaired, err = repairedStopTimes(zr, plan.byFile[FileStopTimes], plan.removed, usable); err != nil {
				return err
			}
		}
		return writeEntries(zr, zw, plan, usable, validStops, repaired)
	})
	if err != nil {
		zw.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return out.Close()
}

// usableTrips returns the trips that have at least two valid stop times and valid route/service references,
// plus trips added in the panel, alongside the set of valid stop IDs.
func usableTrips(zr *zip.Reader, plan buildPlan) (usable map[string]bool, validStops map[string]bool, err error) {
	validStops, err = columnSet(zr, FileStops, "stop_id")
	if err != nil {
		return nil, nil, err
	}
	for id := range plan.byFile[FileStops] {
		validStops[id] = true
	}

	validRoutes, err := columnSet(zr, FileRoutes, "route_id")
	if err != nil {
		return nil, nil, err
	}
	for id := range plan.byFile[FileRoutes] {
		validRoutes[id] = true
	}

	validServices, err := columnSet(zr, FileCalendar, "service_id")
	if err != nil {
		return nil, nil, err
	}
	calDates, err := columnSet(zr, "calendar_dates.txt", "service_id")
	if err != nil {
		return nil, nil, err
	}
	for id := range calDates {
		validServices[id] = true
	}
	for id := range plan.byFile[FileCalendar] {
		validServices[id] = true
	}
	for _, row := range plan.byFile[FileCalendarDates] {
		if sid := row["service_id"]; sid != "" {
			validServices[sid] = true
		}
	}

	stopCounts := map[string]int{}
	var trip, stop, location, group int
	err = scanRecords(zr, FileStopTimes, func(header []string) error {
		if _, err := columnIndexes(FileStopTimes, header, "trip_id"); err != nil {
			return err
		}
		trip, stop = slices.Index(header, "trip_id"), slices.Index(header, "stop_id")
		location, group = slices.Index(header, "location_id"), slices.Index(header, "location_group_id")
		return nil
	}, func(rec []string) error {
		at := func(i int) string {
			if i < 0 || i >= len(rec) {
				return ""
			}
			return rec[i]
		}
		if len(validStops) == 0 || knownStop(validStops, at(stop), at(location), at(group)) {
			stopCounts[at(trip)]++
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	usable = map[string]bool{}
	var trCols []int
	err = scanRecords(zr, FileTrips, func(header []string) error {
		var err error
		trCols, err = columnIndexes(FileTrips, header, "trip_id", "route_id", "service_id")
		return err
	}, func(rec []string) error {
		if len(rec) <= slices.Max(trCols) {
			return nil
		}
		tripID, routeID, serviceID := rec[trCols[0]], rec[trCols[1]], rec[trCols[2]]
		if stopCounts[tripID] < 2 {
			return nil
		}
		if len(validRoutes) > 0 && !validRoutes[routeID] {
			return nil
		}
		if len(validServices) > 0 && !validServices[serviceID] {
			return nil
		}
		usable[tripID] = true
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for id := range plan.byFile[FileTrips] {
		usable[id] = true
	}
	if len(validStops) == 0 {
		validStops = nil
	}
	return usable, validStops, nil
}

// knownStop reports whether a stop time is at a stop of the feed, or at a GTFS-Flex area, which has no stop_id.
func knownStop(validStops map[string]bool, stopID, locationID, groupID string) bool {
	return validStops[stopID] || (stopID == "" && (locationID != "" || groupID != ""))
}

// columnSet returns the distinct values of one column of a file.
func columnSet(zr *zip.Reader, file, column string) (map[string]bool, error) {
	set := map[string]bool{}
	var index int
	err := scanRecords(zr, file, func(header []string) error {
		var err error
		_, err = columnIndexes(file, header, column)
		index = slices.Index(header, column)
		return err
	}, func(rec []string) error {
		if index < len(rec) {
			set[rec[index]] = true
		}
		return nil
	})
	return set, err
}

// tripReferences are the other files that name trips, with the columns that do.
var tripReferences = map[string][]string{
	"frequencies.txt":  {"trip_id"},
	"transfers.txt":    {"from_trip_id", "to_trip_id"},
	"attributions.txt": {"trip_id"},
}

// leftOutTrips returns the file's trips that the build leaves out.
func leftOutTrips(zr *zip.Reader, plan buildPlan, usable map[string]bool) (map[string]bool, error) {
	if usable == nil && len(plan.removed) == 0 {
		return nil, nil
	}
	trips, err := columnSet(zr, FileTrips, "trip_id")
	maps.DeleteFunc(trips, func(id string, _ bool) bool {
		return id == "" || (!plan.removed[id] && (usable == nil || usable[id]))
	})
	return trips, err
}

// writeEntries copies or rewrites each file of the feed, then writes the files the feed lacks.
func writeEntries(zr *zip.Reader, zw *zip.Writer, plan buildPlan, usable, validStops map[string]bool, repaired map[string]RepairedTime) error {
	leftOut, err := leftOutTrips(zr, plan, usable)
	if err != nil {
		return err
	}
	for _, entry := range zr.File {
		if gtfs.IgnoredEntry(entry) {
			continue
		}
		name := gtfs.EntryName(entry.Name)
		// Of two files with one name, only the one the panel reads goes into the built feed.
		if gtfs.Find(zr, name) != entry {
			continue
		}
		edits := plan.byFile[name]
		filtered := (usable != nil || len(plan.removed) > 0) && (name == FileTrips || name == FileStopTimes)
		calDatesFiltered := name == FileCalendarDates && len(plan.removedCalDates) > 0
		carsHere := name == FileTrips && len(plan.carChoices) > 0
		timeFixesHere := name == FileStopTimes && len(repaired) > 0
		stopFilter := validStops
		if name != FileStopTimes {
			stopFilter = nil
		}

		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: zipEntryTime})
		if err != nil {
			return err
		}
		// A row naming a trip that is left out would point to nothing, which the validator calls an error.
		if columns := tripReferences[name]; columns != nil && len(leftOut) > 0 {
			err := gtfs.Rewrite(entry, w, nil, func(row map[string]string) bool {
				return !slices.ContainsFunc(columns, func(column string) bool { return leftOut[row[column]] })
			}, nil)
			if err != nil {
				return err
			}
			continue
		}
		if edits == nil && !filtered && !calDatesFiltered && !carsHere && !timeFixesHere && stopFilter == nil {
			src, err := entry.Open()
			if err != nil {
				return err
			}
			_, err = io.Copy(w, src)
			src.Close()
			if err != nil {
				return err
			}
			continue
		}
		if err := rewriteEntry(entry, w, edits, rewriteRules{plan: plan, usable: usable, validStops: stopFilter, repaired: repaired, filtered: filtered, calDatesFiltered: calDatesFiltered, carsHere: carsHere, timeFixesHere: timeFixesHere}); err != nil {
			return err
		}
	}

	for _, name := range slices.Sorted(maps.Keys(plan.byFile)) {
		if gtfs.Find(zr, name) != nil {
			continue
		}
		rows := rowsSorted(plan.byFile[name])
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: zipEntryTime})
		if err != nil {
			return err
		}
		if err := gtfs.Write(w, unionColumns(rows), rows); err != nil {
			return err
		}
	}
	return nil
}

// rewriteRules are what a rewritten file takes from the plan.
type rewriteRules struct {
	impact           *repairImpact
	plan             buildPlan
	usable           map[string]bool
	validStops       map[string]bool
	repaired         map[string]RepairedTime
	filtered         bool
	calDatesFiltered bool
	carsHere         bool
	timeFixesHere    bool
}

// rewriteEntry writes a file row by row: each row gets its correction, trips that are left out are dropped, and the
// corrected rows the file does not have are added at the end.
func rewriteEntry(entry *zip.File, w io.Writer, edits map[string]map[string]string, rules rewriteRules) error {
	plan := rules.plan
	extraSet := map[string]bool{}
	for _, values := range edits {
		for column := range values {
			extraSet[column] = true
		}
	}
	extra := slices.Sorted(maps.Keys(extraSet))
	if rules.carsHere {
		extra = append(extra, carsAllowedColumn)
	}
	applyCars := func(row map[string]string) {
		if !rules.carsHere {
			return
		}
		if carries, ok := plan.carChoices[row["route_id"]]; ok {
			row[carsAllowedColumn] = carries
		}
	}
	entryName := gtfs.EntryName(entry.Name)
	exclude := func(trip string, invalidStop bool) bool {
		if rules.filtered && plan.removed[trip] {
			return true
		}
		brokenTrip := rules.filtered && rules.usable != nil && !rules.usable[trip]
		if !invalidStop && !brokenTrip {
			return false
		}
		if rules.impact != nil && !rules.timeFixesHere {
			if entryName == FileTrips {
				rules.impact.countTrip(trip)
			} else {
				rules.impact.StopTimes++
			}
		}
		return true
	}
	applyTimes := func(key string, row map[string]string) {
		if fixed, ok := rules.repaired[key]; rules.timeFixesHere && ok {
			if rules.impact != nil {
				rules.impact.countTrip(row["trip_id"])
				rules.impact.StopTimes++
			}
			row["arrival_time"], row["departure_time"] = fixed.Arrival, fixed.Departure
		}
	}

	seen := map[string]bool{}
	return gtfs.Rewrite(entry, w, extra, func(row map[string]string) bool {
		key := ""
		if edits != nil || rules.timeFixesHere || rules.calDatesFiltered {
			key = rowKey(entryName, row)
		}
		if edits != nil {
			seen[key] = true
		}
		if rules.calDatesFiltered && plan.removedCalDates[key] {
			return false
		}
		invalidStop := rules.validStops != nil && !knownStop(rules.validStops, row["stop_id"], row["location_id"], row["location_group_id"])
		if (rules.filtered || invalidStop) && exclude(row["trip_id"], invalidStop) {
			return false
		}
		for column, value := range edits[key] {
			row[column] = value
		}
		applyTimes(key, row)
		applyCars(row)
		return true
	}, func() []map[string]string {
		var added []map[string]string
		for _, key := range slices.Sorted(maps.Keys(edits)) {
			if seen[key] {
				continue
			}
			values := edits[key]
			if trip, ok := values["trip_id"]; rules.filtered && ok && exclude(trip, false) {
				continue
			}
			applyTimes(key, values)
			applyCars(values)
			added = append(added, values)
		}
		return added
	})
}

// repairedStopTimes returns the repaired times of every stop time that needs it, keyed by stop time key.
func repairedStopTimes(zr *zip.Reader, edits map[string]map[string]string, removed, usable map[string]bool) (map[string]RepairedTime, error) {
	leftOut := func(trip string) bool {
		return removed[trip] || (usable != nil && !usable[trip])
	}
	byTrip := map[string][]SequencedTime{}
	seen := map[string]bool{}
	var cols []int
	err := scanRecords(zr, FileStopTimes, func(header []string) error {
		var err error
		cols, err = columnIndexes(FileStopTimes, header, "trip_id", "stop_sequence", "arrival_time", "departure_time")
		return err
	}, func(rec []string) error {
		if len(rec) <= slices.Max(cols) {
			return nil
		}
		trip := rec[cols[0]]
		if leftOut(trip) {
			return nil
		}
		sequence, arrival, departure := rec[cols[1]], rec[cols[2]], rec[cols[3]]
		key := StopTimeKey(trip, sequence)
		if values, ok := edits[key]; ok {
			seen[key] = true
			arrival = valueOr(values, "arrival_time", arrival)
			departure = valueOr(values, "departure_time", departure)
		}
		byTrip[trip] = append(byTrip[trip], SequencedTime{Sequence: sequence, Arrival: arrival, Departure: departure})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(edits)) {
		if seen[key] {
			continue
		}
		values := edits[key]
		trip := values["trip_id"]
		if leftOut(trip) {
			continue
		}
		byTrip[trip] = append(byTrip[trip], SequencedTime{
			Sequence:  values["stop_sequence"],
			Arrival:   values["arrival_time"],
			Departure: values["departure_time"],
		})
	}

	repaired := map[string]RepairedTime{}
	for trip, rows := range byTrip {
		for sequence, fixed := range RepairTripTimeOrder(rows) {
			repaired[StopTimeKey(trip, sequence)] = fixed
		}
	}
	return repaired, nil
}

// rowsSorted returns the rows of a file's edits in key order.
func rowsSorted(edits map[string]map[string]string) []map[string]string {
	rows := make([]map[string]string, 0, len(edits))
	for _, key := range slices.Sorted(maps.Keys(edits)) {
		rows = append(rows, edits[key])
	}
	return rows
}

// unionColumns returns every column the rows have, sorted.
func unionColumns(rows []map[string]string) []string {
	set := map[string]bool{}
	for _, row := range rows {
		for column := range row {
			set[column] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// tempFile makes a new file name under the feeds directory's tmp folder.
func (m *Module) tempFile(prefix string) (string, error) {
	dir := filepath.Join(m.dir, "tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, prefix+"-"+ids.New()+".zip"), nil
}

// BuildBlank writes a feed with no trips, only an agency, and returns the file's path. An empty agencyURL or
// timeZone takes the defaults: the transitloom website, and the server's time zone (or UTC).
func (m *Module) BuildBlank(ctx context.Context, feedName, agencyURL, timeZone string) (string, error) {
	agencyURL, timeZone = strings.TrimSpace(agencyURL), strings.TrimSpace(timeZone)
	if agencyURL == "" {
		agencyURL = defaultAgencyURL
	} else if !validAgencyURL(agencyURL) {
		return "", ErrInvalidAgency
	}
	if timeZone == "" {
		timeZone = localTimeZone()
	} else if !validTimeZone(timeZone) {
		return "", ErrInvalidAgency
	}

	output, err := m.tempFile("blank")
	if err != nil {
		return "", err
	}
	if err := writeBlank(output, feedName, agencyURL, timeZone); err != nil {
		os.Remove(output)
		return "", err
	}
	return output, nil
}

// writeBlank writes the agency and the header-only files of an empty feed.
func writeBlank(output, feedName, agencyURL, timeZone string) error {
	out, err := os.Create(output)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	files := []struct {
		name   string
		header []string
		rows   []map[string]string
	}{
		{FileAgency, []string{"agency_id", "agency_name", "agency_url", "agency_timezone"}, []map[string]string{{
			"agency_id": "1", "agency_name": feedName, "agency_url": agencyURL, "agency_timezone": timeZone,
		}}},
		{FileStops, []string{"stop_id", "stop_name", "stop_lat", "stop_lon"}, nil},
		{FileRoutes, []string{"route_id", "agency_id", "route_short_name", "route_long_name", "route_type"}, nil},
		{FileCalendar, []string{"service_id", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday", "start_date", "end_date"}, nil},
		{FileTrips, []string{"route_id", "service_id", "trip_id"}, nil},
		{FileStopTimes, []string{"trip_id", "arrival_time", "departure_time", "stop_id", "stop_sequence"}, nil},
	}
	for _, f := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: zipEntryTime})
		if err != nil {
			return err
		}
		if err := gtfs.Write(w, f.header, f.rows); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return out.Close()
}

// AddBlankFeed adds a feed to a city that starts with no trips and only an agency, and checks it. The agency's
// website and time zone are required. When the check could not read the file, the feed is deleted again and the
// returned check has no StoredPath and says why in RejectionCode.
func (m *Module) AddBlankFeed(ctx context.Context, cityID, name, agencyURL, timeZone string) (*feeds.Check, error) {
	if !validAgencyURL(strings.TrimSpace(agencyURL)) || !validTimeZone(strings.TrimSpace(timeZone)) {
		return nil, ErrInvalidAgency
	}
	feed, err := m.catalog.Create(ctx, cityID, name)
	if err != nil {
		return nil, err
	}
	path, err := m.BuildBlank(ctx, name, agencyURL, timeZone)
	if err != nil {
		return nil, errors.Join(err, m.catalog.Delete(ctx, feed.ID))
	}
	defer os.Remove(path)
	check, err := m.catalog.CheckRecorded(ctx, feed.ID, path, feeds.SourceBlank)
	if err != nil {
		return nil, errors.Join(err, m.catalog.Delete(ctx, feed.ID))
	}
	if check.StoredPath == "" {
		if err := m.catalog.Delete(ctx, feed.ID); err != nil {
			return nil, err
		}
	}
	return check, nil
}

// StartBlank gives a feed that has no usable file an empty one, so that its lines can be entered by hand. The agency
// takes the defaults. It returns ErrHasFile when the feed already has a file.
func (m *Module) StartBlank(ctx context.Context, feedID string) error {
	path, _, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil {
		return err
	}
	if path != "" {
		return ErrHasFile
	}
	feed, err := m.catalog.ByID(ctx, feedID)
	if err != nil {
		return err
	}
	blank, err := m.BuildBlank(ctx, feed.Name, "", "")
	if err != nil {
		return err
	}
	defer os.Remove(blank)
	_, err = m.catalog.CheckRecorded(ctx, feedID, blank, feeds.SourceBlank)
	return err
}

func validAgencyURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// validTimeZone keeps text other than a zone name out of the agency's file; the validator knows the full list.
func validTimeZone(zone string) bool {
	return len(zone) <= 64 && timeZonePattern.MatchString(zone)
}

func localTimeZone() string {
	if name := time.Local.String(); name != "" && name != "Local" {
		return name
	}
	return "UTC"
}
