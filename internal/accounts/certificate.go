package accounts

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

const maxPEMLength = 64 * 1024

// certificateRejected is a problem with the upload that the user must fix; its message is shown as is.
type certificateRejected struct{ message string }

func (e certificateRejected) Error() string { return e.message }

type checkedCertificate struct {
	chainPEM  string
	keyPEM    string
	names     []string
	expiresAt time.Time
}

// checkCertificate makes sure an upload is one the server can serve for host. roots nil means the system roots.
// What the server later loads is rebuilt from the checked parts: the chain without the root, and the key in PKCS#8.
func checkCertificate(certPEM, keyPEM, host string, now time.Time, roots *x509.CertPool) (checkedCertificate, error) {
	reject := func(format string, args ...any) error {
		return certificateRejected{fmt.Sprintf(format, args...)}
	}
	const unreadable = "The certificate could not be read. Choose a PEM file (starting with -----BEGIN CERTIFICATE-----)."
	if len(certPEM) > maxPEMLength || len(keyPEM) > maxPEMLength {
		return checkedCertificate{}, reject("The file is too large for a certificate. Make sure you chose the certificate and key files.")
	}

	var certs []*x509.Certificate
	for rest := []byte(certPEM); ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return checkedCertificate{}, reject("%s", unreadable)
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return checkedCertificate{}, reject("%s", unreadable)
	}
	leaf := certs[0]

	if now.Before(leaf.NotBefore) {
		return checkedCertificate{}, reject("The certificate is not valid yet: it starts on %s.", leaf.NotBefore.Format("02.01.2006"))
	}
	if !now.Before(leaf.NotAfter) {
		return checkedCertificate{}, reject("The certificate expired on %s.", leaf.NotAfter.Format("02.01.2006"))
	}
	names := make([]string, 0, len(leaf.DNSNames))
	for _, n := range leaf.DNSNames {
		if n = strings.ToLower(n); !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return checkedCertificate{}, reject("The certificate has no list of names (SAN); browsers do not accept such a certificate.")
	}
	for _, n := range names {
		if strings.HasPrefix(n, "*.") {
			return checkedCertificate{}, reject("A wildcard (*.) certificate cannot be uploaded: its key covers all of the agency’s addresses. Get a certificate for %s only, or use the wildcard on the agency’s own proxy.", host)
		}
	}
	if !slices.Contains(names, host) {
		return checkedCertificate{}, reject("The certificate does not cover %s. It covers: %s.", host, strings.Join(names, ", "))
	}

	if strings.Contains(keyPEM, "ENCRYPTED") {
		return checkedCertificate{}, reject("The key is encrypted. An unencrypted private key is needed: openssl pkey -in KEY -out new.pem")
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return checkedCertificate{}, reject("The key does not belong to this certificate. The server certificate must come first in the file, and the key must be in PEM form.")
	}
	switch k := pair.PrivateKey.(type) {
	case *rsa.PrivateKey:
		if k.N.BitLen() < 2048 {
			return checkedCertificate{}, reject("An RSA key must be at least 2048 bits.")
		}
	case *ecdsa.PrivateKey:
		if k.Curve.Params().BitSize < 256 {
			return checkedCertificate{}, reject("An ECDSA key must be at least 256 bits.")
		}
	default:
		return checkedCertificate{}, reject("Only certificates with RSA or ECDSA keys can be uploaded.")
	}

	intermediates := x509.NewCertPool()
	for _, c := range certs[1:] {
		intermediates.AddCert(c)
	}
	chains, err := leaf.Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		var invalid x509.CertificateInvalidError
		if errors.As(err, &invalid) && invalid.Reason == x509.IncompatibleUsage {
			return checkedCertificate{}, reject("This certificate was not issued for a web server.")
		}
		return checkedCertificate{}, reject("The certificate chain could not be completed: an intermediate is missing, or the issuer is not recognized. Add your provider’s chain file below the certificate.")
	}

	// The root stays out: browsers carry their own, and sending it only makes each connection longer.
	chain := chains[0]
	if len(chain) > 1 {
		chain = chain[:len(chain)-1]
	}
	var chainPEM strings.Builder
	for _, c := range chain {
		chainPEM.WriteString(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})))
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		return checkedCertificate{}, err
	}
	return checkedCertificate{
		chainPEM:  chainPEM.String(),
		keyPEM:    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
		names:     names,
		expiresAt: leaf.NotAfter,
	}, nil
}

// ErrNoSiteHost means the city has no domain yet, so there is no name a certificate could be checked against.
var ErrNoSiteHost = errors.New("Bind the domain first.")

// ErrCertificateNotLoaded means the server could not load the installed file, so the previous one was put back.
var ErrCertificateNotLoaded = errors.New("the certificate could not be loaded; the previous state was kept")

// CertificateRejected is a problem with a certificate that its owner must fix; its message is shown as is.
type CertificateRejected = certificateRejected

// InstalledCertificate describes a certificate that was installed.
type InstalledCertificate struct {
	Names     []string
	ExpiresAt time.Time
}

// InstallCertificate checks the institution's own certificate for the city's domain, puts it where the HTTPS
// server reads it on its next connection, and records who did it. If the file cannot be loaded, the previous one
// is put back.
func (m *Module) InstallCertificate(ctx context.Context, cityID, actor, certPEM, keyPEM string) (*InstalledCertificate, error) {
	city, err := m.cities.ByID(ctx, cityID)
	if err != nil {
		return nil, err
	}
	if city.SiteHost == "" || m.cfg.CertificateFile == "" {
		return nil, ErrNoSiteHost
	}
	if strings.TrimSpace(certPEM) == "" || strings.TrimSpace(keyPEM) == "" {
		return nil, certificateRejected{"Both the certificate and the key file are required."}
	}
	checked, err := checkCertificate(certPEM, keyPEM, city.SiteHost, m.now(), m.roots)
	if err != nil {
		return nil, err
	}
	if err := m.installCertificate(checked.chainPEM + "\n" + checked.keyPEM); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCertificateNotLoaded, err)
	}
	if err := m.Record(ctx, cityID, actor, nil, "certificate_uploaded", city.SiteHost,
		map[string]any{"names": checked.names, "expiresAt": checked.expiresAt}); err != nil {
		return nil, err
	}
	return &InstalledCertificate{Names: checked.names, ExpiresAt: checked.expiresAt}, nil
}

// RemoveCertificate deletes the institution's own certificate; automatic certificates are used from the next
// connection on.
func (m *Module) RemoveCertificate(ctx context.Context, cityID, actor string) error {
	if m.cfg.CertificateFile == "" {
		return nil
	}
	if err := os.Remove(m.cfg.CertificateFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return m.Record(ctx, cityID, actor, nil, "certificate_removed", "", nil)
}

// handleSetCertificate installs the institution's own certificate uploaded in the panel.
func (m *Module) handleSetCertificate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Certificate string `json:"certificate"`
		PrivateKey  string `json:"privateKey"`
	}
	if !httpx.Decode(w, r, &req) {
		return
	}
	u := auth.UserFrom(r.Context())
	_, err := m.InstallCertificate(r.Context(), u.CityID, u.Email, req.Certificate, req.PrivateKey)
	var rejected certificateRejected
	switch {
	case err == nil:
		httpx.NoContent(w)
	case errors.Is(err, ErrNoSiteHost):
		httpx.BadRequest(w, ErrNoSiteHost.Error())
	case errors.As(err, &rejected):
		httpx.BadRequest(w, rejected.message)
	case errors.Is(err, ErrCertificateNotLoaded):
		slog.Error("certificate could not be loaded", "err", err)
		httpx.Error(w, http.StatusBadGateway, "The certificate could not be loaded; the previous state was kept.")
	default:
		httpx.Internal(w, r, err)
	}
}

// installCertificate writes the bundle beside the current one, moves it into place and checks it loads.
// On a failure it restores the previous file, or removes the new one when there was none.
func (m *Module) installCertificate(bundle string) error {
	target := m.cfg.CertificateFile
	folder := filepath.Dir(target)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	incoming := filepath.Join(folder, ".site.pem.incoming")
	previous := filepath.Join(folder, ".site.pem.previous")
	if err := writePrivate(incoming, []byte(bundle)); err != nil {
		return err
	}
	hadPrevious := false
	if old, err := os.ReadFile(target); err == nil {
		hadPrevious = true
		if err := writePrivate(previous, old); err != nil {
			os.Remove(incoming)
			return err
		}
	}
	if err := os.Rename(incoming, target); err != nil {
		os.Remove(incoming)
		return err
	}

	if err := m.loadCertificate(target); err != nil {
		if hadPrevious {
			err = errors.Join(err, os.Rename(previous, target))
		} else {
			err = errors.Join(err, os.Remove(target))
		}
		return err
	}
	os.Remove(previous)
	return nil
}

// writePrivate writes a file readable only by its owner, even when it existed with other permissions.
func writePrivate(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}
