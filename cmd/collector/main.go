package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/apniclabs"
	"github.com/pacific-monitor/pacific-monitor/internal/apnicstats"
	"github.com/pacific-monitor/pacific-monitor/internal/bgphe"
	"github.com/pacific-monitor/pacific-monitor/internal/checks"
	"github.com/pacific-monitor/pacific-monitor/internal/collector"
	"github.com/pacific-monitor/pacific-monitor/internal/config"
	"github.com/pacific-monitor/pacific-monitor/internal/dotenv"
	"github.com/pacific-monitor/pacific-monitor/internal/indexbuilder"
	"github.com/pacific-monitor/pacific-monitor/internal/model"
	"github.com/pacific-monitor/pacific-monitor/internal/ripeatlas"
	"github.com/pacific-monitor/pacific-monitor/internal/storage"
)

func main() {
	dotenv.Load()

	runOnce := flag.Bool("run-once", false, "collect then exit: all countries, or only --country if set")
	verbose := flag.Bool("verbose", false, "per-domain progress logs (defaults on when using -run-once)")
	root := flag.String("C", ".", "project root (contains config/ and data/)")
	countryFlag := flag.String("country", "", "ISO2 code (e.g. FJ): with daemon, run this country first then continue in shuffled order; with -run-once, collect only this country")
	flag.Parse()
	if *runOnce {
		*verbose = true
	}

	regionID := config.RegionIDFromEnv()
	region, err := config.ResolveRegion(*root, regionID)
	if err != nil {
		log.Fatalf("region: %v", err)
	}
	if err := config.ValidateNoISOOverlap(*root); err != nil {
		log.Fatalf("region ISO overlap: %v", err)
	}
	collector.DefaultRipestatSourceApp = region.RipestatSourceApp

	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(*root, config.DefaultDataDir(region.ID))
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "countries"), 0o755); err != nil {
		log.Fatal(err)
	}

	pacific, err := config.LoadEconomies(*root, region.ID)
	if err != nil {
		log.Fatalf("load economies for REGION=%s: %v", region.ID, err)
	}
	transit, err := config.LoadTransit(*root, region.ID)
	if err != nil {
		log.Fatalf("load transit countries for REGION=%s: %v", region.ID, err)
	}

	log.Printf("collector: REGION=%s DATA_DIR=%s economies=%d transit=%d ripestat_sourceapp=%s",
		region.ID, dataDir, len(pacific.Countries), len(transit.Countries), region.RipestatSourceApp)

	chk := checksFromEnv()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	ctx := context.Background()

	if *runOnce {
		if err := runOncePass(ctx, *root, dataDir, pacific, transit, chk, httpClient, strings.TrimSpace(strings.ToUpper(*countryFlag)), *verbose); err != nil {
			log.Fatal(err)
		}
		return
	}

	interval := durationEnv("COLLECTOR_PER_COUNTRY_INTERVAL", 10*time.Minute)
	t := time.NewTicker(interval)
	defer t.Stop()

	schedule, err := countrySchedule(pacific.Countries, strings.TrimSpace(strings.ToUpper(*countryFlag)))
	if err != nil {
		log.Fatal(err)
	}
	logSchedule("collector daemon", schedule)
	c0 := schedule[0]
	if *countryFlag != "" {
		log.Printf("collector daemon: first collection %s (%s), then every %v in shuffled order", c0.ISO2, c0.Name, interval)
	} else {
		log.Printf("collector daemon: first collection %s (%s) immediately, then every %v in shuffled order", c0.ISO2, c0.Name, interval)
	}

	if err := collectCountry(ctx, *root, dataDir, pacific, transit, c0, chk, httpClient, *verbose); err != nil {
		log.Printf("[collector] country %s: %v", c0.ISO2, err)
	}

	next := 1
	for {
		<-t.C
		c := schedule[next%len(schedule)]
		next++
		if err := collectCountry(ctx, *root, dataDir, pacific, transit, c, chk, httpClient, *verbose); err != nil {
			log.Printf("[collector] country %s: %v", c.ISO2, err)
		}
	}
}

// countrySchedule returns a shuffled copy of countries. When firstISO is set, that economy
// is collected first and the rest are shuffled (so restarts spread work across the list).
func countrySchedule(countries []config.PacificCountry, firstISO string) ([]config.PacificCountry, error) {
	out := make([]config.PacificCountry, len(countries))
	copy(out, countries)
	if firstISO != "" {
		idx := -1
		for i, c := range out {
			if strings.EqualFold(c.ISO2, firstISO) {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("unknown country %q (not in active region economy list)", firstISO)
		}
		first := out[idx]
		out = append(out[:idx], out[idx+1:]...)
		rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
		return append([]config.PacificCountry{first}, out...), nil
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out, nil
}

func logSchedule(prefix string, schedule []config.PacificCountry) {
	order := make([]string, len(schedule))
	for i, c := range schedule {
		order[i] = c.ISO2
	}
	log.Printf("%s: rotation order (shuffled): %s", prefix, strings.Join(order, ", "))
}

func runOncePass(ctx context.Context, root, dataDir string, pacific *config.PacificList, transit *config.TransitList, chk checks.Config, hc *http.Client, iso string, verbose bool) error {
	if iso != "" {
		log.Printf("[collector] run-once: single country %s", iso)
		c, err := countryByISO(pacific, iso)
		if err != nil {
			return err
		}
		if err := collectCountry(ctx, root, dataDir, pacific, transit, c, chk, hc, verbose); err != nil {
			log.Printf("[collector] country %s: %v", c.ISO2, err)
		}
		return nil
	}
	log.Printf("[collector] run-once: all %d economies from active REGION allowlist", len(pacific.Countries))
	schedule, err := countrySchedule(pacific.Countries, "")
	if err != nil {
		return err
	}
	logSchedule("[collector] run-once", schedule)
	return runPass(ctx, root, dataDir, pacific, transit, schedule, chk, hc, verbose)
}

func countryByISO(pacific *config.PacificList, iso string) (config.PacificCountry, error) {
	var zero config.PacificCountry
	for _, c := range pacific.Countries {
		if strings.EqualFold(c.ISO2, iso) {
			return c, nil
		}
	}
	return zero, fmt.Errorf("unknown country %q (not in active region economy list)", iso)
}

func runPass(ctx context.Context, root, dataDir string, pacific *config.PacificList, transit *config.TransitList, schedule []config.PacificCountry, chk checks.Config, hc *http.Client, verbose bool) error {
	for i, c := range schedule {
		log.Printf("[collector] run-once: [%d/%d] starting %s (%s)", i+1, len(schedule), c.ISO2, c.Name)
		if err := collectCountry(ctx, root, dataDir, pacific, transit, c, chk, hc, verbose); err != nil {
			log.Printf("[collector] country %s: %v", c.ISO2, err)
		}
	}
	log.Printf("[collector] run-once: finished all %d economies", len(schedule))
	return nil
}

func finishIndex(ctx context.Context, dataDir string, pacific *config.PacificList, transit *config.TransitList, hc *http.Client) error {
	refreshTransitCountryCaches(ctx, dataDir, transit, hc)
	idxPath := filepath.Join(dataDir, "index.json")
	if err := indexbuilder.Rebuild(dataDir, pacific, transit); err != nil {
		log.Printf("[collector] rebuild index: %v", err)
		return err
	}
	log.Printf("[collector] index written %s", idxPath)
	applyDataOwnership(dataDir)
	return nil
}

func refreshTransitCountryCaches(ctx context.Context, dataDir string, transit *config.TransitList, hc *http.Client) {
	if transit == nil || len(transit.Countries) == 0 {
		return
	}
	if skipHEBGP() {
		log.Printf("[collector] skipping HE transit country listings (COLLECTOR_SKIP_HE_BGP)")
		return
	}
	if skipHETransit() {
		log.Printf("[collector] skipping HE transit country listings (COLLECTOR_SKIP_HE_TRANSIT)")
		return
	}
	iso2s := make([]string, 0, len(transit.Countries))
	for _, c := range transit.Countries {
		iso2s = append(iso2s, c.ISO2)
	}
	client := hc
	if client == nil || client.Timeout < 90*time.Second {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	dir := bgphe.CountryListingCacheDir(dataDir)
	ttl := bgphe.HETransitCacheTTLFromEnv()
	tctx, cancel := context.WithTimeout(ctx, time.Duration(len(iso2s)+1)*90*time.Second)
	defer cancel()
	ok, errs := bgphe.EnsureTransitCountryCaches(tctx, iso2s, client, dir, ttl, false)
	log.Printf("[collector] HE transit country listings cached=%d/%d ttl=%s", ok, len(iso2s), ttl)
	for _, err := range errs {
		log.Printf("[collector] HE transit listing: %v", err)
	}
}

func collectCountry(ctx context.Context, root, dataDir string, pacific *config.PacificList, transit *config.TransitList, c config.PacificCountry, chk checks.Config, hc *http.Client, verbose bool) error {
	path := filepath.Join(root, "config", "domains", strings.ToUpper(c.ISO2)+".yaml")
	df, err := config.LoadDomainsFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if verbose {
				log.Printf("[collector] skip %s: no %s", c.ISO2, path)
			}
			return nil
		}
		return err
	}

	out := filepath.Join(dataDir, "countries", strings.ToUpper(c.ISO2)+".json")
	// Build into *.json.partial; rename to *.json only after the full pass
	// (domains + APNIC + HE BGP + RIPE Atlas) so the live file — and the public site —
	// never flip to an in-progress snapshot.
	stagingPath := out + ".partial"

	var prevAPNIC *model.APNICSnapshot
	var prevBGPHE *model.BGPHETable
	var prevAtlas *model.RipeAtlasSnapshot
	var prevDomains []model.DomainResult
	if raw, err := os.ReadFile(out); err == nil {
		var old model.CountryFile
		if json.Unmarshal(raw, &old) == nil {
			prevAPNIC = old.APNICLabs
			prevBGPHE = old.BGPHurricaneElectric
			prevAtlas = old.RipeAtlas
			prevDomains = old.Domains
		}
	}

	writeCountry := func(results []model.DomainResult, ap *model.APNICSnapshot, he *model.BGPHETable, atlas *model.RipeAtlasSnapshot) error {
		cf := model.CountryFile{
			ISO2:                 strings.ToUpper(c.ISO2),
			Name:                 c.Name,
			GeneratedAt:          time.Now().UTC(),
			CollectorVersion:     model.CollectorVersion,
			Domains:              results,
			APNICLabs:            ap,
			BGPHurricaneElectric: he,
			RipeAtlas:            atlas,
		}
		return storage.WriteJSON(stagingPath, cf)
	}

	nDom := len(df.Domains)
	log.Printf("[collector] %s (%s): measuring %d domain(s) from %s", c.ISO2, c.Name, nDom, path)
	if nDom == 0 {
		log.Printf("[collector] %s: domain list is empty — nothing to measure", c.ISO2)
	}

	apnicCarry := (*model.APNICSnapshot)(nil)
	if !c.ExcludeAPNIC {
		apnicCarry = prevAPNIC
	}

	results := seedDomainResults(df, prevDomains)
	atlasCarry := prevAtlas
	if nDom > 0 {
		if err := writeCountry(results, apnicCarry, prevBGPHE, atlasCarry); err != nil {
			return err
		}
	}

	for i, entry := range df.Domains {
		if verbose {
			log.Printf("[collector] %s domain %d/%d: start %s", c.ISO2, i+1, nDom, entry.Domain)
			log.Printf("[collector] %s | budget | DomainDeadline=%s (entire domain: DNS+Mail+Web+DNSSEC+DMARC)", entry.Domain, chk.DomainDeadline)
		}
		t0 := time.Now()
		dctx, cancel := context.WithTimeout(ctx, chk.DomainDeadline)
		dchk := chk
		if verbose {
			dom := entry.Domain
			dchk.LogStep = func(phase, timeoutDesc, summary string) {
				log.Printf("[collector] %s | %-8s | %s | %s", dom, phase, timeoutDesc, summary)
			}
		}
		res := checks.RunDomain(dctx, entry.Domain, dchk, checks.DomainMeta{
			Organization: entry.Organization,
			Sector:       entry.Sector,
			WebURL:       entry.WebURL,
		})
		cancel()
		res.CollectedAt = time.Now().UTC()
		elapsed := time.Since(t0).Round(time.Millisecond)
		results[i] = res
		if verbose {
			errMsg := res.Error
			if errMsg == "" {
				errMsg = "-"
			}
			log.Printf("[collector] %s domain %s: done in %s rollup=%s dns=%s mail=%s web=%s err=%s",
				c.ISO2, entry.Domain, elapsed, res.RollupClass, res.DNS.Class, res.Mail.Class, res.Web.Class, errMsg)
		}
		if err := writeCountry(results, apnicCarry, prevBGPHE, atlasCarry); err != nil {
			return err
		}
		if verbose {
			log.Printf("[collector] %s: updated staging %s (%d/%d domains, collected_at=%s)", c.ISO2, stagingPath, i+1, nDom, res.CollectedAt.Format(time.RFC3339Nano))
		}
	}

	var ap *model.APNICSnapshot
	if !c.ExcludeAPNIC {
		log.Printf("[collector] %s: fetching APNIC Labs v6economy/%s.json …", c.ISO2, strings.ToUpper(c.ISO2))
		actx, cancel := context.WithTimeout(ctx, 30*time.Second)
		snap, err := apniclabs.FetchLatest(actx, c.ISO2, hc)
		cancel()
		if err != nil {
			log.Printf("[collector] %s: APNIC fetch failed: %v", c.ISO2, err)
			ap = prevAPNIC
		} else {
			ap = snap
			log.Printf("[collector] %s: APNIC IPv6 preferred ~%.2f%% (date %s)", c.ISO2, snap.PreferredPct, snap.Date)
		}
	} else {
		log.Printf("[collector] %s: skipping APNIC (exclude_apnic)", c.ISO2)
		ap = nil
	}

	var heTable *model.BGPHETable
	if skipHEBGP() {
		log.Printf("[collector] %s: skipping Hurricane Electric BGP (COLLECTOR_SKIP_HE_BGP)", c.ISO2)
		heTable = prevBGPHE
	} else {
		log.Printf("[collector] %s: fetching Hurricane Electric bgp.he.net/country/%s …", c.ISO2, strings.ToUpper(c.ISO2))
		hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		heSnap, err := bgphe.FetchCountryNetworks(hctx, c.ISO2, hc)
		cancel()
		if err != nil {
			log.Printf("[collector] %s: Hurricane Electric BGP fetch failed: %v", c.ISO2, err)
			heTable = prevBGPHE
		} else {
			heTable = heSnap
			log.Printf("[collector] %s: Hurricane Electric BGP networks=%d (fetched_at=%s)", c.ISO2, len(heSnap.Networks), heSnap.FetchedAt.Format(time.RFC3339))
		}
	}

	var apnicASN *apnicstats.FetchResult
	if !c.ExcludeAPNIC {
		log.Printf("[collector] %s: fetching APNIC Labs stats.labs.apnic.net/ipv6/%s …", c.ISO2, strings.ToUpper(c.ISO2))
		sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		snap, err := apnicstats.FetchCountryASNTable(sctx, c.ISO2, hc)
		cancel()
		if err != nil {
			log.Printf("[collector] %s: APNIC per-ASN stats fetch failed: %v", c.ISO2, err)
		} else {
			apnicASN = snap
			heTable = bgphe.MergeWithAPNICPreferred(heTable, apnicASN)
			nMerged := 0
			if heTable != nil {
				nMerged = len(heTable.Networks)
			}
			log.Printf("[collector] %s: merged BGP/APNIC networks=%d (apnic_asns=%d)", c.ISO2, nMerged, len(apnicASN.Rows))
		}
	}

	var atlasSnap *model.RipeAtlasSnapshot
	if collector.SkipAtlas() {
		log.Printf("[collector] %s: skipping RIPE Atlas (COLLECTOR_SKIP_ATLAS)", c.ISO2)
		atlasSnap = prevAtlas
	} else if collector.AtlasFresh(prevAtlas) {
		log.Printf("[collector] %s: reusing RIPE Atlas census (fetched_at=%s, within refresh)", c.ISO2, prevAtlas.FetchedAt.Format(time.RFC3339))
		atlasSnap = prevAtlas
	} else {
		log.Printf("[collector] %s: fetching RIPE Atlas probes for %s …", c.ISO2, strings.ToUpper(c.ISO2))
		actx, cancel := context.WithTimeout(ctx, 60*time.Second)
		snap, err := collector.NewAtlasClient(hc).FetchCountry(actx, c.ISO2)
		cancel()
		if err != nil {
			log.Printf("[collector] %s: RIPE Atlas fetch failed: %v", c.ISO2, err)
			atlasSnap = prevAtlas
		} else {
			atlasSnap = snap
			log.Printf("[collector] %s: RIPE Atlas probes total=%d connected=%d ipv6_works=%d", c.ISO2, snap.Total, snap.Connected, snap.IPv6Works)
		}
	}

	// Append Atlas-only ASNs into bgp_he_net (name ends with " (RIPE Atlas only)"), then
	// re-apply APNIC preferred when available, then fill HE route counts for NA rows from
	// bgp.he.net/AS{n}, then RPKI — same enrichment as other rows.
	beforeAtlasASNs := 0
	if heTable != nil {
		beforeAtlasASNs = len(heTable.Networks)
	}
	heTable = ripeatlas.MergeIntoBGP(heTable, atlasSnap)
	if apnicASN != nil {
		heTable = bgphe.MergeWithAPNICPreferred(heTable, apnicASN)
	}
	if heTable != nil && len(heTable.Networks) > beforeAtlasASNs {
		log.Printf("[collector] %s: BGP networks after Atlas ASN merge=%d (was %d)", c.ISO2, len(heTable.Networks), beforeAtlasASNs)
	}

	var heASNRecords map[int]*bgphe.ASNCacheRecord
	var heASNStats bgphe.CacheStats
	heCacheTTL := bgphe.HEASNCacheTTLFromEnv()
	if !skipHEBGP() && heTable != nil && len(heTable.Networks) > 0 {
		nASN := 0
		na := 0
		for _, row := range heTable.Networks {
			if row.ASNNumber > 0 {
				nASN++
			}
			if row.HERoutesNA {
				na++
			}
		}
		cacheDir := bgphe.ASNCacheDir(dataDir)
		opts := bgphe.CacheOptions{
			Dir:        cacheDir,
			TTL:        heCacheTTL,
			Pause:      bgphe.DefaultHEASNPause,
			MaxFetches: bgphe.HEASNMaxFetchesFromEnv(),
		}
		log.Printf("[collector] %s: ensuring HE ASN cache for %d network(s) (NA routes=%d, ttl=%s, max_fetches=%d) …",
			c.ISO2, nASN, na, heCacheTTL, opts.MaxFetches)
		actx, cancel := context.WithTimeout(ctx, time.Duration(nASN+2)*8*time.Second)
		recs, ensureErr := bgphe.EnsureASNCachesForNetworks(actx, heTable.Networks, hc, opts, &heASNStats)
		cancel()
		heASNRecords = recs
		filled := bgphe.ApplyCachedRoutesToTable(heTable, heASNRecords)
		peersFilled := bgphe.ApplyCachedPeersToTable(heTable, heASNRecords)
		log.Printf("[collector] %s: HE ASN cache hits=%d misses=%d fetches=%d fetch_errors=%d budget_stops=%d routes_filled=%d peers_filled=%d",
			c.ISO2, heASNStats.Hits, heASNStats.Misses, heASNStats.Fetches, heASNStats.FetchErrors, heASNStats.BudgetStops, filled, peersFilled)
		if ensureErr != nil {
			log.Printf("[collector] %s: HE ASN cache ensure ended: %v", c.ISO2, ensureErr)
		}
	}

	if collector.SkipRPKI() {
		log.Printf("[collector] %s: skipping RPKI (COLLECTOR_SKIP_RPKI)", c.ISO2)
		if heTable != nil && prevBGPHE != nil {
			mergeRPKIFromPrev(heTable, prevBGPHE)
		}
	} else if heTable != nil && len(heTable.Networks) > 0 {
		log.Printf("[collector] %s: enriching BGP rows with RIPEstat RPKI …", c.ISO2)
		rctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		rs := collector.NewRipestatClient(hc)
		collector.EnrichBGPRPKI(rctx, heTable, prevBGPHE, rs, verbose, c.ISO2)
		cancel()
	}

	if heTable != nil {
		var prevGraph *model.BGPHEIPv6PeerGraph
		if prevBGPHE != nil {
			prevGraph = prevBGPHE.IPv6PeerGraph
		}
		switch {
		case skipHEBGP():
			// heTable already carries previous snapshot including peer graph when reused.
		case skipHEPeerGraph():
			log.Printf("[collector] %s: skipping HE IPv6 peer graph (COLLECTOR_SKIP_HE_PEER_GRAPH)", c.ISO2)
			heTable.IPv6PeerGraph = prevGraph
		default:
			candidate := bgphe.BuildIPv6PeerGraph(heTable.Networks, heASNRecords, &heASNStats, heCacheTTL, time.Now().UTC())
			heTable.IPv6PeerGraph = bgphe.ResolveIPv6PeerGraph(candidate, prevGraph)
			if heTable.IPv6PeerGraph != nil {
				log.Printf("[collector] %s: IPv6 peer graph nodes=%d edges=%d incomplete=%v",
					c.ISO2, len(heTable.IPv6PeerGraph.Nodes), len(heTable.IPv6PeerGraph.Edges), heTable.IPv6PeerGraph.Incomplete)
			}
		}
	}

	if err := writeCountry(results, ap, heTable, atlasSnap); err != nil {
		return err
	}
	if err := os.Rename(stagingPath, out); err != nil {
		return fmt.Errorf("publish %s: %w", out, err)
	}
	log.Printf("[collector] %s: published %s (%d domain row(s))", c.ISO2, out, len(results))
	return finishIndex(ctx, dataDir, pacific, transit, hc)
}

// seedDomainResults builds one slot per YAML domain: reuse the last JSON row when the name
// still appears in config (so incremental writes keep unmeasured rows); new names get an
// empty shell. Domains removed from YAML are omitted entirely.
func seedDomainResults(df *config.DomainsFile, prevDomains []model.DomainResult) []model.DomainResult {
	prevBy := make(map[string]model.DomainResult, len(prevDomains))
	for _, d := range prevDomains {
		k := strings.ToLower(strings.TrimSpace(d.Domain))
		if k == "" {
			continue
		}
		prevBy[k] = d
	}
	out := make([]model.DomainResult, len(df.Domains))
	for i, entry := range df.Domains {
		k := strings.ToLower(entry.Domain)
		if old, ok := prevBy[k]; ok {
			old.Domain = entry.Domain
			old.Organization = entry.Organization
			old.Sector = entry.Sector
			out[i] = old
			continue
		}
		out[i] = model.DomainResult{
			Domain:       entry.Domain,
			Organization: entry.Organization,
			Sector:       entry.Sector,
		}
	}
	return out
}

func checksFromEnv() checks.Config {
	c := checks.DefaultConfig()
	if v := getenv("DNS_TIMEOUT", ""); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			c.DNSResolveTimeout = d
		}
	}
	if v := getenv("HTTP_CLIENT_TIMEOUT", ""); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			c.HTTPTimeout = d
		}
	}
	if v := getenv("SMTP_TIMEOUT", ""); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			c.SMTPTimeout = d
		}
	}
	if v := getenv("CHECK_DOMAIN_DEADLINE", ""); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			c.DomainDeadline = d
		}
	}
	return c
}

func durationEnv(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// skipHEBGP skips bgp.he.net scraping when COLLECTOR_SKIP_HE_BGP=1 (ops kill switch).
func skipHEBGP() bool {
	return strings.TrimSpace(os.Getenv("COLLECTOR_SKIP_HE_BGP")) == "1"
}

// skipHEPeerGraph skips building ipv6_peer_graph when COLLECTOR_SKIP_HE_PEER_GRAPH=1.
func skipHEPeerGraph() bool {
	return strings.TrimSpace(os.Getenv("COLLECTOR_SKIP_HE_PEER_GRAPH")) == "1"
}

// skipHETransit skips fetching curated HE transit country listings.
func skipHETransit() bool {
	return strings.TrimSpace(os.Getenv("COLLECTOR_SKIP_HE_TRANSIT")) == "1"
}

// mergeRPKIFromPrev copies RPKI fields from previous snapshot by ASN when RPKI collection is skipped.
func mergeRPKIFromPrev(he *model.BGPHETable, prev *model.BGPHETable) {
	if he == nil || prev == nil {
		return
	}
	prevBy := make(map[int]model.BGPHENetworkRow)
	for _, row := range prev.Networks {
		if row.ASNNumber > 0 {
			prevBy[row.ASNNumber] = row
		}
	}
	for i := range he.Networks {
		if old, ok := prevBy[he.Networks[i].ASNNumber]; ok {
			copyRPKIRow(&he.Networks[i], &old)
		}
	}
}

func copyRPKIRow(dst, src *model.BGPHENetworkRow) {
	dst.RPKICheckedPrefixes = src.RPKICheckedPrefixes
	dst.RPKIValid = src.RPKIValid
	dst.RPKIInvalid = src.RPKIInvalid
	dst.RPKIUnknown = src.RPKIUnknown
	dst.RPKIScorePct = src.RPKIScorePct
	dst.RPKIWorstStatus = src.RPKIWorstStatus
	dst.RPKIError = src.RPKIError
	dst.RPKISourceURL = src.RPKISourceURL
	dst.RPKICheckedAt = src.RPKICheckedAt
}
