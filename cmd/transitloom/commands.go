package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/license"
	"github.com/austeralabs/transitloom/internal/updates"
)

type command struct {
	// args is the least number of arguments; -1 skips the check.
	args  int
	usage string
	help  string
	run   func(ctx context.Context, args []string) error
}

var commands map[string]command

func init() {
	commands = map[string]command{
		"serve":   {0, "", "Start the server.", serve},
		"migrate": {0, "", "Apply database migrations and exit.", func(ctx context.Context, _ []string) error { a, err := open(ctx); a.close(); return err }},
		"help":    {0, "", "List the commands.", func(context.Context, []string) error { usage(); return nil }},
		"version": {0, "", "Print the version.", func(context.Context, []string) error { fmt.Println(updates.Version); return nil }},

		"city-create": {3, "<name> <engine-url> <modes>", "Create a city and print its API key. Modes: " + cities.ModeNames() + ".",
			func(ctx context.Context, a []string) error {
				modes, ok := cities.ParseModes(a[2])
				if !ok {
					return fmt.Errorf("unknown mode in %q; valid modes: %s", a[2], cities.ModeNames())
				}
				return withApp(ctx, func(app *app) error {
					_, key, err := app.cities.Create(ctx, a[0], a[1], modes)
					if err == nil {
						fmt.Println(key)
					}
					return err
				})
			}},
		"city-set-modes": {2, "<name> <modes>", "Replace the modes a city serves.", func(ctx context.Context, a []string) error {
			modes, ok := cities.ParseModes(a[1])
			if !ok {
				return fmt.Errorf("unknown mode in %q; valid modes: %s", a[1], cities.ModeNames())
			}
			return withApp(ctx, func(app *app) error { return app.cities.SetModes(ctx, a[0], modes) })
		}},
		"city-rotate-key": {1, "<name>", "Replace a city's API key and print the new one; the old one stops working.", func(ctx context.Context, a []string) error {
			return withApp(ctx, func(app *app) error {
				key, err := app.cities.RotateKey(ctx, a[0])
				if err == nil {
					fmt.Println(key)
				}
				return err
			})
		}},
		"city-set-limit": {2, "<name> <requests-per-minute>", "Set a city's API request limit.", func(ctx context.Context, a []string) error {
			n, err := strconv.Atoi(a[1])
			if err != nil {
				return fmt.Errorf("the limit must be a number of requests per minute")
			}
			return withApp(ctx, func(app *app) error { return app.cities.SetLimit(ctx, a[0], n) })
		}},
		"city-set-host": {2, "<name> <host>", "Set the host name a city's panel is served on.", func(ctx context.Context, a []string) error {
			return withApp(ctx, func(app *app) error {
				c, err := app.cities.ByName(ctx, a[0])
				if err != nil {
					return err
				}
				return app.cities.SetHost(ctx, c.ID, a[1])
			})
		}},

		"license-issue": {4, "<private-key-file> <organization> <email> <days>", "Sign a license (for the publisher of Transitloom).",
			func(_ context.Context, a []string) error {
				raw, err := os.ReadFile(a[0])
				if err != nil {
					return err
				}
				seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
				if err != nil {
					return fmt.Errorf("the private key file must hold a base64 Ed25519 seed")
				}
				days, err := strconv.Atoi(a[3])
				if err != nil || days <= 0 {
					return fmt.Errorf("days must be a positive number")
				}
				now := time.Now().UTC().Truncate(time.Second)
				token, err := license.Issue(seed, license.Payload{Organization: a[1], Email: a[2], IssuedAt: now, ExpiresAt: now.AddDate(0, 0, days)})
				if err == nil {
					fmt.Println(token)
				}
				return err
			}},
		"license-install": {1, "<token>", "Install a license.", func(ctx context.Context, a []string) error {
			return withApp(ctx, func(app *app) error {
				p, err := app.license.Install(ctx, a[0])
				if err == nil {
					fmt.Printf("Licensed to %s until %s.\n", p.Organization, p.ExpiresAt.Format(time.DateOnly))
				}
				return err
			})
		}},
	}
}

func withApp(ctx context.Context, fn func(*app) error) error {
	a, err := open(ctx)
	if err != nil {
		return err
	}
	defer a.close()
	return fn(a)
}

func usage() {
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Fprintln(os.Stderr, "Usage: transitloom <command> [arguments]\n\nCommands:")
	for _, n := range names {
		c := commands[n]
		fmt.Fprintf(os.Stderr, "  %-22s %s\n  %-22s %s\n", n, c.usage, "", c.help)
	}
}
