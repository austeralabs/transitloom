// Package accounts signs panel users in and out, keeps their passwords and sessions, and writes the audit
// log. Every signed-in request carries an auth.User; the other modules read it from there.
package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/transitloom/transitloom/internal/cities"
	"github.com/transitloom/transitloom/internal/platform/auth"
	"github.com/transitloom/transitloom/internal/platform/config"
	"github.com/transitloom/transitloom/internal/platform/db"
	"github.com/transitloom/transitloom/internal/platform/ids"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Migrations() db.Migrations { return db.Migrations{Module: "accounts", Files: db.Sub(migrations)} }

const (
	// MinPasswordLength applies to passwords a user chooses; generated ones are longer.
	MinPasswordLength = 12
	sessionLifetime   = 12 * time.Hour
	maxFailedLogins   = 5
	lockTime          = 15 * time.Minute
	// CookieName is the session cookie; the web app never reads it.
	CookieName = "transitloom_session"
)

var (
	ErrNotFound      = errors.New("account not found")
	ErrEmailTaken    = errors.New("an account with this email already exists")
	ErrInvalidEmail  = errors.New("a valid email is required")
	ErrInvalidRole   = errors.New("the role must be admin or editor")
	ErrInvalidFeed   = errors.New("a feed id is not valid")
	ErrShortPassword = errors.New("the password must be at least 12 characters")

	// errRefused is the one answer for a wrong password, an unknown email, a disabled or locked account.
	errRefused = errors.New("sign-in refused")
)

// Cities is what accounts needs from the cities module.
type Cities interface {
	SetHost(ctx context.Context, cityID, host string) error
	ByID(ctx context.Context, id string) (*cities.City, error)
}

// Feeds is what accounts needs from the feeds module: the names the panel shows for an editor's feeds.
type Feeds interface {
	Names(ctx context.Context, feedIDs []string) ([]string, error)
}

type Module struct {
	pool   *pgxpool.Pool
	cities Cities
	feeds  Feeds // nil in tests: /me then answers with the ids
	cfg    config.Config
	now    func() time.Time
	// The fields below are how a domain and certificate are checked; tests replace them.
	resolve    func(ctx context.Context, host string) ([]string, error)
	reachable  func(ctx context.Context, host string) bool
	probeDelay time.Duration
	roots      *x509.CertPool // nil means the system roots
	// loadCertificate checks the server can use an installed certificate file; it reads the file on its next handshake.
	loadCertificate func(path string) error
}

func New(pool *pgxpool.Pool, cities Cities, feeds Feeds, cfg config.Config) *Module {
	m := &Module{
		pool:       pool,
		cities:     cities,
		feeds:      feeds,
		cfg:        cfg,
		now:        time.Now,
		resolve:    net.DefaultResolver.LookupHost,
		probeDelay: 10 * time.Second,
		loadCertificate: func(path string) error {
			_, err := tls.LoadX509KeyPair(path, path)
			return err
		},
	}
	m.reachable = m.answersOverHTTPS
	return m
}

func normalize(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// AnyUsers tells whether the city has at least one panel user; setup asks before it makes the first admin.
func (m *Module) AnyUsers(ctx context.Context, cityID string) (bool, error) {
	var found bool
	err := m.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts.users WHERE city_id = $1)`, cityID).Scan(&found)
	return found, err
}

// CreateUser adds a user with a random password and returns it once, for handing over.
func (m *Module) CreateUser(ctx context.Context, cityID, email, role string, feedIDs []string) (string, error) {
	password := randomPassword()
	if err := m.createUser(ctx, cityID, email, role, feedIDs, password); err != nil {
		return "", err
	}
	return password, nil
}

// CreateUserWithPassword adds an administrator with a password the setup wizard was given.
func (m *Module) CreateUserWithPassword(ctx context.Context, cityID, email, password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return ErrShortPassword
	}
	return m.createUser(ctx, cityID, email, auth.RoleAdmin, nil, password)
}

func (m *Module) createUser(ctx context.Context, cityID, email, role string, feedIDs []string, password string) error {
	address := normalize(email)
	if !strings.Contains(address, "@") {
		return ErrInvalidEmail
	}
	if role != auth.RoleAdmin && role != auth.RoleEditor {
		return ErrInvalidRole
	}
	feeds := []string{}
	for _, f := range feedIDs {
		if !ids.Valid(f) {
			return ErrInvalidFeed
		}
		feeds = append(feeds, ids.Normal(f))
	}
	_, err := m.pool.Exec(ctx, `INSERT INTO accounts.users (id, city_id, email, role, feed_ids, password_hash)
		VALUES ($1, $2, $3, $4, $5, $6)`, ids.New(), cityID, address, role, feeds, hashPassword(password))
	if unique(err) {
		return ErrEmailTaken
	}
	return err
}

// ResetPassword sets a new random password, ends the user's sessions and returns the password once.
func (m *Module) ResetPassword(ctx context.Context, email string) (string, error) {
	password := randomPassword()
	if err := m.setPassword(ctx, `email = $2`, normalize(email), hashPassword(password)); err != nil {
		return "", err
	}
	return password, nil
}

// SetDisabled turns an account on or off; either way its sessions end.
func (m *Module) SetDisabled(ctx context.Context, email string, disabled bool) error {
	return pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `UPDATE accounts.users SET disabled = $2 WHERE email = $1 RETURNING id`,
			normalize(email), disabled).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM accounts.sessions WHERE user_id = $1`, id)
		return err
	})
}

// Record appends an audit entry. details is marshalled to JSON; nil stores none.
func (m *Module) Record(ctx context.Context, cityID, actor string, feedID *string, action, subject string, details any) error {
	var raw *string
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return err
		}
		s := string(b)
		raw = &s
	}
	_, err := m.pool.Exec(ctx, `INSERT INTO accounts.audit (id, city_id, actor, feed_id, action, subject, details)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, ids.New(), cityID, actor, feedID, action, subject, raw)
	return err
}

// login returns a new session token, or errRefused without saying why.
func (m *Module) login(ctx context.Context, email, password string) (string, error) {
	var (
		id, hash    string
		disabled    bool
		failed      int
		lockedUntil *time.Time
	)
	err := m.pool.QueryRow(ctx, `SELECT id, password_hash, disabled, failed_logins, locked_until
		FROM accounts.users WHERE email = $1`, normalize(email)).Scan(&id, &hash, &disabled, &failed, &lockedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		// Same work as for a real account, so timing does not reveal which emails exist.
		verifyPassword(dummyHash(), password)
		return "", errRefused
	}
	if err != nil {
		return "", err
	}

	now := m.now()
	verified := verifyPassword(hash, password)
	if disabled || (lockedUntil != nil && lockedUntil.After(now)) {
		return "", errRefused
	}
	if !verified {
		_, err := m.pool.Exec(ctx, `UPDATE accounts.users SET
			failed_logins = CASE WHEN failed_logins + 1 >= $2 THEN 0 ELSE failed_logins + 1 END,
			locked_until = CASE WHEN failed_logins + 1 >= $2 THEN $3::timestamptz ELSE locked_until END
			WHERE id = $1`, id, maxFailedLogins, now.Add(lockTime))
		if err != nil {
			return "", err
		}
		return "", errRefused
	}

	token := randomToken()
	err = pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE accounts.users SET failed_logins = 0, locked_until = NULL WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM accounts.sessions WHERE expires_at < $1`, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO accounts.sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
			hashToken(token), id, now.Add(sessionLifetime))
		return err
	})
	return token, err
}

// userForToken returns the user a live session belongs to, or nil.
func (m *Module) userForToken(ctx context.Context, token string) (*auth.User, error) {
	var u auth.User
	err := m.pool.QueryRow(ctx, `SELECT u.id, u.city_id, u.email, u.role, u.feed_ids::text[]
		FROM accounts.sessions s JOIN accounts.users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > $2 AND NOT u.disabled`, hashToken(token), m.now()).
		Scan(&u.ID, &u.CityID, &u.Email, &u.Role, &u.FeedIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (m *Module) logout(ctx context.Context, token string) error {
	_, err := m.pool.Exec(ctx, `DELETE FROM accounts.sessions WHERE token_hash = $1`, hashToken(token))
	return err
}

// changePassword checks the current password and sets the replacement; false if the current one is wrong.
func (m *Module) changePassword(ctx context.Context, userID, current, replacement string) (bool, error) {
	var stored string
	if err := m.pool.QueryRow(ctx, `SELECT password_hash FROM accounts.users WHERE id = $1`, userID).Scan(&stored); err != nil {
		return false, err
	}
	if !verifyPassword(stored, current) {
		return false, nil
	}
	return true, m.setPassword(ctx, `id = $2`, userID, hashPassword(replacement))
}

// setPassword stores the hash for the account matched by where, clears its lockout and ends its sessions.
func (m *Module) setPassword(ctx context.Context, where string, arg any, hash string) error {
	return pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `UPDATE accounts.users SET password_hash = $1, failed_logins = 0, locked_until = NULL
			WHERE `+where+` RETURNING id`, hash, arg).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// Whoever may have had the old password must not stay signed in.
		_, err = tx.Exec(ctx, `DELETE FROM accounts.sessions WHERE user_id = $1`, id)
		return err
	})
}

// SessionCity returns the city of the panel user signed in on r; cities uses it for the route preview.
func (m *Module) SessionCity(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return "", false
	}
	u, err := m.userForToken(r.Context(), cookie.Value)
	if err != nil || u == nil {
		return "", false
	}
	return u.CityID, true
}

func unique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// randomPassword is 18 random bytes in base64url: 24 characters.
func randomPassword() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
