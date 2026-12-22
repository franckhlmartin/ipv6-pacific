package indexbuilder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/bgphe"
	"github.com/pacific-monitor/pacific-monitor/internal/config"
	"github.com/pacific-monitor/pacific-monitor/internal/model"
	"github.com/pacific-monitor/pacific-monitor/internal/ripeatlas"
	"github.com/pacific-monitor/pacific-monitor/internal/scoring"
	"github.com/pacific-monitor/pacific-monitor/internal/storage"
	"github.com/pacific-monitor/pacific-monitor/internal/summary"
)

// Rebuild scans data/countries/*.json and writes data/index.json.
// Also projects country_peer_graph from HE country ASN sets + DATA_DIR/cache/he_asn (cache-only).
func Rebuild(dataDir string, pacific *config.PacificList) error {
	meta := map[string]config.PacificCountry{}
	for _, c := range pacific.Countries {
		meta[strings.ToUpper(c.ISO2)] = c
	}

	idxPath := filepath.Join(dataDir, "index.json")
	var prevGraph *model.CountryPeerGraph
	if rawPrev, err := os.ReadFile(idxPath); err == nil {
		var prev model.Index
		if json.Unmarshal(rawPrev, &prev) == nil {
			prevGraph = prev.CountryPeerGraph
		}
	}

	dir := filepath.Join(dataDir, "countries")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		idx := model.Index{
			GeneratedAt:      time.Now().UTC(),
			CollectorVersion: model.CollectorVersion,
			Countries:        []model.IndexCountry{},
			CountryPeerGraph: bgphe.ResolveCountryPeerGraph(nil, prevGraph),
		}
		return storage.WriteJSON(idxPath, idx)
	}
	if err != nil {
		return err
	}

	countryFiles := map[string]model.CountryFile{}
	var list []model.IndexCountry
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var cf model.CountryFile
		if err := json.Unmarshal(raw, &cf); err != nil {
			continue
		}
		iso := strings.ToUpper(strings.TrimSuffix(e.Name(), ".json"))
		countryFiles[iso] = cf
		name := cf.Name
		ic := model.IndexCountry{
			ISO2:               iso,
			Name:               name,
			DomainCount:        len(cf.Domains),
			Summary:            summary.FromDomains(cf.Domains),
			DeploymentScorePct: scoring.EconomyDeploymentScorePct(cf.Domains),
			APNICLabs:          cf.APNICLabs,
			RipeAtlas:          ripeatlas.IndexSummary(cf.RipeAtlas),
		}
		if m, ok := meta[iso]; ok {
			if m.Name != "" {
				ic.Name = m.Name
			}
			if len(m.Centroid) == 2 {
				ic.Centroid = m.Centroid
			}
		}
		t := cf.GeneratedAt
		ic.LastCollected = &t
		list = append(list, ic)
	}

	// Regional peer graph nodes: full region economy list (map layout), BGP from country files when present.
	economies := make([]bgphe.EconomyASNInput, 0, len(pacific.Countries))
	seen := map[string]struct{}{}
	for _, c := range pacific.Countries {
		iso := strings.ToUpper(strings.TrimSpace(c.ISO2))
		if iso == "" {
			continue
		}
		seen[iso] = struct{}{}
		eco := bgphe.EconomyASNInput{
			ISO2: iso,
			Name: c.Name,
		}
		if len(c.Centroid) == 2 {
			eco.Centroid = []float64{c.Centroid[0], c.Centroid[1]}
		}
		if cf, ok := countryFiles[iso]; ok {
			if eco.Name == "" {
				eco.Name = cf.Name
			}
			if cf.BGPHurricaneElectric != nil {
				eco.Networks = cf.BGPHurricaneElectric.Networks
			}
		}
		economies = append(economies, eco)
	}
	// Orphan country JSON not in region list (should be rare) — still include for edges.
	for iso, cf := range countryFiles {
		if _, ok := seen[iso]; ok {
			continue
		}
		eco := bgphe.EconomyASNInput{ISO2: iso, Name: cf.Name}
		if cf.BGPHurricaneElectric != nil {
			eco.Networks = cf.BGPHurricaneElectric.Networks
		}
		economies = append(economies, eco)
	}

	idx := model.Index{
		GeneratedAt:      time.Now().UTC(),
		CollectorVersion: model.CollectorVersion,
		Countries:        list,
	}
	idx.CountryPeerGraph = buildRegionalPeerGraph(dataDir, economies, prevGraph)
	return storage.WriteJSON(idxPath, idx)
}

func buildRegionalPeerGraph(dataDir string, economies []bgphe.EconomyASNInput, prev *model.CountryPeerGraph) *model.CountryPeerGraph {
	if skipHEPeerGraph() {
		return prev
	}
	if len(economies) == 0 {
		return bgphe.ResolveCountryPeerGraph(nil, prev)
	}
	needed := make(map[int]struct{})
	for _, eco := range economies {
		for _, row := range eco.Networks {
			if bgphe.HECountryListed(row) {
				needed[row.ASNNumber] = struct{}{}
			}
		}
	}

	cacheDir := bgphe.ASNCacheDir(dataDir)
	records := make(map[int]*bgphe.ASNCacheRecord, len(needed))
	for asn := range needed {
		rec, err := bgphe.LoadASNCache(cacheDir, asn)
		if err != nil || rec == nil {
			continue
		}
		records[asn] = rec
	}
	ttl := bgphe.HEASNCacheTTLFromEnv()
	candidate := bgphe.BuildCountryPeerGraph(economies, records, ttl, time.Now().UTC())
	return bgphe.ResolveCountryPeerGraph(candidate, prev)
}

func skipHEPeerGraph() bool {
	return strings.TrimSpace(os.Getenv("COLLECTOR_SKIP_HE_PEER_GRAPH")) == "1"
}
