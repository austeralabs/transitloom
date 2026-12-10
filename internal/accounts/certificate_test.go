package accounts

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/transitloom/transitloom/internal/platform/ids"
)

// testPKI makes a CA and a leaf for names, valid from notBefore to notAfter. It returns the CA pool, the
// leaf and CA as one PEM bundle, and the leaf's key.
func testPKI(t *testing.T, names []string, notBefore, notAfter time.Time) (*x509.CertPool, string, string) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour * 365),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: names[0]},
		DNSNames:     names,
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	bundle := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})) +
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}))
	return pool, bundle, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
}

func body(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCertificateInstall(t *testing.T) {
	ctx := context.Background()
	m, fc := newModule(t)
	mux := routes(m)
	city := ids.New()
	if err := m.CreateUserWithPassword(ctx, city, "admin@test.org", password); err != nil {
		t.Fatal(err)
	}
	fc.hosts[city] = "harita.example.org"
	roots, bundle, key := testPKI(t, []string{"harita.example.org"}, time.Now().Add(-time.Hour), time.Now().Add(90*24*time.Hour))
	m.roots = roots
	c := sessionOf(t, mux, "admin@test.org", password)

	w := call(mux, "PUT", "/admin/v1/domain/certificate", body(t, map[string]string{"certificate": bundle, "privateKey": key}), c)
	if w.Code != http.StatusNoContent {
		t.Fatalf("install: %d %s", w.Code, w.Body)
	}
	installed, err := os.ReadFile(m.cfg.CertificateFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(installed), "BEGIN CERTIFICATE") != 1 || !strings.Contains(string(installed), "BEGIN PRIVATE KEY") {
		t.Fatalf("installed file lacks the leaf or key, or holds the root:\n%s", installed)
	}
	if info, err := os.Stat(m.cfg.CertificateFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode: %v %v", info, err)
	}
	var n int
	if err := m.pool.QueryRow(ctx, `SELECT count(*) FROM accounts.audit WHERE action = 'certificate_uploaded'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows %d, %v", n, err)
	}
}

func TestCertificateRejections(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		names   []string
		from    time.Time
		to      time.Time
		host    string
		key     string // "" uses the matching key; "other" uses a different one
		unbound bool
		want    string
	}{
		{name: "other host", names: []string{"other.example.org"}, from: now.Add(-time.Hour), to: now.Add(time.Hour), host: "harita.example.org", want: "does not cover harita.example.org"},
		{name: "wildcard", names: []string{"*.example.org", "harita.example.org"}, from: now.Add(-time.Hour), to: now.Add(time.Hour), host: "harita.example.org", want: "wildcard"},
		{name: "expired", names: []string{"harita.example.org"}, from: now.Add(-48 * time.Hour), to: now.Add(-time.Hour), host: "harita.example.org", want: "expired"},
		{name: "not yet valid", names: []string{"harita.example.org"}, from: now.Add(24 * time.Hour), to: now.Add(48 * time.Hour), host: "harita.example.org", want: "not valid yet"},
		{name: "other key", names: []string{"harita.example.org"}, from: now.Add(-time.Hour), to: now.Add(time.Hour), host: "harita.example.org", key: "other", want: "does not belong to this certificate"},
		{name: "not PEM", names: []string{"harita.example.org"}, from: now.Add(-time.Hour), to: now.Add(time.Hour), host: "harita.example.org", key: "garbage", want: "could not be read"},
		{name: "unbound domain", names: []string{"harita.example.org"}, from: now.Add(-time.Hour), to: now.Add(time.Hour), host: "harita.example.org", unbound: true, want: "Bind the domain first."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			m, fc := newModule(t)
			mux := routes(m)
			city := ids.New()
			if err := m.CreateUserWithPassword(ctx, city, "admin@test.org", password); err != nil {
				t.Fatal(err)
			}
			if !tc.unbound {
				fc.hosts[city] = tc.host
			}
			roots, bundle, key := testPKI(t, tc.names, tc.from, tc.to)
			m.roots = roots
			switch tc.key {
			case "other":
				_, _, key = testPKI(t, tc.names, tc.from, tc.to)
			case "garbage":
				bundle = "not a certificate"
			}
			c := sessionOf(t, mux, "admin@test.org", password)
			w := call(mux, "PUT", "/admin/v1/domain/certificate", body(t, map[string]string{"certificate": bundle, "privateKey": key}), c)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("%d %s, want %q", w.Code, w.Body, tc.want)
			}
			if _, err := os.Stat(m.cfg.CertificateFile); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("a rejected certificate was written")
			}
		})
	}
}

func TestCertificateRestoredWhenItDoesNotLoad(t *testing.T) {
	ctx := context.Background()
	m, fc := newModule(t)
	mux := routes(m)
	city := ids.New()
	if err := m.CreateUserWithPassword(ctx, city, "admin@test.org", password); err != nil {
		t.Fatal(err)
	}
	fc.hosts[city] = "harita.example.org"
	roots, bundle, key := testPKI(t, []string{"harita.example.org"}, time.Now().Add(-time.Hour), time.Now().Add(90*24*time.Hour))
	m.roots = roots
	if err := os.MkdirAll(filepath.Dir(m.cfg.CertificateFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.cfg.CertificateFile, []byte("PREVIOUS"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.loadCertificate = func(string) error { return errors.New("does not load") }
	c := sessionOf(t, mux, "admin@test.org", password)

	w := call(mux, "PUT", "/admin/v1/domain/certificate", body(t, map[string]string{"certificate": bundle, "privateKey": key}), c)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("refused reload: %d %s", w.Code, w.Body)
	}
	if got, _ := os.ReadFile(m.cfg.CertificateFile); string(got) != "PREVIOUS" {
		t.Fatalf("previous certificate not restored: %q", got)
	}
}

func TestEditorCannotUploadCertificate(t *testing.T) {
	ctx := context.Background()
	m, _ := newModule(t)
	mux := routes(m)
	if _, err := m.CreateUser(ctx, ids.New(), "ed@test.org", "editor", []string{ids.New()}); err != nil {
		t.Fatal(err)
	}
	pw, err := m.ResetPassword(ctx, "ed@test.org")
	if err != nil {
		t.Fatal(err)
	}
	c := sessionOf(t, mux, "ed@test.org", pw)
	if w := call(mux, "PUT", "/admin/v1/domain/certificate", `{}`, c); w.Code != http.StatusForbidden {
		t.Fatalf("editor: %d", w.Code)
	}
}
