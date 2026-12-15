package publishing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
)

// RefreshOutcome says what a refresh did for one city.
type RefreshOutcome string

const (
	RefreshUnchanged          RefreshOutcome = "unchanged"
	RefreshPublished          RefreshOutcome = "published"
	RefreshHeld               RefreshOutcome = "held"
	RefreshNoPublishableFeeds RefreshOutcome = "no_publishable_feeds"
	RefreshPublishFailed      RefreshOutcome = "publish_failed"
	RefreshInProgress         RefreshOutcome = "in_progress"
	RefreshFailed             RefreshOutcome = "failed"
)

// RefreshResult is the outcome for one city. Detail is the release error or failure code, if any.
type RefreshResult struct {
	CityID  string
	Outcome RefreshOutcome
	Detail  string
}

const (
	// Keeps two API instances, or the scheduler and the command, from refreshing at once.
	refreshLockKey int64 = 7_215_004_991
	dateLayout           = "2006-01-02"
	// Warns this long before published data runs out.
	expiryWarningDays = 14
)

// RefreshAll checks every source of every city with an active release again, re-applies the corrections to changed
// files, and publishes a city when its data changed or its engine is old. A city whose draft edits are unpublished
// is left alone, and a city paused by a rollback is only reported. It returns nothing when another refresh runs.
func (m *Module) RefreshAll(ctx context.Context, today time.Time) ([]RefreshResult, error) {
	results, ok, err := withLock(ctx, m.pool, refreshLockKey, func() ([]RefreshResult, error) {
		active, err := m.activeReleases(ctx)
		if err != nil {
			return nil, err
		}
		var out []RefreshResult
		for _, r := range active {
			res, err := m.refresh(ctx, r, today)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if errors.Is(err, ErrPublishInProgress) {
					res = RefreshResult{CityID: r.CityID, Outcome: RefreshInProgress}
				} else {
					// One city's failure must not stop the others from refreshing.
					slog.Error("refreshing city failed", "city", r.CityID, "error", err)
					res = RefreshResult{CityID: r.CityID, Outcome: RefreshFailed, Detail: errUnexpected}
				}
			}
			out = append(out, res)
			m.alertRefresh(ctx, r, res, today)
		}
		m.pruneOldFeedFiles(ctx)
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		slog.Warn("another refresh is running; skipping this one")
		return []RefreshResult{}, nil
	}
	return results, nil
}

// RepublishAll builds every city with an active release again from its map, whatever its data and age, and ignores
// a pause left by a rollback. It is used after a restore, when the engines are gone.
func (m *Module) RepublishAll(ctx context.Context, today time.Time) ([]RefreshResult, error) {
	active, err := m.activeReleases(ctx)
	if err != nil {
		return nil, err
	}
	var out []RefreshResult
	for _, r := range active {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		res := RefreshResult{CityID: r.CityID}
		published, err := m.RebuildActive(ctx, r.CityID, today)
		switch {
		case errors.Is(err, ErrPublishInProgress):
			res.Outcome = RefreshInProgress
		case err != nil:
			slog.Error("republishing city failed", "city", r.CityID, "error", err)
			res.Outcome, res.Detail = RefreshFailed, errUnexpected
		case published.Status == StatusActive:
			res.Outcome = RefreshPublished
		default:
			res.Outcome, res.Detail = RefreshPublishFailed, published.Error
		}
		out = append(out, res)
	}
	return out, nil
}

// RunScheduler runs RefreshAll every day at the configured local time until ctx ends. It does nothing when no time is set.
func (m *Module) RunScheduler(ctx context.Context) {
	if m.cfg.RefreshAt == "" {
		return
	}
	at, err := time.Parse("15:04", m.cfg.RefreshAt)
	if err != nil {
		slog.Error("refresh time is not a time; scheduled refreshes are off", "value", m.cfg.RefreshAt)
		return
	}
	for {
		now := time.Now()
		next := nextRun(now, at.Hour(), at.Minute())
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(now)):
		}
		results, err := m.RefreshAll(ctx, todayOf(time.Now()))
		if err != nil && ctx.Err() == nil {
			// The next night's run may well work, so this must not end the loop.
			slog.Error("scheduled refresh failed", "error", err)
		} else if err == nil {
			slog.Info("scheduled refresh finished", "cities", len(results))
		}
	}
}

// nextRun is the first time at hour:minute after now, on now's day or the next one.
func nextRun(now time.Time, hour, minute int) time.Time {
	today := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if today.After(now) {
		return today
	}
	return today.AddDate(0, 0, 1)
}

// todayOf is the calendar date of t at midnight UTC: the only part of a date the feeds care about.
// Today is the date publishes and refreshes treat as today.
func Today() time.Time { return todayOf(time.Now()) }

func todayOf(t time.Time) time.Time {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
}

func (m *Module) activeReleases(ctx context.Context) ([]*Release, error) {
	return m.releases(ctx, `SELECT `+releaseColumns+` FROM publishing.releases WHERE status = 'active' ORDER BY city_id`)
}

// refresh is one city's pass. It returns ErrPublishInProgress when a publish of the city holds the lock.
func (m *Module) refresh(ctx context.Context, active *Release, today time.Time) (RefreshResult, error) {
	res := RefreshResult{CityID: active.CityID, Outcome: RefreshUnchanged}
	if err := m.checkSources(ctx, active.CityID); err != nil {
		return res, err
	}
	if active.Pinned {
		res.Outcome = RefreshHeld
		return res, nil
	}
	sel, err := m.feeds.Publishable(ctx, active.CityID, today)
	if err != nil {
		return res, err
	}
	if len(sel.Feeds) == 0 {
		res.Outcome = RefreshNoPublishableFeeds
		return res, nil
	}
	changed := !sameSet(shaSet(releaseFeeds(sel.Feeds)), shaSet(active.Feeds))
	old := time.Since(active.CreatedAt) > m.maxReleaseAge
	if !changed && !old {
		return res, nil
	}
	release, err := m.Publish(ctx, active.CityID, active.MapPath, today)
	if err != nil {
		return res, err
	}
	if release.Status == StatusActive {
		res.Outcome = RefreshPublished
	} else {
		res.Outcome, res.Detail = RefreshPublishFailed, release.Error
	}
	return res, nil
}

// checkSources reads every feed's source again. Where panel corrections exist, they are applied to the new file and
// checked as well, so a refresh keeps the corrections on top of changed source data.
func (m *Module) checkSources(ctx context.Context, cityID string) error {
	sources, err := m.feeds.Sources(ctx, cityID)
	if err != nil {
		return err
	}
	feedIDs := make([]string, 0, len(sources))
	for _, s := range sources {
		feedIDs = append(feedIDs, s.FeedID)
	}
	unpublished, err := m.editor.UnpublishedFeeds(ctx, feedIDs)
	if err != nil {
		return err
	}
	for _, s := range sources {
		// Draft changes waiting in the panel stay untouched until an administrator publishes or drops them.
		if unpublished[s.FeedID] {
			continue
		}
		upstream, err := m.feeds.Check(ctx, s.FeedID, s.Source)
		if err != nil {
			return err
		}
		if upstream.StoredPath == "" {
			continue
		}
		edits, err := m.editor.CountEdits(ctx, s.FeedID)
		if err != nil {
			return err
		}
		if edits == 0 {
			continue
		}
		built, err := m.editor.Build(ctx, s.FeedID)
		if err != nil {
			return err
		}
		if built == "" {
			continue
		}
		_, err = m.feeds.CheckRecorded(ctx, s.FeedID, built, feeds.SourcePanel)
		os.Remove(built)
		if err != nil {
			return err
		}
	}
	return nil
}

// alertRefresh stores and sends what an operator should know after a city's refresh.
func (m *Module) alertRefresh(ctx context.Context, r *Release, res RefreshResult, today time.Time) {
	messages, err := m.refreshMessages(ctx, r, res, today)
	if err != nil {
		slog.Error("could not collect refresh alerts", "city", r.CityID, "error", err)
		return
	}
	label := r.CityID
	if city, err := m.cities.ByID(ctx, r.CityID); err == nil {
		label = city.Name
	}
	if err := m.Raise(ctx, r.CityID, label, messages); err != nil {
		slog.Error("could not store alerts", "city", r.CityID, "error", err)
	}
}

func (m *Module) refreshMessages(ctx context.Context, r *Release, res RefreshResult, today time.Time) ([]string, error) {
	var messages []string
	switch res.Outcome {
	case RefreshHeld:
		messages = append(messages, "Automatic publishing is stopped because of the return to the previous version. Publish by hand once the data is fixed.")
	case RefreshNoPublishableFeeds:
		messages = append(messages, "No valid data is left to publish. The running engine did not change, but it may be running on expired data.")
	case RefreshPublishFailed:
		messages = append(messages, fmt.Sprintf("Automatic publishing failed (%s). The running engine did not change.", res.Detail))
	case RefreshFailed:
		messages = append(messages, fmt.Sprintf("Automatic refresh failed (%s).", res.Detail))
	}

	list, err := m.feeds.ByCity(ctx, r.CityID)
	if err != nil {
		return nil, err
	}
	for _, f := range list {
		latest, err := m.feeds.Latest(ctx, f.ID)
		if err != nil {
			return nil, err
		}
		if latest != nil && latest.Status == feeds.Rejected && sameDay(latest.CheckedForDate, today) {
			code := latest.RejectionCode
			if code == "" {
				code = feeds.RejectValidationFailed
			}
			messages = append(messages, fmt.Sprintf("%s: the source data was rejected. %s The last good data, if any, stays published.", f.Name, feeds.Explain(code)))
		}
	}

	sel, err := m.feeds.Publishable(ctx, r.CityID, today)
	if err != nil {
		return nil, err
	}
	limit := today.AddDate(0, 0, expiryWarningDays)
	for _, f := range sel.Feeds {
		if f.ServiceEnd != nil && !f.ServiceEnd.After(limit) {
			messages = append(messages, fmt.Sprintf("%s: the data’s service period ends on %s. New data is needed.", f.Name, f.ServiceEnd.Format(dateLayout)))
		}
	}

	published := make([]string, 0, len(r.Feeds))
	for _, f := range r.Feeds {
		published = append(published, f.Name)
	}
	for _, name := range sel.Excluded {
		if slices.Contains(published, name) {
			messages = append(messages, fmt.Sprintf("%s: the published data is no longer valid and is leaving publishing.", name))
		}
	}
	return messages, nil
}

type feedPruner interface {
	PruneStoredFiles(ctx context.Context, keepSHAs map[string]bool) (int, error)
}

// pruneOldFeedFiles removes unreferenced stored feed zips, always keeping the active release's and those of the last 5
// superseded versions per city. Releases with the same data count once: a rollback skips them to reach other data.
func (m *Module) pruneOldFeedFiles(ctx context.Context) {
	pruner, ok := m.feeds.(feedPruner)
	if !ok {
		return
	}
	rels, err := m.releases(ctx, `
		SELECT `+releaseColumns+` FROM publishing.releases WHERE status = 'active'
		UNION ALL
		SELECT `+releaseColumns+` FROM (
			SELECT `+releaseColumns+`, row_number() OVER (PARTITION BY city_id ORDER BY created_at DESC) AS rn FROM (
				SELECT DISTINCT ON (city_id, feeds) `+releaseColumns+`
				FROM publishing.releases WHERE status = 'superseded' ORDER BY city_id, feeds, created_at DESC
			) versions
		) recent WHERE rn <= 5`)
	if err != nil {
		slog.Warn("could not list releases for feed pruning", "error", err)
		return
	}
	keep := map[string]bool{}
	for _, r := range rels {
		for _, f := range r.Feeds {
			keep[f.Sha256] = true
		}
	}
	if n, err := pruner.PruneStoredFiles(ctx, keep); err != nil {
		slog.Warn("could not prune old feed files", "error", err)
	} else if n > 0 {
		slog.Info("pruned old feed files", "removed", n)
	}
}

func sameDay(a, b time.Time) bool { return a.Format(dateLayout) == b.Format(dateLayout) }
