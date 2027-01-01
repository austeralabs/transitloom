package feeds

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/austeralabs/transitloom/internal/platform/ids"
	"github.com/austeralabs/transitloom/internal/platform/process"
)

// Status is whether a check's file may be published.
type Status string

const (
	Accepted Status = "accepted"
	Rejected Status = "rejected"
)

// Where a file came from. Panel and Blank are recorded for files the panel built; Upload for files an administrator sent.
// Files with another source record the address or local path they were read from.
const (
	SourcePanel  = "panel"
	SourceBlank  = "blank"
	SourceUpload = "upload"
)

// Why a file could not be validated at all. A rejection for findings uses RejectValidationFailed instead.
const (
	RejectDownloadFailed   = "download_failed"
	RejectTooLarge         = "too_large"
	RejectNotAZip          = "not_a_zip"
	RejectValidatorFailed  = "validator_failed"
	RejectValidationFailed = "validation_failed"
)

const (
	userAgent         = "Transitloom/1.0"
	samplesPerFinding = 3
	dateLayout        = "2006-01-02"
	// The validator only warns when the regular timetable does not cover the next 7 days: it has ended, ends sooner or
	// starts later. Such a feed is not published.
	noServiceSoon = "trip_coverage_not_active_for_next7_days"
)

var errValidatorFailed = errors.New("the validator failed")

// Check is one attempt to bring in a feed.
type Check struct {
	ID             string
	FeedID         string
	Source         string
	CheckedAt      time.Time
	CheckedForDate time.Time
	Status         Status
	// RejectionCode is set when the file was rejected; see the Reject constants.
	RejectionCode string
	SHA256        string
	SizeBytes     *int64
	ServiceStart  *time.Time
	ServiceEnd    *time.Time
	// StoredPath is relative to the feeds directory. Only accepted files are published.
	StoredPath string
	Findings   []Finding
}

// Finding is one kind of notice the validator raised, with a few examples.
type Finding struct {
	Code     string          `json:"code"`
	Severity string          `json:"severity"`
	Count    int             `json:"count"`
	Samples  json.RawMessage `json:"samples"`
	// UnreadFiles are the tables this finding kept the validator from reading.
	UnreadFiles []string `json:"unreadFiles,omitempty"`
}

const checkColumns = `id, feed_id, source, coalesce(sha256, ''), coalesce(stored_path, ''), size_bytes, checked_for_date,
	checked_at, status, coalesce(rejection_code, ''), service_start, service_end, findings`

func scanCheck(row pgx.Row) (*Check, error) {
	var c Check
	var status string
	var findings []byte
	err := row.Scan(&c.ID, &c.FeedID, &c.Source, &c.SHA256, &c.StoredPath, &c.SizeBytes, &c.CheckedForDate,
		&c.CheckedAt, &status, &c.RejectionCode, &c.ServiceStart, &c.ServiceEnd, &findings)
	if err != nil {
		return nil, err
	}
	c.Status = Status(status)
	if err := json.Unmarshal(findings, &c.Findings); err != nil {
		return nil, err
	}
	return &c, nil
}

// Check downloads the feed at source (an http(s) address or a local file path), validates it and records the attempt.
// Only trusted operators may choose a source: an address is fetched as given.
func (m *Module) Check(ctx context.Context, feedID, source string) (*Check, error) {
	return m.checkFrom(ctx, feedID, source, func(ctx context.Context, dst string) string {
		if u, err := url.Parse(source); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			return m.download(ctx, u, dst)
		}
		return m.copyLocal(source, dst)
	})
}

// CheckUpload checks a file an administrator sent. It is recorded with the source SourceUpload.
func (m *Module) CheckUpload(ctx context.Context, feedID, name string, r io.Reader) (*Check, error) {
	slog.Info("checking uploaded feed", "file", name)
	return m.checkFrom(ctx, feedID, SourceUpload, func(_ context.Context, dst string) string {
		return m.copyTo(r, dst)
	})
}

// CheckRecorded checks a local file the panel built, and records it with recordedSource (SourcePanel or SourceBlank).
func (m *Module) CheckRecorded(ctx context.Context, feedID, path, recordedSource string) (*Check, error) {
	return m.checkFrom(ctx, feedID, recordedSource, func(_ context.Context, dst string) string {
		return m.copyLocal(path, dst)
	})
}

// checkFrom runs fetch into a fresh work directory, validates the file and records the check. Failed attempts
// are recorded too; the work directory is removed either way.
func (m *Module) checkFrom(ctx context.Context, feedID, recorded string, fetch func(context.Context, string) string) (*Check, error) {
	feed, err := m.ByID(ctx, feedID)
	if err != nil {
		return nil, err
	}
	work := filepath.Join(m.dir, "tmp", ids.New())
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	c, err := m.run(ctx, feed, recorded, today(), fetch, work)
	if err != nil {
		return nil, err
	}
	c.CheckedAt = time.Now().UTC()
	if err := m.record(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (m *Module) run(ctx context.Context, feed *Feed, recorded string, day time.Time, fetch func(context.Context, string) string, work string) (*Check, error) {
	c := &Check{ID: ids.New(), FeedID: feed.ID, Source: recorded, CheckedForDate: day, Status: Rejected}
	zipPath := filepath.Join(work, "feed.zip")
	code := fetch(ctx, zipPath)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if code != "" {
		c.RejectionCode = code
		return c, nil
	}

	size, sha, err := digest(zipPath)
	if err != nil {
		return nil, err
	}
	c.SizeBytes, c.SHA256 = &size, sha
	if code := m.zipProblem(zipPath); code != "" {
		c.RejectionCode = code
		return c, nil
	}

	outDir := filepath.Join(work, "report")
	if err := os.Mkdir(outDir, 0o755); err != nil {
		return nil, err
	}
	report, err := m.validate(ctx, zipPath, outDir, day)
	if errors.Is(err, errValidatorFailed) {
		c.RejectionCode = RejectValidatorFailed
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	uncounted, err := report.uncounted(zipPath)
	if err != nil {
		return nil, err
	}
	if c.Findings, err = report.findings(uncounted); err != nil {
		return nil, err
	}
	c.ServiceStart, c.ServiceEnd = parseDay(report.Summary.FeedInfo.WindowStart), parseDay(report.Summary.FeedInfo.WindowEnd)

	// Kept under its content hash, so the same file is stored once. Rejected files are kept too: the panel corrects them.
	stored := filepath.Join(feed.CityID, feed.ID, sha+".zip")
	dst := filepath.Join(m.dir, stored)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	if err := os.Rename(zipPath, dst); err != nil {
		return nil, err
	}
	c.StoredPath = stored

	if accepted(c.Findings) {
		c.Status = Accepted
	} else {
		c.RejectionCode = RejectValidationFailed
	}
	return c, nil
}

func accepted(findings []Finding) bool {
	for _, f := range findings {
		if f.Severity == "ERROR" || f.Code == noServiceSoon {
			return false
		}
	}
	return true
}

// download fetches an address into dst. The address is only logged by host: it may carry an access key.
func (m *Module) download(ctx context.Context, u *url.URL, dst string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return RejectDownloadFailed
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := m.client.Do(req)
	if err != nil {
		slog.Warn("could not download feed", "host", u.Host, "error", cause(err))
		return RejectDownloadFailed
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		slog.Warn("feed download returned an error status", "host", u.Host, "status", resp.StatusCode)
		return RejectDownloadFailed
	}
	return m.copyTo(resp.Body, dst)
}

func (m *Module) copyLocal(path, dst string) string {
	f, err := os.Open(path)
	if err != nil {
		slog.Warn("could not open feed file", "error", err)
		return RejectDownloadFailed
	}
	defer f.Close()
	return m.copyTo(f, dst)
}

// copyTo copies at most maxDownload bytes and reports RejectTooLarge for more.
func (m *Module) copyTo(src io.Reader, dst string) string {
	out, err := os.Create(dst)
	if err != nil {
		slog.Error("could not create feed file", "error", err)
		return RejectDownloadFailed
	}
	n, err := io.Copy(out, io.LimitReader(src, m.maxDownload+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		slog.Warn("could not read feed", "error", cause(err))
		return RejectDownloadFailed
	}
	if n > m.maxDownload {
		return RejectTooLarge
	}
	return ""
}

// cause drops the address that net/http puts in its errors.
func cause(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func digest(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return n, hex.EncodeToString(h.Sum(nil)), err
}

// zipProblem returns RejectNotAZip for a file that is not a readable zip, and RejectTooLarge when its contents
// declare or decompress to more than maxUncompressed bytes.
func (m *Module) zipProblem(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return RejectNotAZip
	}
	defer zr.Close()
	var total int64
	for _, f := range zr.File {
		if f.UncompressedSize64 > uint64(m.maxUncompressed) {
			return RejectTooLarge
		}
		rc, err := f.Open()
		if err != nil {
			return RejectNotAZip
		}
		remaining := m.maxUncompressed - total
		n, err := io.Copy(io.Discard, io.LimitReader(rc, remaining+1))
		rc.Close()
		if err != nil {
			return RejectNotAZip
		}
		total += n
		if total > m.maxUncompressed {
			return RejectTooLarge
		}
	}
	return ""
}

// validatorReport is the part of the validator's report.json that is read.
type validatorReport struct {
	Summary struct {
		FeedInfo struct {
			WindowStart string `json:"feedServiceWindowStart"`
			WindowEnd   string `json:"feedServiceWindowEnd"`
		} `json:"feedInfo"`
		Counts map[string]int `json:"counts"`
	} `json:"summary"`
	Notices []notice `json:"notices"`
}

type notice struct {
	Code          string            `json:"code"`
	Severity      string            `json:"severity"`
	TotalNotices  int               `json:"totalNotices"`
	SampleNotices []json.RawMessage `json:"sampleNotices"`
}

func (r *validatorReport) findings(uncounted []string) ([]Finding, error) {
	out := make([]Finding, 0, len(r.Notices))
	for _, n := range r.Notices {
		samples := n.SampleNotices
		if len(samples) > samplesPerFinding {
			samples = samples[:samplesPerFinding]
		}
		if samples == nil {
			samples = []json.RawMessage{}
		}
		raw, err := json.Marshal(samples)
		if err != nil {
			return nil, err
		}
		out = append(out, Finding{Code: n.Code, Severity: n.Severity, Count: n.TotalNotices, Samples: raw, UnreadFiles: n.unreadFiles(uncounted)})
	}
	return out, nil
}

// validate runs the validator script on zipPath and reads its report. A validator that fails, times out or
// reports internal errors gives errValidatorFailed: a clean-looking report from a crashed rule cannot be trusted.
func (m *Module) validate(ctx context.Context, zipPath, outDir string, day time.Time) (*validatorReport, error) {
	res, err := process.Run(ctx, m.validator, []string{zipPath, outDir, day.Format(dateLayout)}, m.validatorTimeout)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		slog.Error("the validator did not finish", "error", err)
		return nil, errValidatorFailed
	}
	if res.ExitCode != 0 {
		slog.Error("the validator failed", "exit", res.ExitCode, "stderr", res.Error)
		return nil, errValidatorFailed
	}

	raw, err := os.ReadFile(filepath.Join(outDir, "report.json"))
	if err != nil {
		slog.Error("the validator wrote no report", "error", err)
		return nil, errValidatorFailed
	}
	var report validatorReport
	if err := json.Unmarshal(raw, &report); err != nil || report.Notices == nil {
		slog.Error("the validator report is not valid", "error", err)
		return nil, errValidatorFailed
	}

	if raw, err := os.ReadFile(filepath.Join(outDir, "system_errors.json")); err == nil {
		var internal struct {
			Notices []json.RawMessage `json:"notices"`
		}
		if err := json.Unmarshal(raw, &internal); err != nil || len(internal.Notices) > 0 {
			slog.Error("the validator reported internal errors", "error", err)
			return nil, errValidatorFailed
		}
	}
	return &report, nil
}

func (m *Module) record(ctx context.Context, c *Check) error {
	findings := c.Findings
	if findings == nil {
		findings = []Finding{}
	}
	raw, err := json.Marshal(findings)
	if err != nil {
		return err
	}
	_, err = m.pool.Exec(ctx, `INSERT INTO feeds.checks (id, feed_id, source, sha256, stored_path, size_bytes,
		checked_for_date, checked_at, status, rejection_code, service_start, service_end, findings)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		c.ID, c.FeedID, c.Source, nilIfEmpty(c.SHA256), nilIfEmpty(c.StoredPath), c.SizeBytes, c.CheckedForDate,
		c.CheckedAt, string(c.Status), nilIfEmpty(c.RejectionCode), c.ServiceStart, c.ServiceEnd, raw)
	return err
}

// publishableFilter selects the checks that may be published: accepted, not an empty start, and for panel
// files only those made after the corrections were dropped. It refers to the checks table's columns.
const publishableFilter = `status = 'accepted' AND source <> 'blank'
	AND (source <> 'panel' OR checked_at > coalesce((SELECT corrections_dropped_at FROM feeds.feeds WHERE id = feed_id), '-infinity'::timestamptz))`

// Latest returns the newest check of any status, or nil when the feed was never checked.
func (m *Module) Latest(ctx context.Context, feedID string) (*Check, error) {
	return m.oneCheck(ctx, `SELECT `+checkColumns+` FROM feeds.checks WHERE feed_id = $1 ORDER BY checked_at DESC LIMIT 1`, feedID)
}

// LatestAccepted returns the newest check that may be published, or nil. A newer rejected check does not displace it.
func (m *Module) LatestAccepted(ctx context.Context, feedID string) (*Check, error) {
	return m.oneCheck(ctx, `SELECT `+checkColumns+` FROM feeds.checks WHERE feed_id = $1 AND `+publishableFilter+` ORDER BY checked_at DESC LIMIT 1`, feedID)
}

// History returns every check of the feed, newest first.
func (m *Module) History(ctx context.Context, feedID string) ([]*Check, error) {
	rows, err := m.pool.Query(ctx, `SELECT `+checkColumns+` FROM feeds.checks WHERE feed_id = $1 ORDER BY checked_at DESC`, feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Check
	for rows.Next() {
		c, err := scanCheck(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (m *Module) oneCheck(ctx context.Context, sql string, args ...any) (*Check, error) {
	c, err := scanCheck(m.pool.QueryRow(ctx, sql, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

// PublishableFeed is a feed's file that a release may use.
type PublishableFeed struct {
	Name        string
	Path        string
	SHA256      string
	ServiceEnd  *time.Time
	RealtimeURL *string
}

// Selection is what a release is built from: the feeds with a usable file, and the names of those without one.
type Selection struct {
	Feeds    []PublishableFeed
	Excluded []string
}

// Publishable picks each feed's newest publishable file whose service period has not ended by day.
// Feeds without one are listed in Excluded.
func (m *Module) Publishable(ctx context.Context, cityID string, day time.Time) (Selection, error) {
	rows, err := m.pool.Query(ctx, `SELECT f.name, f.realtime_url, c.stored_path, c.sha256, c.service_end
		FROM feeds.feeds f
		LEFT JOIN LATERAL (SELECT stored_path, sha256, service_end FROM feeds.checks
			WHERE feed_id = f.id AND `+publishableFilter+` ORDER BY checked_at DESC LIMIT 1) c ON true
		WHERE f.city_id = $1 ORDER BY f.name`, cityID)
	if err != nil {
		return Selection{}, err
	}
	defer rows.Close()

	var sel Selection
	for rows.Next() {
		var name string
		var realtime, stored, sha *string
		var end *time.Time
		if err := rows.Scan(&name, &realtime, &stored, &sha, &end); err != nil {
			return Selection{}, err
		}
		if stored == nil || end == nil || end.Before(day) {
			sel.Excluded = append(sel.Excluded, name)
			continue
		}
		path := filepath.Join(m.dir, *stored)
		if _, err := os.Stat(path); err != nil {
			sel.Excluded = append(sel.Excluded, name)
			continue
		}
		sel.Feeds = append(sel.Feeds, PublishableFeed{Name: name, Path: path, SHA256: *sha, ServiceEnd: end, RealtimeURL: realtime})
	}
	return sel, rows.Err()
}

// UpstreamFile returns the newest stored file the feed's source gave, which panel corrections are applied to,
// and that source. The path is empty when there is none.
func (m *Module) UpstreamFile(ctx context.Context, feedID string) (path, source string, err error) {
	err = m.pool.QueryRow(ctx, `SELECT stored_path, source FROM feeds.checks
		WHERE feed_id = $1 AND source <> 'panel' AND stored_path IS NOT NULL ORDER BY checked_at DESC LIMIT 1`, feedID).Scan(&path, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return filepath.Join(m.dir, path), source, err
}

// UpstreamSource returns the address or path the feed was last read from, to go back to when corrections are
// dropped. Empty when there is none.
func (m *Module) UpstreamSource(ctx context.Context, feedID string) (string, error) {
	var source string
	err := m.pool.QueryRow(ctx, `SELECT source FROM feeds.checks WHERE feed_id = $1 AND source <> 'panel'
		ORDER BY checked_at DESC LIMIT 1`, feedID).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return source, err
}

// Version is an exact earlier file of a feed, identified by its hash.
type Version struct {
	Name   string
	SHA256 string
}

// Versions returns the stored files of the given earlier versions, to go back to them. ok is false when any of
// them is no longer stored.
func (m *Module) Versions(ctx context.Context, cityID string, versions []Version) (feeds []PublishableFeed, ok bool, err error) {
	for _, v := range versions {
		var stored string
		var realtime *string
		var end *time.Time
		err := m.pool.QueryRow(ctx, `SELECT c.stored_path, f.realtime_url, c.service_end FROM feeds.checks c
			JOIN feeds.feeds f ON f.id = c.feed_id
			WHERE c.sha256 = $1 AND c.stored_path IS NOT NULL AND f.city_id = $2 AND f.name = $3
			ORDER BY (c.status = 'accepted') DESC, (c.service_end IS NOT NULL) DESC, c.checked_at DESC LIMIT 1`,
			v.SHA256, cityID, v.Name).Scan(&stored, &realtime, &end)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		path := filepath.Join(m.dir, stored)
		if _, err := os.Stat(path); err != nil {
			return nil, false, nil
		}
		feeds = append(feeds, PublishableFeed{Name: v.Name, Path: path, SHA256: v.SHA256, ServiceEnd: end, RealtimeURL: realtime})
	}
	return feeds, true, nil
}

// FeedSource is a feed with the address or path it was last read from.
type FeedSource struct {
	FeedID string
	Name   string
	Source string
}

// Sources lists each feed read from an address or path (not built by the panel, started blank or uploaded).
func (m *Module) Sources(ctx context.Context, cityID string) ([]FeedSource, error) {
	rows, err := m.pool.Query(ctx, `SELECT f.id, f.name, c.source FROM feeds.feeds f
		JOIN LATERAL (SELECT source FROM feeds.checks WHERE feed_id = f.id AND source NOT IN ('panel', 'blank')
			ORDER BY checked_at DESC LIMIT 1) c ON true
		WHERE f.city_id = $1 AND c.source <> 'upload' ORDER BY f.name`, cityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FeedSource
	for rows.Next() {
		var s FeedSource
		if err := rows.Scan(&s.FeedID, &s.Name, &s.Source); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// PruneStoredFiles removes old stored feed zips on disk that are no longer needed by any feed's latest check,
// latest publishable check, latest upstream file, or any SHA-256 in keepSHAs (active and recent rollback releases).
// Files modified within the last hour are left untouched so an in-flight check is never disturbed.
func (m *Module) PruneStoredFiles(ctx context.Context, keepSHAs map[string]bool) (int, error) {
	protected := map[string]bool{}
	rows, err := m.pool.Query(ctx, `
		SELECT stored_path FROM (
			SELECT DISTINCT ON (feed_id) stored_path FROM feeds.checks WHERE stored_path IS NOT NULL ORDER BY feed_id, checked_at DESC
		) latest
		UNION
		SELECT stored_path FROM (
			SELECT DISTINCT ON (feed_id) stored_path FROM feeds.checks WHERE stored_path IS NOT NULL AND `+publishableFilter+` ORDER BY feed_id, checked_at DESC
		) accepted
		UNION
		SELECT stored_path FROM (
			SELECT DISTINCT ON (feed_id) stored_path FROM feeds.checks WHERE stored_path IS NOT NULL AND source <> 'panel' ORDER BY feed_id, checked_at DESC
		) upstream`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return 0, err
		}
		protected[p] = true
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return pruneDir(m.dir, protected, keepSHAs, time.Now().Add(-time.Hour))
}

func pruneDir(root string, protected, keepSHAs map[string]bool, cutoff time.Time) (int, error) {
	var removed int
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			if p != root && d.Name() == "tmp" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(d.Name()) != ".zip" {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		sha := d.Name()[:len(d.Name())-len(".zip")]
		if protected[rel] || keepSHAs[sha] {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().After(cutoff) {
			return nil
		}
		if err := os.Remove(p); err == nil {
			removed++
		}
		return nil
	})
	return removed, err
}

// today is the current date at midnight UTC: the only part of a date that matters to feeds.
func today() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func parseDay(s string) *time.Time {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return nil
	}
	return &t
}
