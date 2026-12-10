package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/transitloom/transitloom/ee/approval"
	"github.com/transitloom/transitloom/ee/history"
	"github.com/transitloom/transitloom/ee/users"
	"github.com/transitloom/transitloom/internal/accounts"
	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/editing"
	"github.com/transitloom/transitloom/internal/editing/lines"
	"github.com/transitloom/transitloom/internal/feeds"
	"github.com/transitloom/transitloom/internal/health"
	"github.com/transitloom/transitloom/internal/license"
	"github.com/transitloom/transitloom/internal/platform/auth"
	"github.com/transitloom/transitloom/internal/platform/config"
	"github.com/transitloom/transitloom/internal/platform/db"
	"github.com/transitloom/transitloom/internal/platform/httpx"
	"github.com/transitloom/transitloom/internal/publicfeeds"
	"github.com/transitloom/transitloom/internal/publishing"
	"github.com/transitloom/transitloom/internal/realtime"
	"github.com/transitloom/transitloom/internal/routing"
	"github.com/transitloom/transitloom/internal/setup"
	"github.com/transitloom/transitloom/internal/site"
	"github.com/transitloom/transitloom/internal/updates"
)

// app holds every module, connected. Commands and the server share it.
type app struct {
	cfg        config.Config
	pool       *pgxpool.Pool
	license    *license.State
	cities     *cities.Store
	feeds      *feeds.Module
	accounts   *accounts.Module
	vehicles   *realtime.Store
	routing    *routing.Module
	setup      *setup.Module
	editing    *editing.Module
	publishing *publishing.Module
	public     *publicfeeds.Module
	approval   *approval.Module
	health     *health.Module
	updates    *updates.Module
}

// open reads the configuration, connects, migrates and builds the modules.
func open(ctx context.Context) (*app, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	a := &app{cfg: cfg, pool: pool}
	if err := db.Migrate(ctx, pool, license.Migrations(), cities.Migrations(), accounts.Migrations(), feeds.Migrations(),
		editing.Migrations(), publishing.Migrations(), approval.Migrations()); err != nil {
		a.close()
		return nil, err
	}
	a.license = license.NewState(pool)
	a.cities = cities.NewStore(pool, a.license.Licensed)
	a.feeds = feeds.New(pool, cfg)
	a.accounts = accounts.New(pool, a.cities, a.feeds, cfg)
	a.vehicles = realtime.NewStore(time.Now)
	a.editing = editing.New(pool, a.feeds, cfg)
	a.publishing = publishing.New(pool, a.cities, a.feeds, a.editing, cfg, a.accounts)
	a.public = publicfeeds.New(a.cities, a.feeds, activeFeeds{a.publishing}, a.vehicles)
	a.routing = routing.New(a.public.StopCodes(), a.public.Alerts())
	a.setup = setup.New(cfg, a.cities, a.accounts)
	a.approval = approval.New(pool, a.accounts, a.feeds, drafts{a.feeds, a.editing}, a.publishing)
	a.publishing.ApproveCoveredRequests = a.approval.ApproveCovered
	a.health = health.New(pool, a.cities, a.feeds, a.publishing, cfg)
	a.updates = updates.New(cfg)
	return a, nil
}

func (a *app) close() {
	if a != nil && a.pool != nil {
		a.pool.Close()
	}
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if a.cities.Healthy(r.Context()) {
			httpx.OK(w, map[string]string{"status": "ok"})
		} else {
			httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		}
	})
	// Riders keep getting routes while the database is away, so its loss must not mark this copy dead.
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, r *http.Request) { httpx.OK(w, map[string]string{"status": "ok"}) })

	signedIn := httpx.Middleware(a.accounts.RequireUser)
	a.accounts.Routes(mux)
	a.license.Routes(mux, signedIn, auth.AdminOnly)
	a.setup.Routes(mux)
	a.routing.Routes(mux, cities.NewGatekeeper(a.cities, a.accounts.SessionCity).RequireKey)
	a.publishing.Routes(mux, signedIn)
	a.public.Routes(mux)
	a.health.Routes(mux, signedIn)
	a.updates.Routes(mux, signedIn, auth.AdminOnly)
	a.editing.Routes(mux, signedIn, editing.PanelDeps{Feeds: a.feeds, Audit: a.accounts, Publishing: a.publishing, Vehicles: a.vehicles})
	lines.New(a.editing, a.feeds, a.cities, a.accounts).Routes(mux, signedIn)

	// Enterprise: each feature answers 403 license_required until a license is installed.
	gate := httpx.Middleware(a.license.Gate)
	users.New(a.accounts, a.feeds).Routes(mux, signedIn, gate)
	history.New(a.accounts, a.feeds).Routes(mux, signedIn, gate)
	a.approval.Routes(mux, signedIn, gate)

	// Everything the API does not answer is a web page.
	mux.Handle("/", site.Files())
	return site.Compress(mux)
}

func serve(ctx context.Context, _ []string) error {
	a, err := open(ctx)
	if err != nil {
		return err
	}
	defer a.close()
	handler := a.routes()
	servers := []*http.Server{{Addr: a.cfg.Listen, Handler: handler}}
	if a.cfg.HTTPSListen != "" {
		certs := site.NewCertificates(a.cfg.CertificateCache(), a.cfg.CertificateFile, func(ctx context.Context, host string) bool {
			return a.cities.HostAllowed(ctx, a.cfg.SiteHost, host)
		})
		servers = append(servers, &http.Server{Addr: a.cfg.HTTPSListen, Handler: handler, TLSConfig: certs.TLSConfig()})
		if a.cfg.RedirectListen != "" {
			servers = append(servers, &http.Server{Addr: a.cfg.RedirectListen, Handler: certs.HTTPHandler()})
		}
	}
	for _, srv := range servers {
		srv.ReadHeaderTimeout = 10 * time.Second
		srv.IdleTimeout = 2 * time.Minute
		srv.BaseContext = func(net.Listener) context.Context { return ctx }
	}

	if err := a.publishing.TidyEngines(ctx); err != nil {
		slog.Warn("could not tidy the engines", "err", err)
	}
	go a.publishing.RunScheduler(ctx)
	go a.health.Run(ctx)
	go a.updates.Run(ctx)

	failed := make(chan error, len(servers))
	for _, srv := range servers {
		go func() {
			slog.Info("listening", "addr", srv.Addr, "https", srv.TLSConfig != nil)
			var err error
			if srv.TLSConfig != nil {
				err = srv.ListenAndServeTLS("", "")
			} else {
				err = srv.ListenAndServe()
			}
			if !errors.Is(err, http.ErrServerClosed) {
				failed <- err
			}
		}()
	}
	select {
	case <-ctx.Done():
	case err = <-failed:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(shutdown)
	}
	return err
}

// activeFeeds lists the active release's feed files for the public feed endpoints.
type activeFeeds struct{ p *publishing.Module }

func (r activeFeeds) ActiveFeeds(ctx context.Context, cityID string) ([]publicfeeds.NamedFeed, error) {
	rel, err := r.p.ActiveRelease(ctx, cityID)
	if err != nil || rel == nil {
		return nil, err
	}
	out := make([]publicfeeds.NamedFeed, len(rel.Feeds))
	for i, f := range rel.Feeds {
		out[i] = publicfeeds.NamedFeed{Name: f.Name, ActiveFeed: publicfeeds.ActiveFeed{
			ReleaseID: rel.ID, CreatedAt: rel.CreatedAt, Index: i, Sha256: f.Sha256, Path: r.p.FeedFile(rel.ID, i, f.Sha256)}}
	}
	return out, nil
}

// drafts lists a city's feeds with changes not yet published, for publish requests.
type drafts struct {
	feeds   *feeds.Module
	editing *editing.Module
}

func (d drafts) Unpublished(ctx context.Context, cityID string) ([]*feeds.Feed, error) {
	list, err := d.feeds.ByCity(ctx, cityID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, f := range list {
		ids[i] = f.ID
	}
	changed, err := d.editing.UnpublishedFeeds(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []*feeds.Feed
	for _, f := range list {
		if changed[f.ID] {
			out = append(out, f)
		}
	}
	return out, nil
}
