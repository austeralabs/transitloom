package site

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

// Certificates chooses the certificate of each HTTPS connection: the institution's own file when it covers the
// name asked for, otherwise one from Let's Encrypt, obtained on the first visit to a host that allowed accepts.
type Certificates struct {
	ownFile string
	acme    *autocert.Manager

	mu       sync.Mutex
	ownStamp fileStamp
	own      *tls.Certificate
}

type fileStamp struct {
	size    int64
	modTime time.Time
}

// NewCertificates keeps Let's Encrypt's certificates and account key in cacheDir. ownFile holds the certificate
// chain followed by its key, as the panel and the cert-install command write it; it is read again whenever it changes.
func NewCertificates(cacheDir, ownFile string, allowed func(ctx context.Context, host string) bool) *Certificates {
	return &Certificates{
		ownFile: ownFile,
		acme: &autocert.Manager{
			Prompt: autocert.AcceptTOS,
			Cache:  autocert.DirCache(cacheDir),
			// Only hosts this install serves, so nobody can make it request certificates for any name.
			HostPolicy: func(ctx context.Context, host string) error {
				if allowed(ctx, host) {
					return nil
				}
				return errors.New("host not served here")
			},
		},
	}
}

// TLSConfig is the configuration of the HTTPS server.
func (c *Certificates) TLSConfig() *tls.Config {
	cfg := c.acme.TLSConfig()
	cfg.GetCertificate = c.get
	cfg.MinVersion = tls.VersionTLS12
	return cfg
}

// HTTPHandler serves port 80: Let's Encrypt's HTTP challenge, and a redirect to HTTPS for everything else.
func (c *Certificates) HTTPHandler() http.Handler { return c.acme.HTTPHandler(nil) }

func (c *Certificates) get(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	// Let's Encrypt's TLS challenge must reach autocert even for a name the own certificate covers.
	if !slices.Contains(hello.SupportedProtos, acme.ALPNProto) {
		if own := c.ownFor(hello.ServerName); own != nil {
			return own, nil
		}
	}
	return c.acme.GetCertificate(hello)
}

// ownFor returns the own certificate when it is valid now and covers name.
func (c *Certificates) ownFor(name string) *tls.Certificate {
	if c.ownFile == "" || name == "" {
		return nil
	}
	own := c.loadOwn()
	if own == nil || own.Leaf == nil {
		return nil
	}
	now := time.Now()
	if now.Before(own.Leaf.NotBefore) || now.After(own.Leaf.NotAfter) || own.Leaf.VerifyHostname(name) != nil {
		return nil
	}
	return own
}

// loadOwn reads the own certificate file again when its size or time changed, so an upload applies at once.
func (c *Certificates) loadOwn() *tls.Certificate {
	info, err := os.Stat(c.ownFile)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.own, c.ownStamp = nil, fileStamp{}
		return nil
	}
	stamp := fileStamp{info.Size(), info.ModTime()}
	if stamp == c.ownStamp {
		return c.own
	}
	c.ownStamp = stamp
	cert, err := LoadCertificate(c.ownFile)
	if err != nil {
		slog.Error("the own certificate could not be loaded; automatic certificates are used", "file", c.ownFile, "err", err)
		c.own = nil
		return nil
	}
	c.own = cert
	return cert
}

// LoadCertificate reads a file holding a certificate chain and its private key.
func LoadCertificate(file string) (*tls.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(file, file)
	if err != nil {
		return nil, err
	}
	return &cert, nil
}
