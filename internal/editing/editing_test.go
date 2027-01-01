package editing

import (
	"context"
	"strings"
	"testing"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

// noFeeds is a catalog with no upstream files, enough for the stored corrections.
type noFeeds struct{}

func (noFeeds) ByID(context.Context, string) (*feeds.Feed, error) { return nil, nil }
func (noFeeds) UpstreamFile(context.Context, string) (string, string, error) {
	return "", "", nil
}
func (noFeeds) CheckRecorded(context.Context, string, string, string) (*feeds.Check, error) {
	return nil, nil
}
func (noFeeds) Create(context.Context, string, string) (*feeds.Feed, error) { return nil, nil }
func (noFeeds) Delete(context.Context, string) error                        { return nil }

func TestCorrectionsAreStoredMergedAndMarked(t *testing.T) {
	ctx := context.Background()
	m := New(dbtest.New(t, Migrations()), noFeeds{}, config.Config{})
	feed := ids.New()

	if err := m.Save(ctx, feed, FileStops, "S1", map[string]string{"stop_name": "A"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(ctx, feed, FileStops, "S1", map[string]string{"stop_lat": "1"}); err != nil {
		t.Fatal(err)
	}
	edits, err := m.Edits(ctx, feed, FileStops)
	if err != nil {
		t.Fatal(err)
	}
	if got := edits["S1"]; got["stop_name"] != "A" || got["stop_lat"] != "1" {
		t.Errorf("merged row = %v, want both columns", got)
	}
	if n, err := m.CountEdits(ctx, feed); err != nil || n != 1 {
		t.Errorf("CountEdits = %d, %v; want 1 without the unpublished mark", n, err)
	}

	unpublished, err := m.UnpublishedFeeds(ctx, []string{feed})
	if err != nil || !unpublished[feed] {
		t.Fatalf("UnpublishedFeeds = %v, %v; want the feed", unpublished, err)
	}
	revisions, err := m.DraftRevisions(ctx, []string{feed})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.MarkPublished(ctx, revisions); err != nil {
		t.Fatal(err)
	}
	if unpublished, _ := m.UnpublishedFeeds(ctx, []string{feed}); unpublished[feed] {
		t.Error("feed still unpublished after MarkPublished")
	}

	if err := m.Save(ctx, feed, "bogus.txt", "x", nil); err != ErrUnknownFile {
		t.Errorf("unknown file err = %v, want ErrUnknownFile", err)
	}
}

func TestFlagsAndAddedRows(t *testing.T) {
	ctx := context.Background()
	m := New(dbtest.New(t, Migrations()), noFeeds{}, config.Config{})
	feed := ids.New()

	if err := m.SetRemoveBrokenTrips(ctx, feed, true); err != nil {
		t.Fatal(err)
	}
	if on, err := m.RemovesBrokenTrips(ctx, feed); err != nil || !on {
		t.Errorf("RemovesBrokenTrips = %v, %v; want true", on, err)
	}
	if err := m.SetRemoveBrokenTrips(ctx, feed, false); err != nil {
		t.Fatal(err)
	}
	if on, _ := m.RemovesBrokenTrips(ctx, feed); on {
		t.Error("RemovesBrokenTrips still true after switching off")
	}

	id := NewID()
	if !strings.HasPrefix(id, AddedPrefix) {
		t.Errorf("NewID = %q, want the %q prefix", id, AddedPrefix)
	}
	if err := m.AddRow(ctx, feed, FileStops, map[string]string{"stop_id": id, "stop_name": "New"}); err != nil {
		t.Fatal(err)
	}
	edits, _ := m.Edits(ctx, feed, FileStops)
	if edits[id]["stop_name"] != "New" {
		t.Fatalf("added row = %v", edits[id])
	}
	if err := m.RemoveAddedRow(ctx, feed, FileStops, id); err != nil {
		t.Fatal(err)
	}
	edits, _ = m.Edits(ctx, feed, FileStops)
	if _, ok := edits[id]; ok {
		t.Error("added row still stored after RemoveAddedRow")
	}
}

func TestPublishingDoesNotClearEditsMadeDuringBuild(t *testing.T) {
	ctx := t.Context()
	m := New(dbtest.New(t, Migrations()), noFeeds{}, config.Config{})
	feed := ids.New()
	save := func(name string) {
		t.Helper()
		if err := m.Save(ctx, feed, FileStops, "S1", map[string]string{"stop_name": name}); err != nil {
			t.Fatal(err)
		}
	}
	save("First")
	first, err := m.DraftRevisions(ctx, []string{feed})
	if err != nil || len(first) != 1 {
		t.Fatalf("first draft %v, %v", first, err)
	}
	save("Second")
	if err := m.MarkPublished(ctx, first); err != nil {
		t.Fatal(err)
	}
	drafts, err := m.UnpublishedFeeds(ctx, []string{feed})
	if err != nil || !drafts[feed] {
		t.Fatalf("an older publish cleared the new draft: %v, %v", drafts, err)
	}
}
