package bgphe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

// FetchASNNetwork downloads https://bgp.he.net/AS{n} and returns announced prefix counts and IPv6 peers.
func FetchASNNetwork(ctx context.Context, asnNumber int, client *http.Client) (*ASNPageInfo, error) {
	if asnNumber <= 0 {
		return nil, fmt.Errorf("bgphe: invalid ASN %d", asnNumber)
	}
	if client == nil {
		client = http.DefaultClient
	}
	rawURL := fmt.Sprintf("https://bgp.he.net/AS%d", asnNumber)
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "https" || parsed.Hostname() != allowedHost || parsed.Path != "/AS"+strconv.Itoa(asnNumber) {
		return nil, errors.New("bgphe: asn url not allowlisted")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bgphe: AS%d http %d", asnNumber, resp.StatusCode)
	}

	info, err := ParseASNPageHTML(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	info.ASNNumber = asnNumber
	return info, nil
}

// EnrichHERoutesFromASNPages fills RoutesV4/V6 for rows with HERoutesNA via the shared ASN cache.
// pause spaces requests on cache miss; use 0 for tests. maxFetches 0 uses DefaultHEASNMaxFetchesPerPass.
func EnrichHERoutesFromASNPages(ctx context.Context, he *model.BGPHETable, client *http.Client, cacheDir string, pause time.Duration, maxFetches int) (filled int, stats CacheStats, errs []error) {
	if he == nil {
		return 0, stats, nil
	}
	opts := CacheOptions{
		Dir:        cacheDir,
		TTL:        HEASNCacheTTLFromEnv(),
		Pause:      pause,
		MaxFetches: maxFetches,
	}
	for i := range he.Networks {
		row := &he.Networks[i]
		if !row.HERoutesNA || row.ASNNumber <= 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			return filled, stats, errs
		}
		rec, err := EnsureASNCache(ctx, row.ASNNumber, client, opts, &stats)
		if err != nil {
			errs = append(errs, fmt.Errorf("AS%d: %w", row.ASNNumber, err))
			continue
		}
		if rec == nil {
			errs = append(errs, fmt.Errorf("AS%d: empty cache", row.ASNNumber))
			continue
		}
		applyCacheRoutes(row, rec)
		filled++
	}
	return filled, stats, errs
}

// EnsureASNCachesForNetworks ensures a cache record for every ASN in networks.
// Returns records keyed by ASN number for ASNs that have a usable record.
func EnsureASNCachesForNetworks(ctx context.Context, networks []model.BGPHENetworkRow, client *http.Client, opts CacheOptions, stats *CacheStats) (map[int]*ASNCacheRecord, error) {
	opts = opts.withDefaults()
	out := make(map[int]*ASNCacheRecord)
	if stats == nil {
		stats = &CacheStats{}
	}
	for _, row := range networks {
		if row.ASNNumber <= 0 {
			continue
		}
		if _, ok := out[row.ASNNumber]; ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			return out, err
		}
		rec, err := EnsureASNCache(ctx, row.ASNNumber, client, opts, stats)
		if err != nil || rec == nil {
			continue
		}
		out[row.ASNNumber] = rec
	}
	return out, ctx.Err()
}

// ApplyCachedPeersToTable copies HE ASN-page peer counts onto every network row.
// Missing cache leaves HEPeersKnown false so the UI can show an em dash instead of 0.
func ApplyCachedPeersToTable(he *model.BGPHETable, records map[int]*ASNCacheRecord) (filled int) {
	if he == nil {
		return 0
	}
	for i := range he.Networks {
		row := &he.Networks[i]
		if row.ASNNumber <= 0 {
			continue
		}
		rec := records[row.ASNNumber]
		if rec == nil {
			row.HEPeersKnown = false
			continue
		}
		row.PeersV4 = len(rec.PeersV4)
		row.PeersV6 = len(rec.PeersV6)
		row.HEPeersKnown = true
		filled++
	}
	return filled
}

// ApplyASNCachePeersToNetworks fills unknown peer counts from DATA_DIR/cache/he_asn.
func ApplyASNCachePeersToNetworks(dataDir string, networks []model.BGPHENetworkRow) {
	if strings.TrimSpace(dataDir) == "" || len(networks) == 0 {
		return
	}
	dir := ASNCacheDir(dataDir)
	for i := range networks {
		row := &networks[i]
		if row.HEPeersKnown || row.ASNNumber <= 0 {
			continue
		}
		rec, err := LoadASNCache(dir, row.ASNNumber)
		if err != nil || rec == nil {
			continue
		}
		row.PeersV4 = len(rec.PeersV4)
		row.PeersV6 = len(rec.PeersV6)
		row.HEPeersKnown = true
	}
}

// ApplyPeerCountsFromGraph fills unknown peer counts from a complete country peer graph.
// Incomplete graphs may store 0 totals for cache misses, so those stay unknown.
func ApplyPeerCountsFromGraph(networks []model.BGPHENetworkRow, g *model.BGPHEIPv6PeerGraph) {
	if g == nil || g.Incomplete {
		return
	}
	byASN := make(map[int]model.BGPHEIPv6PeerNode, len(g.Nodes))
	for _, n := range g.Nodes {
		if n.ASNNumber > 0 {
			byASN[n.ASNNumber] = n
		}
	}
	for i := range networks {
		row := &networks[i]
		if row.HEPeersKnown || row.ASNNumber <= 0 {
			continue
		}
		n, ok := byASN[row.ASNNumber]
		if !ok {
			continue
		}
		row.PeersV4 = n.PeersV4Total
		row.PeersV6 = n.PeersV6Total
		row.HEPeersKnown = true
	}
}

// ApplyCachedRoutesToTable fills HERoutesNA rows from cache records.
func ApplyCachedRoutesToTable(he *model.BGPHETable, records map[int]*ASNCacheRecord) (filled int) {
	if he == nil || len(records) == 0 {
		return 0
	}
	for i := range he.Networks {
		row := &he.Networks[i]
		if !row.HERoutesNA || row.ASNNumber <= 0 {
			continue
		}
		rec := records[row.ASNNumber]
		if rec == nil {
			continue
		}
		applyCacheRoutes(row, rec)
		filled++
	}
	return filled
}

func applyCacheRoutes(row *model.BGPHENetworkRow, rec *ASNCacheRecord) {
	row.RoutesV4 = rec.RoutesV4
	row.RoutesV6 = rec.RoutesV6
	row.HERoutesNA = false
	row.HERoutesGlobal = true
	if rec.Name != "" {
		row.Name = retainSourceBracket(row.Name, rec.Name)
	}
}

// retainSourceBracket keeps an existing " (… only)" suffix while replacing the base name.
func retainSourceBracket(oldName, newBase string) string {
	newBase = strings.TrimSpace(newBase)
	oldName = strings.TrimSpace(oldName)
	if newBase == "" {
		return oldName
	}
	for _, reason := range []string{"RIPE Atlas only", "APNIC Labs only"} {
		tag := " (" + reason + ")"
		if strings.HasSuffix(oldName, tag) {
			return withSourceBracket(newBase, reason)
		}
	}
	return newBase
}
