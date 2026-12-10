package health

import (
	"math"
	"net/http"
	"time"

	"github.com/austeralabs/transitloom/internal/platform/auth"
	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

// Routes adds GET /admin/v1/health, which the panel's system status card reads.
func (m *Module) Routes(mux *http.ServeMux, requireUser httpx.Middleware) {
	mux.Handle("GET /admin/v1/health", requireUser(http.HandlerFunc(m.health)))
}

// report is what the panel shows: the state the last run left for the city, and the install's own state. The install
// is always one city's own server here, so its disk and backups are always shown.
type report struct {
	engine       string
	liveCoverage *float64
	disk         *DiskUsage
	lastBackupAt *time.Time
	certExpires  *time.Time
}

func (m *Module) snapshot(cityID string) report {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := report{engine: "unknown", disk: m.disk, lastBackupAt: m.lastBackupAt, certExpires: m.certExpires}
	if st, ok := m.engines[cityID]; ok {
		r.engine = "ok"
		if st.failures > 0 {
			r.engine = "failing"
		}
		r.liveCoverage = st.liveCoverage
	}
	return r
}

type diskJSON struct {
	FreeGb      int64   `json:"freeGb"`
	FreePercent float64 `json:"freePercent"`
}

type certificateJSON struct {
	ExpiresAt time.Time `json:"expiresAt"`
}

type healthJSON struct {
	Engine       string           `json:"engine"`
	LiveCoverage *float64         `json:"liveCoverage"`
	Disk         *diskJSON        `json:"disk"`
	LastBackupAt *time.Time       `json:"lastBackupAt"`
	Certificate  *certificateJSON `json:"certificate"`
}

func (m *Module) health(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	if user == nil || !user.IsAdmin() {
		httpx.Forbidden(w, "Only the city administrator can see the system status.")
		return
	}
	rep := m.snapshot(user.CityID)
	body := healthJSON{Engine: rep.engine, LiveCoverage: rep.liveCoverage, LastBackupAt: rep.lastBackupAt}
	if rep.disk != nil {
		body.Disk = &diskJSON{FreeGb: rep.disk.FreeGb(), FreePercent: math.RoundToEven(rep.disk.FreePercent())}
	}
	if rep.certExpires != nil {
		body.Certificate = &certificateJSON{ExpiresAt: *rep.certExpires}
	}
	httpx.OK(w, body)
}
