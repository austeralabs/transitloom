package accounts

import (
	"errors"
	"log/slog"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

// Routes serves sign-in, the signed-in user, sign-out, password change and the domain.
func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /admin/v1/login", m.handleLogin)
	mux.Handle("GET /admin/v1/me", m.RequireUser(http.HandlerFunc(m.handleMe)))
	mux.Handle("POST /admin/v1/logout", m.RequireUser(http.HandlerFunc(m.handleLogout)))
	mux.Handle("POST /admin/v1/password", m.RequireUser(http.HandlerFunc(m.handleChangePassword)))
	mux.Handle("GET /admin/v1/domain", m.RequireUser(auth.AdminOnly(http.HandlerFunc(m.handleShowDomain))))
	mux.Handle("PUT /admin/v1/domain", m.RequireUser(auth.AdminOnly(http.HandlerFunc(m.handleSetDomain))))
	mux.Handle("PUT /admin/v1/domain/certificate", m.RequireUser(auth.AdminOnly(http.HandlerFunc(m.handleSetCertificate))))
}

// RequireUser answers 401 unless a live session cookie is sent, and puts the *auth.User on the request.
func (m *Module) RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(CookieName)
		if err != nil {
			httpx.Unauthorized(w)
			return
		}
		u, err := m.userForToken(r.Context(), cookie.Value)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if u == nil {
			httpx.Unauthorized(w)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
	})
}

func (m *Module) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &req) {
		return
	}
	token, err := m.login(r.Context(), req.Email, req.Password)
	if errors.Is(err, errRefused) {
		httpx.Error(w, http.StatusUnauthorized, "Wrong email or password, or the account is temporarily locked.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	http.SetCookie(w, sessionCookie(r, token, int(sessionLifetime/time.Second)))
	httpx.NoContent(w)
}

func (m *Module) handleMe(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	city, err := m.cities.ByID(r.Context(), u.CityID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	names := u.FeedIDs
	if m.feeds != nil && len(u.FeedIDs) > 0 {
		if names, err = m.feeds.Names(r.Context(), u.FeedIDs); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	if names == nil {
		names = []string{}
	}
	httpx.OK(w, struct {
		Email     string   `json:"email"`
		Role      string   `json:"role"`
		CityName  string   `json:"cityName"`
		FeedNames []string `json:"feedNames"`
	}{u.Email, u.Role, city.Name, names})
}

func (m *Module) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(CookieName); err == nil {
		if err := m.logout(r.Context(), cookie.Value); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	http.SetCookie(w, sessionCookie(r, "", -1))
	httpx.NoContent(w)
}

func (m *Module) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current     string `json:"current"`
		Replacement string `json:"replacement"`
	}
	if !httpx.Decode(w, r, &req) {
		return
	}
	if utf8.RuneCountInString(req.Replacement) < MinPasswordLength {
		httpx.BadRequest(w, "The new password must be at least 12 characters.")
		return
	}
	u := auth.UserFrom(r.Context())
	ok, err := m.changePassword(r.Context(), u.ID, req.Current, req.Replacement)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !ok {
		httpx.BadRequest(w, "The current password is wrong.")
		return
	}
	if err := m.Record(r.Context(), u.CityID, u.Email, nil, "password_changed", "", nil); err != nil {
		slog.Error("recording password change", "err", err)
	}
	http.SetCookie(w, sessionCookie(r, "", -1))
	httpx.NoContent(w)
}

// sessionCookie is HttpOnly and SameSite=Strict, so other sites cannot make requests with it; Secure over HTTPS.
// maxAge -1 clears it.
func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	}
}

// isHTTPS trusts the X-Forwarded-Proto set by the proxy in front; it only changes cookie and status flags.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}
