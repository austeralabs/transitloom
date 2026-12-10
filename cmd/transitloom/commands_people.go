package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/feeds"
	"github.com/austeralabs/transitloom/internal/platform/auth"
)

func init() {
	commands["user-create"] = command{2, "<city> <email>", "Create a city's first administrator and print the password. More people are added in the panel (Enterprise).",
		func(ctx context.Context, a []string) error {
			return withApp(ctx, func(app *app) error {
				c, err := app.cities.ByName(ctx, a[0])
				if err != nil {
					return err
				}
				if any, err := app.accounts.AnyUsers(ctx, c.ID); err != nil {
					return err
				} else if any {
					return errors.New("this city already has a panel user; add more people in the panel's Users screen")
				}
				password, err := app.accounts.CreateUser(ctx, c.ID, a[1], auth.RoleAdmin, nil)
				if err != nil {
					return err
				}
				_ = app.accounts.Record(ctx, c.ID, "command line", nil, "user_created", a[1], map[string]string{"role": auth.RoleAdmin})
				fmt.Println(password)
				return nil
			})
		}}
	commands["user-reset-password"] = command{1, "<email>", "Give a panel user a new password and print it.", func(ctx context.Context, a []string) error {
		return withApp(ctx, func(app *app) error {
			p, err := app.accounts.ResetPassword(ctx, a[0])
			if err == nil {
				fmt.Println(p)
			}
			return err
		})
	}}
	commands["user-disable"] = command{1, "<email>", "Stop a panel user from signing in.", func(ctx context.Context, a []string) error {
		return withApp(ctx, func(app *app) error { return app.accounts.SetDisabled(ctx, a[0], true) })
	}}
	commands["feed-check"] = command{3, "<city> <feed> <file-or-url>", "Download or read a GTFS file, validate it and record the result; creates the feed if it is new.",
		func(ctx context.Context, a []string) error {
			return withApp(ctx, func(app *app) error {
				c, err := app.cities.ByName(ctx, a[0])
				if err != nil {
					return err
				}
				f, err := app.feeds.ByName(ctx, c.ID, a[1])
				if errors.Is(err, feeds.ErrNotFound) {
					f, err = app.feeds.Create(ctx, c.ID, a[1])
				}
				if err != nil {
					return err
				}
				check, err := app.feeds.Check(ctx, f.ID, a[2])
				if err != nil {
					return err
				}
				fmt.Printf("%s: %s %s\n", f.Name, check.Status, check.RejectionCode)
				if check.Status != feeds.Accepted {
					return errNotDone
				}
				return nil
			})
		}}
	commands["feed-report"] = command{1, "<city>", "Print the city's feed quality report in Markdown.", func(ctx context.Context, a []string) error {
		return withApp(ctx, func(app *app) error {
			c, err := app.cities.ByName(ctx, a[0])
			if err != nil {
				return err
			}
			report, err := app.feeds.Report(ctx, c.ID, c.Name)
			if err == nil {
				fmt.Print(report)
			}
			return err
		})
	}}
}

func init() {
	commands["cert-install"] = command{3, "<city> <certificate.pem> <key.pem>",
		"Install the institution's own TLS certificate for the city's domain, as the panel does; it applies at once.",
		func(ctx context.Context, a []string) error {
			certPEM, err := os.ReadFile(a[1])
			if err != nil {
				return err
			}
			keyPEM, err := os.ReadFile(a[2])
			if err != nil {
				return err
			}
			return withApp(ctx, func(app *app) error {
				c, err := app.cities.ByName(ctx, a[0])
				if err != nil {
					return err
				}
				installed, err := app.accounts.InstallCertificate(ctx, c.ID, "command line", string(certPEM), string(keyPEM))
				if err != nil {
					return err
				}
				fmt.Printf("Installed for: %s\nValid until: %s\n", strings.Join(installed.Names, ", "), installed.ExpiresAt.Format(time.RFC1123))
				fmt.Println("The key is now also in the encrypted nightly backups. Keep the backup passphrase off this server.")
				return nil
			})
		}}
	commands["cert-remove"] = command{1, "<city>", "Remove the institution's own certificate; automatic certificates are used again.",
		func(ctx context.Context, a []string) error {
			return withApp(ctx, func(app *app) error {
				c, err := app.cities.ByName(ctx, a[0])
				if err != nil {
					return err
				}
				return app.accounts.RemoveCertificate(ctx, c.ID, "command line")
			})
		}}
}
