package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/austeralabs/transitloom/internal/publishing"
)

func init() {
	commands["publish"] = command{2, "<city> <map-file>", "Build the city's feeds into a new engine with the OpenStreetMap file and switch to it.",
		func(ctx context.Context, a []string) error {
			return withCity(ctx, a[0], func(app *app, cityID string) error {
				r, err := app.publishing.Publish(ctx, cityID, a[1], publishing.Today())
				if err != nil {
					return err
				}
				printRelease(r)
				fmt.Printf("Excluded: %s\nEngine: %s\n", strings.Join(r.ExcludedFeeds, ", "), r.EngineURL)
				return releaseDone(r)
			})
		}}
	commands["rollback"] = command{1, "<city>", "Switch the city back to its previous release and pause scheduled refreshes.",
		func(ctx context.Context, a []string) error {
			return withCity(ctx, a[0], func(app *app, cityID string) error {
				r, err := app.publishing.Rollback(ctx, cityID, publishing.Today())
				if err != nil {
					return err
				}
				printRelease(r)
				return releaseDone(r)
			})
		}}
	commands["refresh-all"] = command{0, "", "Fetch every city's feeds again and publish the cities whose data changed.",
		func(ctx context.Context, _ []string) error {
			return withApp(ctx, func(app *app) error {
				results, err := app.publishing.RefreshAll(ctx, publishing.Today())
				return printRefresh(ctx, app, results, err, publishing.RefreshUnchanged, publishing.RefreshPublished)
			})
		}}
	commands["republish-all"] = command{0, "", "Rebuild every active city from its map, for example after restoring a backup.",
		func(ctx context.Context, _ []string) error {
			return withApp(ctx, func(app *app) error {
				results, err := app.publishing.RepublishAll(ctx, publishing.Today())
				return printRefresh(ctx, app, results, err, publishing.RefreshPublished)
			})
		}}
}

func withCity(ctx context.Context, name string, fn func(*app, string) error) error {
	return withApp(ctx, func(app *app) error {
		c, err := app.cities.ByName(ctx, name)
		if err != nil {
			return fmt.Errorf("unknown city %q: %w", name, err)
		}
		return fn(app, c.ID)
	})
}

func printRelease(r *publishing.Release) {
	fmt.Println(strings.TrimSpace(fmt.Sprintf("Release %s: %s %s", r.ID, r.Status, r.Error)))
	names := make([]string, len(r.Feeds))
	for i, f := range r.Feeds {
		names[i] = f.Name
	}
	if r.Status != publishing.StatusActive {
		if r.Impact != nil && r.Impact.LostCorridors > 0 {
			fmt.Printf("Lost transit connections on %d of %d sampled corridors.\n", r.Impact.LostCorridors, r.Impact.SampledCorridors)
		}
		return
	}
	fmt.Printf("Published: %s\n", strings.Join(names, ", "))
}

func releaseDone(r *publishing.Release) error {
	if r.Status != publishing.StatusActive {
		return errNotDone
	}
	return nil
}

func printRefresh(ctx context.Context, app *app, results []publishing.RefreshResult, err error, good ...publishing.RefreshOutcome) error {
	if err != nil {
		return err
	}
	done := true
	for _, r := range results {
		name := r.CityID
		if c, err := app.cities.ByID(ctx, r.CityID); err == nil {
			name = c.Name
		}
		fmt.Println(strings.TrimSpace(fmt.Sprintf("%s: %s %s", name, r.Outcome, r.Detail)))
		ok := false
		for _, g := range good {
			ok = ok || r.Outcome == g
		}
		done = done && ok
	}
	if !done {
		return errNotDone
	}
	return nil
}
