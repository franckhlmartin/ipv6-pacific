package bgphe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

// CountryListingCacheSchemaVersion is bumped when on-disk HE country listing JSON changes.
const CountryListingCacheSchemaVersion = 1

// DefaultHETransitCacheTTL is 24h — transit country pages change slowly.
const DefaultHETransitCacheTTL = 24 * time.Hour

// CountryListingASN is a compact HE country-listed ASN row.
type CountryListingASN struct {
	ASNNumber int    `json:"asn_number"`
	Name      string `json:"name,omitempty"`
	RoutesV4  int    `json:"routes_v4"`
	RoutesV6  int    `json:"routes_v6"`
}

// CountryListingCacheRecord is a versioned snapshot of bgp.he.net/country/{ISO2}.
type CountryListingCacheRecord struct {
	SchemaVersion int                 `json:"schema_version"`
	ISO2          string              `json:"iso2"`
	Networks      []CountryListingASN `json:"networks"`
	SourceURL     string              `json:"source_url"`
	FetchedAt     time.Time           `json:"fetched_at"`
}

// CountryListingCacheDir returns DATA_DIR/cache/he_country.
func CountryListingCacheDir(dataDir string) string {
	return filepath.Join(dataDir, "cache", "he_country")
}

func countryListingCachePath(dir, iso2 string) string {
	return filepath.Join(dir, iso2+".json")
}

func validateCountryListingRecord(rec *CountryListingCacheRecord, expectISO string) error {
	if rec == nil {
		return fmt.Errorf("bgphe: nil country listing cache")
	}
	if rec.SchemaVersion != CountryListingCacheSchemaVersion {
		return fmt.Errorf("bgphe: country listing %s schema %d unsupported", expectISO, rec.SchemaVersion)
	}
	if rec.ISO2 != expectISO {
		return fmt.Errorf("bgphe: country listing cache ISO %s has iso2=%s", expectISO, rec.ISO2)
	}
	for _, row := range rec.Networks {
		if row.ASNNumber <= 0 {
			return fmt.Errorf("bgphe: country listing %s has invalid ASN %d", expectISO, row.ASNNumber)
		}
	}
	return nil
}

// LoadCountryListingCache reads a transit/country listing cache file. Missing file returns nil, nil.
func LoadCountryListingCache(dir, iso2 string) (*CountryListingCacheRecord, error) {
	iso2 = strings.ToUpper(strings.TrimSpace(iso2))
	if len(iso2) != 2 || strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("bgphe: invalid country listing cache load")
	}
	raw, err := os.ReadFile(countryListingCachePath(dir, iso2))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var rec CountryListingCacheRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("bgphe: country listing %s: %w", iso2, err)
	}
	if err := validateCountryListingRecord(&rec, iso2); err != nil {
		return nil, err
	}
	return &rec, nil
}

// SaveCountryListingCache atomically writes a country listing cache record.
func SaveCountryListingCache(dir string, rec *CountryListingCacheRecord) error {
	if rec == nil {
		return fmt.Errorf("bgphe: invalid country listing cache save")
	}
	iso2 := strings.ToUpper(strings.TrimSpace(rec.ISO2))
	rec.ISO2 = iso2
	if err := validateCountryListingRecord(rec, iso2); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := countryListingCachePath(dir, iso2)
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

// NetworksFromListing converts a cache record into BGP rows for graph projection.
func NetworksFromListing(rec *CountryListingCacheRecord) []model.BGPHENetworkRow {
	if rec == nil {
		return nil
	}
	out := make([]model.BGPHENetworkRow, 0, len(rec.Networks))
	for _, row := range rec.Networks {
		if row.ASNNumber <= 0 {
			continue
		}
		out = append(out, model.BGPHENetworkRow{
			ASN:       fmt.Sprintf("AS%d", row.ASNNumber),
			ASNNumber: row.ASNNumber,
			Name:      row.Name,
			RoutesV4:  row.RoutesV4,
			RoutesV6:  row.RoutesV6,
		})
	}
	return out
}

func listingFromTable(iso2 string, table *model.BGPHETable, now time.Time) *CountryListingCacheRecord {
	rec := &CountryListingCacheRecord{
		SchemaVersion: CountryListingCacheSchemaVersion,
		ISO2:          iso2,
		SourceURL:     fmt.Sprintf("https://bgp.he.net/country/%s", iso2),
		FetchedAt:     now,
	}
	if table != nil {
		if table.SourceURL != "" {
			rec.SourceURL = table.SourceURL
		}
		if !table.FetchedAt.IsZero() {
			rec.FetchedAt = table.FetchedAt.UTC()
		}
		for _, row := range table.Networks {
			if row.ASNNumber <= 0 {
				continue
			}
			rec.Networks = append(rec.Networks, CountryListingASN{
				ASNNumber: row.ASNNumber,
				Name:      row.Name,
				RoutesV4:  row.RoutesV4,
				RoutesV6:  row.RoutesV6,
			})
		}
	}
	return rec
}

// EnsureCountryListingCache returns a fresh-enough country listing, fetching HE when needed.
func EnsureCountryListingCache(ctx context.Context, iso2 string, client *http.Client, dir string, ttl time.Duration, skipFetch bool) (*CountryListingCacheRecord, error) {
	iso2 = strings.ToUpper(strings.TrimSpace(iso2))
	if ttl <= 0 {
		ttl = DefaultHETransitCacheTTL
	}
	rec, err := LoadCountryListingCache(dir, iso2)
	if err != nil {
		rec = nil
	}
	now := time.Now().UTC()
	if rec != nil && !rec.FetchedAt.IsZero() && now.Sub(rec.FetchedAt) < ttl {
		return rec, nil
	}
	if skipFetch {
		if rec != nil {
			return rec, nil
		}
		return nil, fmt.Errorf("bgphe: country listing %s cache miss and fetch skipped", iso2)
	}
	table, err := FetchCountryNetworks(ctx, iso2, client)
	if err != nil {
		if rec != nil {
			return rec, nil
		}
		return nil, err
	}
	out := listingFromTable(iso2, table, now)
	if err := SaveCountryListingCache(dir, out); err != nil {
		return nil, err
	}
	return out, nil
}

// HETransitCacheTTLFromEnv reads COLLECTOR_HE_TRANSIT_CACHE_TTL (default 24h).
func HETransitCacheTTLFromEnv() time.Duration {
	return durationEnv("COLLECTOR_HE_TRANSIT_CACHE_TTL", DefaultHETransitCacheTTL)
}

// EnsureTransitCountryCaches refreshes HE country listings for curated transit ISO2s.
// Sequential with DefaultHEASNPause. Returns how many listings are usable afterward.
func EnsureTransitCountryCaches(ctx context.Context, iso2s []string, client *http.Client, dir string, ttl time.Duration, skipFetch bool) (ok int, errs []error) {
	if ttl <= 0 {
		ttl = DefaultHETransitCacheTTL
	}
	for i, iso := range iso2s {
		iso = strings.ToUpper(strings.TrimSpace(iso))
		if iso == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			return ok, errs
		}
		rec, err := EnsureCountryListingCache(ctx, iso, client, dir, ttl, skipFetch)
		if err != nil {
			errs = append(errs, err)
		} else if rec != nil {
			ok++
		}
		if i < len(iso2s)-1 && !skipFetch {
			if pauseErr := pauseOrDone(ctx, DefaultHEASNPause); pauseErr != nil && ctx.Err() != nil {
				errs = append(errs, ctx.Err())
				return ok, errs
			}
		}
	}
	return ok, errs
}
