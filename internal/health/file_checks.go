package health

import (
	"bufio"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"strings"
	"syscall"
	"time"
)

const (
	gib = 1 << 30
	day = 24 * time.Hour
)

// DiskUsage is the space left on the data disk.
type DiskUsage struct {
	FreeBytes, TotalBytes int64
}

func (d DiskUsage) FreeGb() int64        { return d.FreeBytes / gib }
func (d DiskUsage) FreePercent() float64 { return float64(d.FreeBytes) * 100 / float64(d.TotalBytes) }

// diskIsLow is true below 5 GB free, or below a tenth of the disk.
func diskIsLow(free, total int64) bool { return free < 5*gib || free*10 < total }

// certificateStage is the warning a certificate is at by days left: 30, 14 or 7, or 0 once expired. Nil while more
// than 30 days are left.
func certificateStage(expiresAt, now time.Time) *int {
	left := expiresAt.Sub(now)
	var stage int
	switch {
	case left <= 0:
		stage = 0
	case left <= 7*day:
		stage = 7
	case left <= 14*day:
		stage = 14
	case left <= 30*day:
		stage = 30
	default:
		return nil
	}
	return &stage
}

func certificateMessage(stage, daysLeft int) string {
	if stage == 0 {
		return "The agency certificate has expired. Browsers are warning riders."
	}
	return fmt.Sprintf("The agency certificate expires in %d days.", daysLeft)
}

// checkFiles runs the disk, backup and certificate checks in their own goroutine, so a disk that has gone away cannot
// hold up the others. Only one such read may hang at a time.
func (m *Module) checkFiles(ctx context.Context) []string {
	if m.pendingFiles == nil {
		done := make(chan []string, 1)
		go func() { done <- m.runFileChecks() }()
		m.pendingFiles = done
	}
	timer := time.NewTimer(fileCheckTimeout)
	defer timer.Stop()

	var msgs []string
	finished := true
	select {
	case msgs = <-m.pendingFiles:
		m.pendingFiles = nil
	case <-timer.C:
		finished = false
	case <-ctx.Done():
		return nil
	}
	if finished == m.diskHung {
		m.diskHung = !finished
		if finished {
			msgs = append(msgs, "The data disk is responding again.")
		} else {
			msgs = append(msgs, "The data disk is not responding. Routes work, but publishing, uploads and new certificates wait for it.")
		}
	}
	return msgs
}

func (m *Module) runFileChecks() []string {
	var msgs []string
	msgs = append(msgs, m.checkDisk()...)
	msgs = append(msgs, m.checkBackup()...)
	msgs = append(msgs, m.checkCertificate()...)
	return msgs
}

// checkDisk reads the disk first and only then takes mu, so a read that hangs never holds the panel up.
func (m *Module) checkDisk() []string {
	var st syscall.Statfs_t
	if err := syscall.Statfs(m.cfg.DataDir, &st); err != nil {
		slog.Error("disk check failed", "err", err)
		return nil
	}
	blockSize := int64(st.Bsize)
	disk := DiskUsage{FreeBytes: int64(st.Bavail) * blockSize, TotalBytes: int64(st.Blocks) * blockSize}
	if disk.TotalBytes <= 0 {
		return nil
	}
	low := diskIsLow(disk.FreeBytes, disk.TotalBytes)

	m.mu.Lock()
	defer m.mu.Unlock()
	var msgs []string
	switch {
	case low && !m.diskLow:
		msgs = append(msgs, fmt.Sprintf("The server’s disk is filling up: %d GB free. If it fills, publishing and backups stop working.", disk.FreeGb()))
	case !low && m.diskLow:
		msgs = append(msgs, fmt.Sprintf("The server has enough disk space again: %d GB free.", disk.FreeGb()))
	}
	m.diskLow = low
	m.disk = &disk
	return msgs
}

// checkBackup measures the age of the backup marker. Without one, the install's age stands in, so a new install
// gets a day before it is reported.
func (m *Module) checkBackup() []string {
	var last *time.Time
	since := m.started
	if info, err := os.Stat(m.cfg.BackupMarker()); err == nil {
		t := info.ModTime().UTC()
		last, since = &t, t
	}
	age := m.now().Sub(since)
	stale := age > backupStale

	m.mu.Lock()
	defer m.mu.Unlock()
	var msgs []string
	switch {
	case stale && !m.backupStale:
		msgs = append(msgs, fmt.Sprintf("No successful backup in the last %d hours.", int(age.Hours())))
	case !stale && m.backupStale:
		msgs = append(msgs, "A backup succeeded again.")
	}
	m.backupStale = stale
	m.lastBackupAt = last
	return msgs
}

// checkCertificate watches the expiry of the install's own certificate file.
func (m *Module) checkCertificate() []string {
	path := m.cfg.CertificateFile
	if path == "" {
		return nil
	}
	expiresAt, err := certificateExpiry(path)

	m.mu.Lock()
	defer m.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		m.certExpires, m.certStage, m.certBroken = nil, nil, false
		return nil
	}
	if err != nil {
		slog.Error("certificate file could not be read", "err", err)
		var msgs []string
		if !m.certBroken {
			msgs = append(msgs, "The agency certificate could not be read; its expiry cannot be tracked.")
		}
		m.certBroken = true
		m.certExpires = nil
		return msgs
	}

	var msgs []string
	if m.certBroken {
		m.certBroken = false
		msgs = append(msgs, "The agency certificate can be read again.")
	}
	now := m.now()
	// A later certificate replaces the one that was warned about, so its warning ends.
	if prev := m.certExpires; prev != nil && expiresAt.After(*prev) && m.certStage != nil {
		msgs = append(msgs, "The agency certificate was renewed.")
		m.certStage = nil
	}
	m.certExpires = &expiresAt
	stage := certificateStage(expiresAt, now)
	if stage != nil && (m.certStage == nil || *m.certStage != *stage) {
		msgs = append(msgs, certificateMessage(*stage, int(math.Floor(expiresAt.Sub(now).Hours()/24))))
	}
	m.certStage = stage
	return msgs
}

// certificateExpiry reads the first certificate in a PEM file.
func certificateExpiry(path string) (time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer f.Close()
	text, err := firstCertificatePEM(f)
	if err != nil {
		return time.Time{}, err
	}
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return time.Time{}, errors.New("no certificate block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, err
	}
	return cert.NotAfter.UTC(), nil
}

// firstCertificatePEM returns the first certificate in a PEM stream. Reading stops at its end, so a private key
// stored after it is never read.
func firstCertificatePEM(r io.Reader) (string, error) {
	var block strings.Builder
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if block.Len() == 0 && !strings.HasPrefix(line, "-----BEGIN CERTIFICATE-----") {
			continue
		}
		block.WriteString(line + "\n")
		if strings.HasPrefix(line, "-----END CERTIFICATE-----") {
			return block.String(), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New("no certificate in the file")
}
