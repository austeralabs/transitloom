package health

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/transitloom/transitloom/internal/platform/config"
)

var fixedNow = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

func TestSumByName(t *testing.T) {
	text := `# HELP current_trips_running_scheduled_count trips
# TYPE current_trips_running_scheduled_count gauge
current_trips_running_scheduled_count{engine="a",note="x}y"} 4
current_trips_running_scheduled_count{engine="b"} 6.5 1700000000
current_trips_running_scheduled_with_realtime_count 3
other_metric 99
current_trips_running_scheduled_with_realtime_count{bad="unclosed" 7
current_trips_running_scheduled_with_realtime_count NaN
current_trips_running_scheduled_with_realtime_count 2	`
	sums := sumByName(text, runningMetric, withRealtimeMetric)
	if got := sums[runningMetric]; got != 10.5 {
		t.Errorf("running = %v, want 10.5", got)
	}
	if got := sums[withRealtimeMetric]; got != 5 {
		t.Errorf("with realtime = %v, want 5 (the unclosed label line and NaN are skipped)", got)
	}
	if _, ok := sumByName("other_metric 1", runningMetric)[runningMetric]; ok {
		t.Error("a name that never appears must be left out")
	}
}

func TestEngineAlertsOnceAfterThreeFailures(t *testing.T) {
	var s cityState
	var got []string
	for _, up := range []bool{false, false, false, false, true, true} {
		got = append(got, s.observeEngine(up))
	}
	want := []string{"", "", "The routing engine is not responding. Riders cannot get routes.", "", "The routing engine is responding again.", ""}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("check %d: message %q, want %q", i+1, got[i], want[i])
		}
	}
}

func TestLiveDryChecksAlertOnceAndRecover(t *testing.T) {
	var s cityState
	alerts := 0
	for i := 0; i < 12; i++ {
		if msg := s.observeLive(10, 0); msg != "" {
			alerts++
		}
	}
	if alerts != 1 {
		t.Fatalf("dry checks raised %d alerts, want 1", alerts)
	}
	if msg := s.observeLive(10, 5); msg != "Live data is being received again." {
		t.Errorf("recovery message = %q", msg)
	}
	if s.liveCoverage == nil || *s.liveCoverage != 50 {
		t.Errorf("coverage = %v, want 50", s.liveCoverage)
	}
	s.observeLive(0, 0)
	if s.liveCoverage != nil {
		t.Errorf("coverage with no running trips = %v, want nil", *s.liveCoverage)
	}
}

func TestCertificateStages(t *testing.T) {
	cases := []struct {
		days float64
		want *int
	}{
		{-1, ptr(0)}, {0, ptr(0)}, {5, ptr(7)}, {7, ptr(7)}, {10, ptr(14)}, {14, ptr(14)},
		{20, ptr(30)}, {30, ptr(30)}, {31, nil}, {400, nil},
	}
	for _, c := range cases {
		got := certificateStage(fixedNow.Add(time.Duration(c.days*float64(day))), fixedNow)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%v days left: stage %v, want %v", c.days, fmtStage(got), fmtStage(c.want))
		}
	}
}

func TestDiskIsLow(t *testing.T) {
	const total = 100 * gib
	if !diskIsLow(4*gib, total) {
		t.Error("under 5 GB free must be low")
	}
	if !diskIsLow(50*gib, 1000*gib) {
		t.Error("under a tenth free must be low")
	}
	if diskIsLow(20*gib, total) {
		t.Error("20 GB of 100 GB must not be low")
	}
}

func TestFirstCertificatePEMStopsAtCertificateEnd(t *testing.T) {
	text := "junk\n-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n-----BEGIN PRIVATE KEY-----\nSECRET\n"
	got, err := firstCertificatePEM(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "PRIVATE") || !strings.HasPrefix(got, "-----BEGIN CERTIFICATE-----") {
		t.Errorf("got %q", got)
	}
	if _, err := firstCertificatePEM(strings.NewReader("no certificate here")); err == nil {
		t.Error("a file without a certificate must fail")
	}
}

func TestCheckBackupAge(t *testing.T) {
	dir := t.TempDir()
	m := &Module{cfg: config.Config{DataDir: dir}, now: func() time.Time { return fixedNow }, started: fixedNow, engines: map[string]*cityState{}}
	marker := m.cfg.BackupMarker()
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	old := fixedNow.Add(-27 * time.Hour)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	if got := m.checkBackup(); len(got) != 1 || got[0] != "No successful backup in the last 27 hours." {
		t.Fatalf("stale backup messages = %q", got)
	}
	if m.lastBackupAt == nil || !m.lastBackupAt.Equal(old) {
		t.Errorf("last backup = %v, want %v", m.lastBackupAt, old)
	}
	if got := m.checkBackup(); len(got) != 0 {
		t.Errorf("a second stale run must not repeat the alert, got %q", got)
	}
	fresh := fixedNow.Add(-time.Hour)
	if err := os.Chtimes(marker, fresh, fresh); err != nil {
		t.Fatal(err)
	}
	if got := m.checkBackup(); len(got) != 1 || got[0] != "A backup succeeded again." {
		t.Errorf("recovery messages = %q", got)
	}
}

func TestCheckBackupWithoutMarkerUsesInstallAge(t *testing.T) {
	m := &Module{cfg: config.Config{DataDir: t.TempDir()}, now: func() time.Time { return fixedNow }, started: fixedNow.Add(-time.Hour)}
	if got := m.checkBackup(); len(got) != 0 || m.lastBackupAt != nil {
		t.Errorf("a new install must not be reported: messages %q, last backup %v", got, m.lastBackupAt)
	}
}

func TestCheckCertificateStagesAndRenewal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cert.pem")
	m := &Module{cfg: config.Config{DataDir: t.TempDir(), CertificateFile: path}, now: func() time.Time { return fixedNow }, engines: map[string]*cityState{}}

	writeCert(t, path, fixedNow.Add(20*day))
	if got := m.checkCertificate(); len(got) != 1 || got[0] != "The agency certificate expires in 20 days." {
		t.Fatalf("first warning = %q", got)
	}
	if got := m.checkCertificate(); len(got) != 0 {
		t.Errorf("the same stage must not repeat, got %q", got)
	}

	writeCert(t, path, fixedNow.Add(5*day))
	if got := m.checkCertificate(); len(got) != 1 || got[0] != "The agency certificate expires in 5 days." {
		t.Errorf("stage 7 warning = %q", got)
	}

	writeCert(t, path, fixedNow.Add(365*day))
	if got := m.checkCertificate(); len(got) != 1 || got[0] != "The agency certificate was renewed." {
		t.Errorf("renewal = %q", got)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := m.checkCertificate(); len(got) != 0 || m.certExpires != nil {
		t.Errorf("a missing file must clear the state: %q, %v", got, m.certExpires)
	}
}

func TestCheckCertificateUnreadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(path, []byte("not a certificate"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Module{cfg: config.Config{CertificateFile: path}, now: func() time.Time { return fixedNow }, engines: map[string]*cityState{}}
	if got := m.checkCertificate(); len(got) != 1 || !strings.Contains(got[0], "could not be read") {
		t.Fatalf("unreadable messages = %q", got)
	}
	if got := m.checkCertificate(); len(got) != 0 {
		t.Errorf("an unreadable file must alert once, got %q", got)
	}
	writeCert(t, path, fixedNow.Add(400*day))
	if got := m.checkCertificate(); len(got) != 1 || got[0] != "The agency certificate can be read again." {
		t.Errorf("readable again = %q", got)
	}
}

func TestDiskSnapshotReadsDataDir(t *testing.T) {
	m := &Module{cfg: config.Config{DataDir: t.TempDir()}, now: func() time.Time { return fixedNow }}
	m.checkDisk()
	if m.disk == nil || m.disk.TotalBytes <= 0 || m.disk.FreeBytes > m.disk.TotalBytes {
		t.Fatalf("disk = %+v", m.disk)
	}
}

func ptr(v int) *int { return &v }

func fmtStage(s *int) string {
	if s == nil {
		return "none"
	}
	return fmt.Sprint(*s)
}

// writeCert writes a self-signed certificate that expires at notAfter, as the install's certificate file.
func writeCert(t *testing.T, path string, notAfter time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    fixedNow.Add(-time.Hour),
		NotAfter:     notAfter.Truncate(time.Second),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
}
