package bgphe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ASNCacheSchemaVersion is bumped when on-disk ASN cache JSON shape changes.
const ASNCacheSchemaVersion = 2

// ASNCacheDir returns DATA_DIR/cache/he_asn.
func ASNCacheDir(dataDir string) string {
	return filepath.Join(dataDir, "cache", "he_asn")
}

// ASNCacheRecord is a versioned on-disk snapshot of one HE ASN page (routes + peers).
type ASNCacheRecord struct {
	SchemaVersion int       `json:"schema_version"`
	ASNNumber     int       `json:"asn_number"`
	Name          string    `json:"name,omitempty"`
	RoutesV4      int       `json:"routes_v4"`
	RoutesV6      int       `json:"routes_v6"`
	PeersV4       []int     `json:"peers_v4"`
	PeersV6       []int     `json:"peers_v6"`
	SourceURL     string    `json:"source_url"`
	FetchedAt     time.Time `json:"fetched_at"`
}

// CacheStats counts shared ASN cache activity for one collector pass.
type CacheStats struct {
	Hits        int
	Misses      int
	Fetches     int
	FetchErrors int
	BudgetStops int
}

// CacheOptions controls TTL, pacing, and fetch budget for EnsureASNCache.
type CacheOptions struct {
	Dir        string
	TTL        time.Duration
	Pause      time.Duration
	MaxFetches int  // 0 means use DefaultHEASNMaxFetchesPerPass
	SkipFetch  bool // when true, only read cache (COLLECTOR_SKIP_HE_BGP)
}

// DefaultHEASNCacheTTL is 84h — enough for a full country rotation at ~4h spacing.
const DefaultHEASNCacheTTL = 84 * time.Hour

// DefaultHEASNMaxFetchesPerPass caps new HE ASN page GETs per economy pass.
const DefaultHEASNMaxFetchesPerPass = 40

// DefaultHEASNPause is the polite delay between HE ASN page fetches.
const DefaultHEASNPause = 400 * time.Millisecond

func (o CacheOptions) withDefaults() CacheOptions {
	if o.TTL <= 0 {
		o.TTL = DefaultHEASNCacheTTL
	}
	if o.MaxFetches <= 0 {
		o.MaxFetches = DefaultHEASNMaxFetchesPerPass
	}
	if o.Pause < 0 {
		o.Pause = 0
	}
	return o
}

// LoadASNCache reads and validates a cache file. Returns nil, nil on missing file.
func LoadASNCache(dir string, asnNumber int) (*ASNCacheRecord, error) {
	if asnNumber <= 0 || strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("bgphe: invalid ASN cache load")
	}
	path := asnCachePath(dir, asnNumber)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var rec ASNCacheRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("bgphe: ASN cache AS%d: %w", asnNumber, err)
	}
	if err := validateASNCacheRecord(&rec, asnNumber); err != nil {
		return nil, err
	}
	return &rec, nil
}

func validateASNCacheRecord(rec *ASNCacheRecord, expectASN int) error {
	if rec == nil {
		return fmt.Errorf("bgphe: nil ASN cache record")
	}
	if rec.SchemaVersion != ASNCacheSchemaVersion {
		return fmt.Errorf("bgphe: ASN cache AS%d schema %d unsupported", expectASN, rec.SchemaVersion)
	}
	if rec.ASNNumber <= 0 || rec.ASNNumber != expectASN {
		return fmt.Errorf("bgphe: ASN cache AS%d has asn_number=%d", expectASN, rec.ASNNumber)
	}
	for _, p := range rec.PeersV4 {
		if p <= 0 {
			return fmt.Errorf("bgphe: ASN cache AS%d has invalid v4 peer %d", expectASN, p)
		}
	}
	for _, p := range rec.PeersV6 {
		if p <= 0 {
			return fmt.Errorf("bgphe: ASN cache AS%d has invalid v6 peer %d", expectASN, p)
		}
	}
	return nil
}

// SaveASNCache atomically writes a cache record under dir.
func SaveASNCache(dir string, rec *ASNCacheRecord) error {
	if rec == nil || rec.ASNNumber <= 0 {
		return fmt.Errorf("bgphe: invalid ASN cache save")
	}
	if err := validateASNCacheRecord(rec, rec.ASNNumber); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := asnCachePath(dir, rec.ASNNumber)
	staging := path + ".partial"
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(staging, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(staging, path); err != nil {
		_ = os.Remove(staging)
		return err
	}
	return nil
}

func asnCachePath(dir string, asnNumber int) string {
	return filepath.Join(dir, "AS"+strconv.Itoa(asnNumber)+".json")
}

func cacheFresh(rec *ASNCacheRecord, ttl time.Duration, now time.Time) bool {
	if rec == nil || rec.FetchedAt.IsZero() || ttl <= 0 {
		return false
	}
	return now.Sub(rec.FetchedAt) < ttl
}

// EnsureASNCache returns a fresh-enough cache record, fetching from HE when needed.
// stats may be nil. On SkipFetch, returns cached record or an error if missing/stale-invalid.
func EnsureASNCache(ctx context.Context, asnNumber int, client *http.Client, opts CacheOptions, stats *CacheStats) (*ASNCacheRecord, error) {
	opts = opts.withDefaults()
	if asnNumber <= 0 {
		return nil, fmt.Errorf("bgphe: invalid ASN %d", asnNumber)
	}
	if strings.TrimSpace(opts.Dir) == "" {
		return nil, fmt.Errorf("bgphe: ASN cache dir required")
	}

	rec, err := LoadASNCache(opts.Dir, asnNumber)
	if err != nil {
		// Corrupt/unsupported: treat as miss and refetch when allowed.
		rec = nil
	}
	now := time.Now().UTC()
	if cacheFresh(rec, opts.TTL, now) {
		if stats != nil {
			stats.Hits++
		}
		return rec, nil
	}
	if stats != nil {
		stats.Misses++
	}
	if opts.SkipFetch {
		if rec != nil {
			// Stale but present — better than nothing when HE is skipped.
			return rec, nil
		}
		return nil, fmt.Errorf("bgphe: AS%d cache miss and fetch skipped", asnNumber)
	}
	if stats != nil && stats.Fetches >= opts.MaxFetches {
		stats.BudgetStops++
		if rec != nil {
			return rec, nil
		}
		return nil, fmt.Errorf("bgphe: AS%d fetch budget exhausted", asnNumber)
	}

	info, err := FetchASNNetwork(ctx, asnNumber, client)
	if stats != nil {
		stats.Fetches++
	}
	if err != nil {
		if stats != nil {
			stats.FetchErrors++
		}
		if pauseErr := pauseOrDone(ctx, opts.Pause); pauseErr != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if rec != nil {
			return rec, nil
		}
		return nil, err
	}

	out := &ASNCacheRecord{
		SchemaVersion: ASNCacheSchemaVersion,
		ASNNumber:     asnNumber,
		Name:          info.Name,
		RoutesV4:      info.RoutesV4,
		RoutesV6:      info.RoutesV6,
		PeersV4:       sanitizePeers(info.PeersV4),
		PeersV6:       sanitizePeers(info.PeersV6),
		SourceURL:     fmt.Sprintf("https://bgp.he.net/AS%d", asnNumber),
		FetchedAt:     now,
	}
	if err := SaveASNCache(opts.Dir, out); err != nil {
		return nil, err
	}
	if err := pauseOrDone(ctx, opts.Pause); err != nil {
		return out, err
	}
	return out, nil
}

func sanitizePeers(peers []int) []int {
	if len(peers) == 0 {
		return []int{}
	}
	seen := make(map[int]struct{}, len(peers))
	out := make([]int, 0, len(peers))
	for _, p := range peers {
		if p <= 0 {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

func pauseOrDone(ctx context.Context, pause time.Duration) error {
	if pause <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pause):
		return nil
	}
}

// HEASNCacheTTLFromEnv reads COLLECTOR_HE_ASN_CACHE_TTL (default 84h).
func HEASNCacheTTLFromEnv() time.Duration {
	return durationEnv("COLLECTOR_HE_ASN_CACHE_TTL", DefaultHEASNCacheTTL)
}

// HEASNMaxFetchesFromEnv reads COLLECTOR_HE_ASN_MAX_FETCHES_PER_PASS (default 40).
func HEASNMaxFetchesFromEnv() int {
	return intEnv("COLLECTOR_HE_ASN_MAX_FETCHES_PER_PASS", DefaultHEASNMaxFetchesPerPass)
}

func durationEnv(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return def
	}
	return d
}

func intEnv(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return n
}
