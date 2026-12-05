package site

import (
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var testFiles = fstest.MapFS{
	"index.html":        {Data: []byte("<h1>home</h1>")},
	"panel.html":        {Data: []byte("<h1>panel</h1>")},
	"404.html":          {Data: []byte("<h1>missing</h1>")},
	"assets/app-1a2.js": {Data: []byte("console.log(1)")},
}

func get(h http.Handler, method, path string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestFiles(t *testing.T) {
	h := files(testFiles)
	cases := []struct {
		method, path string
		code         int
		body, cache  string
	}{
		{"GET", "/", 200, "home", "no-cache"},
		{"GET", "/panel.html", 200, "panel", "no-cache"},
		{"GET", "/assets/app-1a2.js", 200, "console", "immutable"},
		{"GET", "/nope", 404, "missing", "no-cache"},
		{"GET", "/assets/", 404, "missing", "no-cache"},
		{"GET", "/../../etc/passwd", 404, "missing", "no-cache"},
		{"GET", "/admin/v1/unknown", 404, "", ""},
		{"GET", "/v1/unknown", 404, "", ""},
		{"POST", "/panel.html", 404, "", ""},
	}
	for _, c := range cases {
		w := get(h, c.method, c.path)
		if c.body == "" && w.Body.Len() != 0 {
			t.Errorf("%s %s: the API's 404 has no body, got %q", c.method, c.path, w.Body)
		}
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) || !strings.Contains(w.Header().Get("Cache-Control"), c.cache) {
			t.Errorf("%s %s: %d %q cache %q", c.method, c.path, w.Code, w.Body, w.Header().Get("Cache-Control"))
		}
	}
}

func TestCompress(t *testing.T) {
	big := strings.Repeat(`{"name":"Konak"},`, 200)
	h := Compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, big)
		case "/zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = io.WriteString(w, big)
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		}
	}))

	w := get(h, "GET", "/json", "Accept-Encoding", "br, gzip")
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("json not compressed: %v", w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(zr); string(got) != big {
		t.Fatal("body changed by compression")
	}
	if w := get(h, "GET", "/json"); w.Header().Get("Content-Encoding") != "" || w.Body.String() != big {
		t.Fatal("compressed without Accept-Encoding")
	}
	if w := get(h, "GET", "/json", "Accept-Encoding", "gzip;q=0"); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("compressed although refused")
	}
	if w := get(h, "GET", "/zip", "Accept-Encoding", "gzip"); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("zip compressed again")
	}
	if w := get(h, "GET", "/empty", "Accept-Encoding", "gzip"); w.Code != 204 || w.Body.Len() != 0 {
		t.Fatalf("empty: %d %q", w.Code, w.Body)
	}
}

// writeCert writes a self-signed certificate and its key for names into one file, as the panel does.
func writeCert(t *testing.T, file string, names []string, notAfter time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: names[0]}, DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	out := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...)
	if err := os.WriteFile(file, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOwnCertificateIsUsedForItsNamesAndReadAgainWhenChanged(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "site.pem")
	c := NewCertificates(filepath.Join(dir, "acme"), file, func(context.Context, string) bool { return false })
	hello := func(name string) *tls.ClientHelloInfo { return &tls.ClientHelloInfo{ServerName: name} }

	if c.ownFor("harita.example.org") != nil {
		t.Fatal("certificate without a file")
	}
	writeCert(t, file, []string{"harita.example.org"}, time.Now().Add(90*24*time.Hour))
	if cert, err := c.get(hello("harita.example.org")); err != nil || cert.Leaf.DNSNames[0] != "harita.example.org" {
		t.Fatalf("own certificate not used: %v", err)
	}
	// Another name falls to Let's Encrypt, which refuses a host not served here.
	if _, err := c.get(hello("other.example.org")); err == nil {
		t.Fatal("a certificate for a host not served here")
	}

	// A replaced file applies without a restart; the size differs, so the change is seen at once.
	writeCert(t, file, []string{"yeni.example.org", "www.yeni.example.org"}, time.Now().Add(90*24*time.Hour))
	if c.ownFor("yeni.example.org") == nil || c.ownFor("harita.example.org") != nil {
		t.Fatal("changed certificate not read again")
	}
	writeCert(t, file, []string{"yeni.example.org"}, time.Now().Add(-time.Minute))
	if c.ownFor("yeni.example.org") != nil {
		t.Fatal("expired certificate used")
	}
	if err := os.WriteFile(file, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c.ownFor("yeni.example.org") != nil {
		t.Fatal("broken file used")
	}
}
