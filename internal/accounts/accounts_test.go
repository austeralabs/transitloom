package accounts

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/austeralabs/transitloom/internal/cities"
	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/config"
	"github.com/austeralabs/transitloom/internal/platform/dbtest"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

// fakeCities keeps hosts in memory; the cities module has its own tests.
type fakeCities struct {
	mu    sync.Mutex
	hosts map[string]string
}

func (f *fakeCities) SetHost(_ context.Context, id, host string) error {
	if strings.TrimSpace(host) == "" {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.hosts, id)
		return nil
	}
	h, ok := cities.NormalHost(host)
	if !ok {
		return errors.New("bad host")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hosts[id] = h
	return nil
}

func (f *fakeCities) ByID(_ context.Context, id string) (*cities.City, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &cities.City{ID: id, Name: "Örnekşehir", SiteHost: f.hosts[id]}, nil
}

// newModule gives a fresh database and a module whose domain checks never touch the network.
func newModule(t *testing.T) (*Module, *fakeCities) {
	t.Helper()
	fc := &fakeCities{hosts: map[string]string{}}
	cfg := config.Config{CertificateFile: filepath.Join(t.TempDir(), "certs", "site.pem")}
	m := New(dbtest.New(t, Migrations()), fc, nil, cfg)
	m.probeDelay = 0
	m.resolve = func(_ context.Context, host string) ([]string, error) {
		if host == "nodns.example.org" {
			return nil, errors.New("no such host")
		}
		return []string{"192.0.2.1"}, nil
	}
	m.reachable = func(_ context.Context, host string) bool { return host != "kapali.example.org" }
	return m, fc
}

func TestLoginLogoutAndSessions(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	city := ids.New()
	if found, _ := m.AnyUsers(ctx, city); found {
		t.Fatal("a fresh city has users")
	}
	if _, err := m.CreateUser(ctx, city, "A@Test.org", auth.RoleEditor, []string{ids.New()}); err != nil {
		t.Fatal(err)
	}
	if found, _ := m.AnyUsers(ctx, city); !found {
		t.Fatal("AnyUsers misses the new user")
	}
	pw, err := m.ResetPassword(ctx, "a@test.org")
	if err != nil {
		t.Fatal(err)
	}

	token, err := m.login(ctx, " A@Test.org ", pw)
	if err != nil {
		t.Fatalf("right password: %v", err)
	}
	u, err := m.userForToken(ctx, token)
	if err != nil || u == nil || u.Email != "a@test.org" || u.Role != auth.RoleEditor || u.CityID != city || len(u.FeedIDs) != 1 {
		t.Fatalf("session user %+v, %v", u, err)
	}
	if _, err := m.login(ctx, "a@test.org", "wrong-password-here"); !errors.Is(err, errRefused) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := m.login(ctx, "nobody@test.org", pw); !errors.Is(err, errRefused) {
		t.Fatalf("unknown email: %v", err)
	}
	if err := m.logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if u, _ := m.userForToken(ctx, token); u != nil {
		t.Fatal("session survives logout")
	}
}

func TestSessionExpires(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	if err := m.CreateUserWithPassword(ctx, ids.New(), "admin@test.org", "dogru-uzun-sifre"); err != nil {
		t.Fatal(err)
	}
	token, err := m.login(ctx, "admin@test.org", "dogru-uzun-sifre")
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(sessionLifetime + time.Minute)
	m.now = func() time.Time { return later }
	if u, _ := m.userForToken(ctx, token); u != nil {
		t.Fatal("session outlives its 12 hours")
	}
}

func TestLockoutAfterFailures(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	if err := m.CreateUserWithPassword(ctx, ids.New(), "b@test.org", "dogru-uzun-sifre"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxFailedLogins; i++ {
		if _, err := m.login(ctx, "b@test.org", "yanlis-sifre-x"); !errors.Is(err, errRefused) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, err := m.login(ctx, "b@test.org", "dogru-uzun-sifre"); !errors.Is(err, errRefused) {
		t.Fatalf("right password while locked: %v", err)
	}
	m.now = func() time.Time { return time.Now().Add(lockTime + time.Minute) }
	if _, err := m.login(ctx, "b@test.org", "dogru-uzun-sifre"); err != nil {
		t.Fatalf("after the lock ends: %v", err)
	}
}

func TestDisabledUserIsOutAtOnce(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	if err := m.CreateUserWithPassword(ctx, ids.New(), "d@test.org", "dogru-uzun-sifre"); err != nil {
		t.Fatal(err)
	}
	token, err := m.login(ctx, "d@test.org", "dogru-uzun-sifre")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetDisabled(ctx, "d@test.org", true); err != nil {
		t.Fatal(err)
	}
	if u, _ := m.userForToken(ctx, token); u != nil {
		t.Fatal("disabled user keeps its session")
	}
	if _, err := m.login(ctx, "d@test.org", "dogru-uzun-sifre"); !errors.Is(err, errRefused) {
		t.Fatalf("disabled user signs in: %v", err)
	}
	if err := m.SetDisabled(ctx, "yok@test.org", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
}

func TestResetPasswordEndsOldPassword(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	if err := m.CreateUserWithPassword(ctx, ids.New(), "c@test.org", "eski-uzun-sifre"); err != nil {
		t.Fatal(err)
	}
	old, err := m.login(ctx, "c@test.org", "eski-uzun-sifre")
	if err != nil {
		t.Fatal(err)
	}
	pw, err := m.ResetPassword(ctx, "c@test.org")
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := m.userForToken(ctx, old); u != nil {
		t.Fatal("reset keeps the old session")
	}
	if _, err := m.login(ctx, "c@test.org", "eski-uzun-sifre"); !errors.Is(err, errRefused) {
		t.Fatal("old password still works after reset")
	}
	if _, err := m.login(ctx, "c@test.org", pw); err != nil {
		t.Fatalf("new password: %v", err)
	}
}

func TestCreateUserValidation(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	city := ids.New()
	if _, err := m.CreateUser(ctx, city, "yok-bu-eposta", auth.RoleAdmin, nil); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("invalid email: %v", err)
	}
	if _, err := m.CreateUser(ctx, city, "x@test.org", "owner", nil); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("invalid role: %v", err)
	}
	if _, err := m.CreateUser(ctx, city, "x@test.org", auth.RoleEditor, []string{"not-a-uuid"}); !errors.Is(err, ErrInvalidFeed) {
		t.Fatalf("invalid feed: %v", err)
	}
	if _, err := m.CreateUser(ctx, city, "x@test.org", auth.RoleAdmin, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateUser(ctx, city, "X@test.org", auth.RoleAdmin, nil); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate email: %v", err)
	}
}

func TestCreateUserWithPassword(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	city := ids.New()
	if err := m.CreateUserWithPassword(ctx, city, "kisa@test.org", "kisa"); !errors.Is(err, ErrShortPassword) {
		t.Fatalf("short password: %v", err)
	}
	if err := m.CreateUserWithPassword(ctx, city, "yok-bu-eposta", "uzun-bir-sifre-x"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("invalid email: %v", err)
	}
	if err := m.CreateUserWithPassword(ctx, city, " Yönetici@Test.org ", "uzun-bir-sifre-x"); err != nil {
		t.Fatal(err)
	}
	if err := m.CreateUserWithPassword(ctx, city, "yönetici@test.org", "uzun-bir-sifre-x"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate: %v", err)
	}
	token, err := m.login(ctx, "yönetici@test.org", "uzun-bir-sifre-x")
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := m.userForToken(ctx, token); u == nil || u.Role != auth.RoleAdmin || u.CityID != city {
		t.Fatalf("created user %+v", u)
	}
}

func TestRecordWritesAuditRow(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	city, feed := ids.New(), ids.New()
	if err := m.Record(ctx, city, "a@test.org", &feed, "feed_changed", "stop-1", map[string]int{"count": 2}); err != nil {
		t.Fatal(err)
	}
	if err := m.Record(ctx, city, "command-line", nil, "backup", "", nil); err != nil {
		t.Fatal(err)
	}
	var n int
	var details string
	if err := m.pool.QueryRow(ctx, `SELECT count(*), coalesce(max(details::text), '') FROM accounts.audit WHERE city_id = $1 AND feed_id = $2`,
		city, feed).Scan(&n, &details); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !strings.Contains(details, `"count": 2`) {
		t.Fatalf("audit rows %d, details %q", n, details)
	}
}
