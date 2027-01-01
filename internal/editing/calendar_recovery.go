package editing

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/gtfs"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

const (
	calendarExpiringWindowDays = 14
	maxRecoveryReferenceLength = 500

	CalendarIssueMissing  = "missing"
	CalendarIssueExpired  = "expired"
	CalendarIssueExpiring = "expiring"
)

var (
	// ErrNoFeedFile means the feed has no readable upstream file.
	ErrNoFeedFile = errors.New("This data has no readable file; the source link must be fixed first.")
	// ErrStaleCalendarRecovery means the feed's source or draft changed since the recovery view was loaded.
	ErrStaleCalendarRecovery = errors.New("The source or draft changed. Reload the calendar and check the timetable again.")
)

type calendarRecoveryInputError struct{ message string }

func (e calendarRecoveryInputError) Error() string { return e.message }

// CalendarRecoveryIssue describes one active service that is absent, expired, or ending within 14 days.
type CalendarRecoveryIssue struct {
	ServiceID string   `json:"serviceId"`
	Reason    string   `json:"reason"`
	TripCount int      `json:"tripCount"`
	Lines     []string `json:"lines"`
	StartDate string   `json:"startDate"`
	EndDate   string   `json:"endDate"`
	Days      []bool   `json:"days"`
}

// CalendarRecovery is the feed-scoped snapshot returned by GET /calendar-recovery.
type CalendarRecovery struct {
	Revision string                  `json:"revision"`
	Issues   []CalendarRecoveryIssue `json:"issues"`
}

// CalendarRecoveryPeriod is one operator-supplied weekly calendar row sent to PUT /calendar-recovery.
type CalendarRecoveryPeriod struct {
	ServiceID string `json:"serviceId"`
	Days      []bool `json:"days"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

type calendarRecoverySnapshot struct {
	path, source string
	stored       []storedEdit
	recovery     CalendarRecovery
	issueByID    map[string]CalendarRecoveryIssue
	cancelled    map[string]map[time.Time]bool
}

type weeklySchedule struct {
	days       [7]bool
	start, end time.Time
}

func (m *Module) today() time.Time {
	if m.now == nil {
		return todayUTC()
	}
	y, mo, d := m.now().Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
}

func parseGTFSDate(s string) (time.Time, bool) {
	d, err := time.Parse("20060102", s)
	return d, err == nil && d.Year() > 0
}

// weekdayIndex maps Go's time.Weekday (Sun=0..Sat=6) to GTFS Monday-first index (Mon=0..Sun=6).
func weekdayIndex(d time.Time) int { return (int(d.Weekday()) + 6) % 7 }

func firstActiveInWeekly(start, end time.Time, days [7]bool, cancelled map[time.Time]bool) (time.Time, bool) {
	if end.Before(start) || !slices.Contains(days[:], true) {
		return time.Time{}, false
	}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if days[weekdayIndex(d)] && !cancelled[d] {
			return d, true
		}
	}
	return time.Time{}, false
}

func lastActiveInWeekly(start, end time.Time, days [7]bool, cancelled map[time.Time]bool) (time.Time, bool) {
	if end.Before(start) || !slices.Contains(days[:], true) {
		return time.Time{}, false
	}
	for d := end; !d.Before(start); d = d.AddDate(0, 0, -1) {
		if days[weekdayIndex(d)] && !cancelled[d] {
			return d, true
		}
	}
	return time.Time{}, false
}

func hasUpcomingWeeklyService(start, end time.Time, days [7]bool, cancelled map[time.Time]bool, today time.Time) bool {
	windowStart := start
	if windowStart.Before(today) {
		windowStart = today
	}
	_, ok := firstActiveInWeekly(windowStart, end, days, cancelled)
	return ok
}

func calendarRecoveryRevision(zr *zip.Reader, path, source string, stored []storedEdit, today time.Time) string {
	h := sha256.New()
	writeField := func(parts ...string) {
		for _, part := range parts {
			_, _ = io.WriteString(h, part)
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte{'\n'})
	}
	writeField("day", today.Format("20060102"))
	writeField("upstream", path, source)
	for _, f := range zr.File {
		if !gtfs.IgnoredEntry(f) {
			writeField("entry", f.Name, strconv.FormatUint(uint64(f.CRC32), 16), strconv.FormatUint(f.UncompressedSize64, 10))
		}
	}
	// queryStoredEdits returns a stable order by file and row ID.
	for _, e := range stored {
		writeField("edit", e.File, e.RowID, e.Values)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func reasonPriority(reason string) int {
	switch reason {
	case CalendarIssueMissing:
		return 0
	case CalendarIssueExpired:
		return 1
	default:
		return 2
	}
}

// analyzeCalendarRecovery computes the revision and flagged calendar issues for the merged draft.
func analyzeCalendarRecovery(zr *zip.Reader, path, source string, stored []storedEdit, today time.Time) (calendarRecoverySnapshot, error) {
	plan, err := planFrom(stored)
	if err != nil {
		return calendarRecoverySnapshot{}, err
	}

	routeRows, err := fileRows(zr, FileRoutes, plan.byFile[FileRoutes])
	if err != nil {
		return calendarRecoverySnapshot{}, err
	}
	routeLabels := make(map[string]string, len(routeRows))
	for _, row := range routeRows {
		routeLabels[row.Values["route_id"]] = previewLabel(row.Values)
	}

	tripRows, err := fileRows(zr, FileTrips, plan.byFile[FileTrips])
	if err != nil {
		return calendarRecoverySnapshot{}, err
	}
	tripCounts := map[string]int{}
	lineSets := map[string]map[string]bool{}
	for _, row := range tripRows {
		tripID := strings.TrimSpace(row.Values["trip_id"])
		if tripID != "" && plan.removed[tripID] {
			continue
		}
		sid := strings.TrimSpace(row.Values["service_id"])
		if sid == "" {
			continue
		}
		tripCounts[sid]++
		if routeID := strings.TrimSpace(row.Values["route_id"]); routeID != "" {
			if lineSets[sid] == nil {
				lineSets[sid] = map[string]bool{}
			}
			lineSets[sid][labelOr(routeLabels, routeID)] = true
		}
	}

	calRows, err := fileRows(zr, FileCalendar, plan.byFile[FileCalendar])
	if err != nil {
		return calendarRecoverySnapshot{}, err
	}
	weeklyByID := make(map[string]weeklySchedule, len(calRows))
	for _, row := range calRows {
		sid := strings.TrimSpace(row.Values["service_id"])
		if sid == "" {
			continue
		}
		var w weeklySchedule
		for i, col := range dayColumns {
			w.days[i] = row.Values[col] == "1"
		}
		w.start, _ = parseGTFSDate(row.Values["start_date"])
		w.end, _ = parseGTFSDate(row.Values["end_date"])
		weeklyByID[sid] = w
	}

	calDateRows, err := fileRows(zr, FileCalendarDates, plan.byFile[FileCalendarDates])
	if err != nil {
		return calendarRecoverySnapshot{}, err
	}
	addedByService := map[string][]time.Time{}
	cancelledByService := map[string]map[time.Time]bool{}
	for _, row := range calDateRows {
		sid, date := row.Values["service_id"], row.Values["date"]
		day, ok := parseGTFSDate(date)
		if !ok || plan.removedCalDates[CalendarDateKey(sid, date)] {
			continue
		}
		switch row.Values["exception_type"] {
		case "1":
			addedByService[sid] = append(addedByService[sid], day)
		case "2":
			if cancelledByService[sid] == nil {
				cancelledByService[sid] = map[time.Time]bool{}
			}
			cancelledByService[sid][day] = true
		}
	}

	cutoff := today.AddDate(0, 0, calendarExpiringWindowDays)
	issues := []CalendarRecoveryIssue{}
	issueByID := map[string]CalendarRecoveryIssue{}

	for sid, count := range tripCounts {
		w := weeklyByID[sid]
		cancelled := cancelledByService[sid]
		added := addedByService[sid]

		var effStart, effEnd time.Time
		hasAny := false
		if !w.start.IsZero() && !w.end.IsZero() {
			if d, ok := firstActiveInWeekly(w.start, w.end, w.days, cancelled); ok {
				effStart, hasAny = d, true
			}
			if d, ok := lastActiveInWeekly(w.start, w.end, w.days, cancelled); ok {
				effEnd = d
			}
		}
		for _, d := range added {
			if !hasAny {
				effStart, effEnd, hasAny = d, d, true
				continue
			}
			if d.Before(effStart) {
				effStart = d
			}
			if d.After(effEnd) {
				effEnd = d
			}
		}

		reason := ""
		switch {
		case !hasAny:
			if !w.end.IsZero() && w.end.Before(today) {
				reason = CalendarIssueExpired
			} else {
				reason = CalendarIssueMissing
			}
		case effEnd.Before(today):
			reason = CalendarIssueExpired
		case !effEnd.After(cutoff):
			reason = CalendarIssueExpiring
		default:
			continue
		}

		days := make([]bool, 7)
		copy(days, w.days[:])
		startText, endText := "", ""
		if hasAny {
			startText = effStart.Format("20060102")
			endText = effEnd.Format("20060102")
		}
		issue := CalendarRecoveryIssue{
			ServiceID: sid,
			Reason:    reason,
			TripCount: count,
			Lines:     sortedNames(lineSets[sid]),
			StartDate: startText,
			EndDate:   endText,
			Days:      days,
		}
		issues = append(issues, issue)
		issueByID[sid] = issue
	}

	slices.SortFunc(issues, func(a, b CalendarRecoveryIssue) int {
		return cmp.Or(cmp.Compare(reasonPriority(a.Reason), reasonPriority(b.Reason)), naturalCompare(a.ServiceID, b.ServiceID))
	})

	return calendarRecoverySnapshot{
		recovery: CalendarRecovery{
			Revision: calendarRecoveryRevision(zr, path, source, stored, today),
			Issues:   issues,
		},
		issueByID: issueByID,
		cancelled: cancelledByService,
	}, nil
}

func validServiceID(sid string) bool {
	return sid != "" && strings.TrimSpace(sid) == sid &&
		utf8.RuneCountInString(sid) <= maxPanelName &&
		!strings.ContainsFunc(sid, unicode.IsControl)
}

func validateCalendarRecoveryRequest(confirmed bool, reference string, periods []CalendarRecoveryPeriod) (string, error) {
	if !confirmed {
		return "", calendarRecoveryInputError{"Operator confirmation is required before saving calendar recovery."}
	}
	ref := strings.TrimSpace(reference)
	if ref == "" || utf8.RuneCountInString(ref) > maxRecoveryReferenceLength || strings.ContainsFunc(ref, unicode.IsControl) {
		return "", calendarRecoveryInputError{"Enter a valid operator source reference (1 to 500 characters)."}
	}
	if len(periods) == 0 {
		return "", calendarRecoveryInputError{"Provide at least one calendar period to recover."}
	}
	seen := make(map[string]bool, len(periods))
	for _, period := range periods {
		if !validServiceID(period.ServiceID) {
			return "", calendarRecoveryInputError{"Each period must name a valid service ID."}
		}
		if seen[period.ServiceID] {
			return "", calendarRecoveryInputError{"Each calendar ID can appear only once."}
		}
		seen[period.ServiceID] = true
		change := serviceChange{Days: period.Days, StartDate: period.StartDate, EndDate: period.EndDate}
		if !change.serviceValid() {
			return "", calendarRecoveryInputError{serviceDatesMessage}
		}
	}
	return ref, nil
}

func validateCalendarRecoveryPeriods(periods []CalendarRecoveryPeriod, snap calendarRecoverySnapshot, today time.Time) ([]map[string]string, error) {
	rows := make([]map[string]string, 0, len(periods))
	for _, period := range periods {
		if _, ok := snap.issueByID[period.ServiceID]; !ok {
			return nil, calendarRecoveryInputError{"Select only calendars that need review."}
		}
		start, ok1 := parseGTFSDate(period.StartDate)
		end, ok2 := parseGTFSDate(period.EndDate)
		if !ok1 || !ok2 || end.Before(start) || len(period.Days) != 7 || !slices.Contains(period.Days, true) {
			return nil, calendarRecoveryInputError{serviceDatesMessage}
		}
		if !hasUpcomingWeeklyService(start, end, [7]bool(period.Days), snap.cancelled[period.ServiceID], today) {
			return nil, calendarRecoveryInputError{"Each calendar must include an upcoming trip after cancellations."}
		}
		row := serviceValues(serviceChange{Days: period.Days, StartDate: period.StartDate, EndDate: period.EndDate})
		row["service_id"] = period.ServiceID
		rows = append(rows, row)
	}
	return rows, nil
}

// Read the merged tables before taking a write lock. The catalog may use
// the same database pool, so never request a second connection inside change.
func (m *Module) recoverySnapshot(ctx context.Context, feedID string, today time.Time) (calendarRecoverySnapshot, error) {
	var snap calendarRecoverySnapshot
	path, source, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil {
		return snap, err
	}
	if path == "" {
		return snap, ErrNoFeedFile
	}
	stored, err := m.storedEdits(ctx, feedID, "")
	if err != nil {
		return snap, err
	}
	err = withZip(path, func(zr *zip.Reader) error {
		var err error
		snap, err = analyzeCalendarRecovery(zr, path, source, stored, today)
		return err
	})
	snap.path, snap.source, snap.stored = path, source, stored
	return snap, err
}

func (m *Module) recoverCalendar(ctx context.Context, feedID, revision string, periods []CalendarRecoveryPeriod) error {
	today := m.today()
	snap, err := m.recoverySnapshot(ctx, feedID, today)
	if err != nil {
		return err
	}
	if revision != snap.recovery.Revision {
		return ErrStaleCalendarRecovery
	}
	rows, err := validateCalendarRecoveryPeriods(periods, snap, today)
	if err != nil {
		return err
	}
	path, source, err := m.catalog.UpstreamFile(ctx, feedID)
	if err != nil {
		return err
	}
	if path != snap.path || source != snap.source {
		return ErrStaleCalendarRecovery
	}
	return m.change(ctx, feedID, func(tx pgx.Tx) error {
		current, err := queryStoredEdits(ctx, tx, feedID, "")
		if err != nil {
			return err
		}
		if !slices.Equal(current, snap.stored) || !today.Equal(m.today()) {
			return ErrStaleCalendarRecovery
		}
		if err := replaceRows(ctx, tx, feedID, FileCalendar, rows); err != nil {
			return err
		}
		return markUnpublished(ctx, tx, feedID)
	})
}

func (p *panel) getCalendarRecovery(w http.ResponseWriter, r *http.Request, _ *auth.User, feed *feeds.Feed) {
	snap, err := p.m.recoverySnapshot(r.Context(), feed.ID, p.m.today())
	if errors.Is(err, ErrNoFeedFile) {
		httpx.Error(w, http.StatusConflict, ErrNoFeedFile.Error())
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, snap.recovery)
}

func (p *panel) saveCalendarRecovery(w http.ResponseWriter, r *http.Request, user *auth.User, feed *feeds.Feed) {
	var body struct {
		Revision  string                   `json:"revision"`
		Confirmed bool                     `json:"confirmed"`
		Reference string                   `json:"reference"`
		Periods   []CalendarRecoveryPeriod `json:"periods"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	ref, err := validateCalendarRecoveryRequest(body.Confirmed, body.Reference, body.Periods)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}
	if err := p.m.recoverCalendar(r.Context(), feed.ID, body.Revision, body.Periods); err != nil {
		var inputErr calendarRecoveryInputError
		switch {
		case errors.Is(err, ErrNoFeedFile):
			httpx.Error(w, http.StatusConflict, ErrNoFeedFile.Error())
		case errors.Is(err, ErrStaleCalendarRecovery):
			httpx.Error(w, http.StatusConflict, ErrStaleCalendarRecovery.Error())
		case errors.As(err, &inputErr):
			httpx.BadRequest(w, inputErr.Error())
		default:
			httpx.Internal(w, r, err)
		}
		return
	}
	if !p.audit(w, r, user, &feed.ID, "recover_calendar", ref, map[string]any{
		"editor":    user.Email,
		"reference": ref,
		"periods":   body.Periods,
	}) {
		return
	}
	httpx.NoContent(w)
}
