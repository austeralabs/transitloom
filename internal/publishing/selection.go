package publishing

import (
	"context"
	"fmt"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
)

// checks holds the final check for each feed in this run. A raw download is
// never a candidate when corrections must still be applied.
type candidates struct {
	automatic bool
	checks    map[string]*feeds.Check
	revisions map[string]string
}

// selectFeeds runs under the city lock. Nightly builds start from the live
// versions and may only substitute files checked in this run.
func (m *Module) selectFeeds(ctx context.Context, cityID string, today time.Time, active *Release, run candidates) (feeds.Selection, error) {
	list, err := m.feeds.ByCity(ctx, cityID)
	if err != nil {
		return feeds.Selection{}, err
	}
	live := map[string]string{}
	if active != nil {
		for _, f := range active.Feeds {
			live[f.Name] = f.Sha256
		}
	}

	// Manual publishes can also include newly imported sources. Read these
	// before the draft markers so a concurrent editor check cannot slip in.
	manual := make(map[string]feeds.PublishableFeed)
	if !run.automatic {
		base, err := m.feeds.Publishable(ctx, cityID, today)
		if err != nil {
			return feeds.Selection{}, err
		}
		for _, f := range base.Feeds {
			manual[f.Name] = f
		}
	}
	ids := make([]string, 0, len(list))
	for _, f := range list {
		ids = append(ids, f.ID)
	}
	drafts, err := m.editor.DraftRevisions(ctx, ids)
	if err != nil {
		return feeds.Selection{}, err
	}

	var sel feeds.Selection
	for _, f := range list {
		sha := live[f.Name]
		revision, pending := drafts[f.ID]
		check, checked := run.checks[f.ID]
		approved, authorized := run.revisions[f.ID]
		switch {
		case pending && (!authorized || revision != approved):
			// Leave this feed on its active version.
		case checked:
			if check != nil && check.Status == feeds.Accepted && check.ServiceEnd != nil && !check.ServiceEnd.Before(today) {
				sha = check.SHA256
			}
		case !run.automatic:
			edits, err := m.editor.CountEdits(ctx, f.ID)
			if err != nil {
				return feeds.Selection{}, err
			}
			if edits == 0 {
				if file, ok := manual[f.Name]; ok {
					sel.Feeds = append(sel.Feeds, file)
				} else {
					sel.Excluded = append(sel.Excluded, f.Name)
				}
				continue
			}
			// A previous failed correction may have left an accepted raw file in history.
			latest, err := m.feeds.Latest(ctx, f.ID)
			if err != nil {
				return feeds.Selection{}, err
			}
			if latest != nil && latest.Source == feeds.SourcePanel && latest.Status == feeds.Accepted && manual[f.Name].SHA256 == latest.SHA256 {
				sha = latest.SHA256
			}
		}
		if sha == "" {
			sel.Excluded = append(sel.Excluded, f.Name)
			continue
		}
		files, ok, err := m.feeds.Versions(ctx, cityID, []feeds.Version{{Name: f.Name, SHA256: sha}})
		if err != nil {
			return feeds.Selection{}, err
		}
		if !ok {
			return feeds.Selection{}, fmt.Errorf("missing selected file for %s", f.Name)
		}
		if files[0].ServiceEnd == nil || files[0].ServiceEnd.Before(today) {
			sel.Excluded = append(sel.Excluded, f.Name)
			continue
		}
		sel.Feeds = append(sel.Feeds, files[0])
	}
	return sel, nil
}
