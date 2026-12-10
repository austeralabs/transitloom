package accounts

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/platform/auth"
	"github.com/transitloom/transitloom/internal/platform/httpx"
)

const probeAttempts = 6

type domainStatus struct {
	Host   *string `json:"host"`
	Secure bool    `json:"secure"`
}

func (m *Module) handleShowDomain(w http.ResponseWriter, r *http.Request) {
	city, err := m.cities.ByID(r.Context(), auth.UserFrom(r.Context()).CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, domainStatus{Host: hostPtr(city.SiteHost), Secure: isHTTPS(r)})
}

// handleSetDomain binds a host to the city. Unless the institution uploads its own certificate, the host
// stays only if it answers over HTTPS, so a wrong record cannot lock the panel out of its address.
func (m *Module) handleSetDomain(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host           string `json:"host"`
		OwnCertificate bool   `json:"ownCertificate"`
	}
	if !httpx.Decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	host, ok := cities.NormalHost(req.Host)
	if !ok {
		httpx.BadRequest(w, "Write the domain as map.example.com.")
		return
	}
	if _, err := m.resolve(ctx, host); err != nil {
		httpx.BadRequest(w, "No DNS record was found for this domain. Point it at this server and try again.")
		return
	}

	city, err := m.cities.ByID(ctx, u.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	previous := city.SiteHost
	if err := m.cities.SetHost(ctx, u.CityID, host); errors.Is(err, cities.ErrHostTaken) {
		httpx.BadRequest(w, "This domain is already used by another city.")
		return
	} else if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	if !req.OwnCertificate && !m.reachable(ctx, host) {
		if err := m.cities.SetHost(ctx, u.CityID, previous); err != nil {
			slog.Error("restoring the previous domain", "err", err)
		}
		httpx.Error(w, http.StatusUnprocessableEntity, "This address could not be reached over HTTPS. Check the DNS record and that ports 80 and 443 are open to the internet.")
		return
	}

	if err := m.Record(ctx, u.CityID, u.Email, nil, "domain_changed", host, map[string]string{"previous": previous}); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.OK(w, domainStatus{Host: &host, Secure: isHTTPS(r)})
}

// answersOverHTTPS asks the host's /livez over HTTPS, retrying while the server gets the certificate.
func (m *Module) answersOverHTTPS(ctx context.Context, host string) bool {
	client := &http.Client{Timeout: 10 * time.Second}
	for attempt := 0; attempt < probeAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/livez", nil)
		if err != nil {
			return false
		}
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(m.probeDelay):
		}
	}
	return false
}

func hostPtr(host string) *string {
	if host == "" {
		return nil
	}
	return &host
}
