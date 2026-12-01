package collector

import (
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
	"github.com/pacific-monitor/pacific-monitor/internal/ripeatlas"
)

// SkipAtlas skips RIPE Atlas probe census when COLLECTOR_SKIP_ATLAS=1.
func SkipAtlas() bool {
	return strings.TrimSpace(os.Getenv("COLLECTOR_SKIP_ATLAS")) == "1"
}

// AtlasFresh reports whether prev was fetched within COLLECTOR_ATLAS_REFRESH_INTERVAL (default 24h).
func AtlasFresh(prev *model.RipeAtlasSnapshot) bool {
	if prev == nil || prev.FetchedAt.IsZero() {
		return false
	}
	refresh := durationEnv("COLLECTOR_ATLAS_REFRESH_INTERVAL", 24*time.Hour)
	return time.Since(prev.FetchedAt) < refresh
}

// NewAtlasClient builds a RIPE Atlas client from env and the shared HTTP client.
func NewAtlasClient(hc *http.Client) *ripeatlas.Client {
	interval := durationEnv("COLLECTOR_ATLAS_MIN_INTERVAL", 200*time.Millisecond)
	return ripeatlas.NewClient(hc, interval)
}
