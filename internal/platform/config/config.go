// Package config reads the server's settings from environment variables. There is no config file: one
// list of variables, documented in .env.example, is all an installer needs to know.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type Config struct {
	// Listen is the address of the plain HTTP server, such as ":8080": for development, health checks and an
	// institution's own proxy that holds the certificate.
	Listen string
	// HTTPSListen (":443") serves HTTPS with the own certificate or one from Let's Encrypt; empty turns HTTPS off.
	// RedirectListen (":80") answers Let's Encrypt's HTTP challenge and sends everything else to HTTPS.
	HTTPSListen    string
	RedirectListen string
	// DatabaseURL is a PostgreSQL URL: postgres://user:password@host:5432/db.
	DatabaseURL string
	// DataDir holds feed files, maps, releases with their engines' data, certificates and the backup marker.
	DataDir string
	// ValidatorScript runs the GTFS validator.
	ValidatorScript string
	// MotisDir holds the MOTIS program and its tiles-profiles folder.
	MotisDir string
	// EngineScript replaces the built-in engine commands (`transitloom engine ...`); tests set it, nothing else does.
	EngineScript string
	// RefreshAt is the local time ("03:30") of the nightly source check; empty turns it off.
	RefreshAt string
	// SiteHost is the host name the panel answers on once a domain is bound; empty before.
	SiteHost string
	// SetupToken opens the first-run wizard; empty once setup is done.
	SetupToken string
	// AlertWebhook gets a JSON POST when a problem starts or ends; HeartbeatURL is called every few minutes while healthy.
	AlertWebhook string
	HeartbeatURL string
	// CertificateFile is the institution's own certificate, whose expiry is watched.
	CertificateFile string
	// UpdateCheck asks GitHub for new releases every few hours; TRANSITLOOM_UPDATE_CHECK=off turns it off.
	UpdateCheck bool
}

// Load reads the environment. Only the database address is required.
func Load() (Config, error) {
	c := Config{
		Listen:          env("TRANSITLOOM_LISTEN", ":8080"),
		HTTPSListen:     os.Getenv("TRANSITLOOM_HTTPS_LISTEN"),
		RedirectListen:  os.Getenv("TRANSITLOOM_REDIRECT_LISTEN"),
		DatabaseURL:     os.Getenv("TRANSITLOOM_DATABASE_URL"),
		DataDir:         env("TRANSITLOOM_DATA_DIR", "./.data"),
		ValidatorScript: env("TRANSITLOOM_VALIDATOR_SCRIPT", "./scripts/gtfs-validator.sh"),
		MotisDir:        env("TRANSITLOOM_MOTIS_DIR", "/opt/motis"),
		RefreshAt:       os.Getenv("TRANSITLOOM_REFRESH_AT"),
		SiteHost:        os.Getenv("TRANSITLOOM_SITE_HOST"),
		SetupToken:      os.Getenv("TRANSITLOOM_SETUP_TOKEN"),
		AlertWebhook:    os.Getenv("TRANSITLOOM_ALERT_WEBHOOK"),
		HeartbeatURL:    os.Getenv("TRANSITLOOM_HEARTBEAT_URL"),
		CertificateFile: os.Getenv("TRANSITLOOM_CERTIFICATE_FILE"),
		UpdateCheck:     os.Getenv("TRANSITLOOM_UPDATE_CHECK") != "off",
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("TRANSITLOOM_DATABASE_URL is not set")
	}
	if c.RefreshAt != "" {
		if _, err := time.Parse("15:04", c.RefreshAt); err != nil {
			return c, fmt.Errorf("TRANSITLOOM_REFRESH_AT must be HH:MM, got %q", c.RefreshAt)
		}
	}
	dir, err := filepath.Abs(c.DataDir)
	if err != nil {
		return c, err
	}
	c.DataDir = dir
	if c.MotisDir, err = filepath.Abs(c.MotisDir); err != nil {
		return c, err
	}
	return c, nil
}

// FeedsDir, MapsDir and ReleasesDir are the fixed parts of DataDir.
func (c Config) FeedsDir() string     { return filepath.Join(c.DataDir, "feeds") }
func (c Config) MapsDir() string      { return filepath.Join(c.DataDir, "maps") }
func (c Config) ReleasesDir() string  { return filepath.Join(c.DataDir, "releases") }
func (c Config) BackupMarker() string { return filepath.Join(c.DataDir, "last-backup") }

// UpdatesDir passes update requests to the updater on the host and holds its reports.
func (c Config) UpdatesDir() string { return filepath.Join(c.DataDir, "updates") }

// Motis is the MOTIS program.
func (c Config) Motis() string { return filepath.Join(c.MotisDir, "motis") }

// CertificateCache holds Let's Encrypt's certificates and account key.
func (c Config) CertificateCache() string { return filepath.Join(c.DataDir, "acme") }

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// Int reads an integer variable, for the few numeric settings modules own.
func Int(name string, fallback int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return fallback
}
