package indexbuilder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/bgphe"
	"github.com/pacific-monitor/pacific-monitor/internal/config"
	"github.com/pacific-monitor/pacific-monitor/internal/model"
	"github.com/pacific-monitor/pacific-monitor/internal/storage"
)

func TestRebuild_countryPeerGraph(t *testing.T) {
	dir := t.TempDir()
	countries := filepath.Join(dir, "countries")
	if err := os.MkdirAll(countries, 0o755); err != nil {
		t.Fatal(err)
	}
	cacheDir := bgphe.ASNCacheDir(dir)
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeCountry(t, countries, "FJ", "Fiji", []model.BGPHENetworkRow{
		{ASNNumber: 45349, Name: "Telecom Fiji", RoutesV4: 10, RoutesV6: 1},
		{ASNNumber: 14593, Name: "Starlink", RoutesV4: 1, RoutesV6: 1, HERoutesGlobal: true},
	})
	writeCountry(t, countries, "TO", "Tonga", []model.BGPHENetworkRow{
		{ASNNumber: 132246, Name: "TCC", RoutesV4: 5, RoutesV6: 2},
	})

	now := time.Now().UTC()
	if err := bgphe.SaveASNCache(cacheDir, &bgphe.ASNCacheRecord{
		SchemaVersion: bgphe.ASNCacheSchemaVersion,
		ASNNumber:     45349,
		PeersV4:       []int{132246},
		PeersV6:       []int{132246},
		FetchedAt:     now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := bgphe.SaveASNCache(cacheDir, &bgphe.ASNCacheRecord{
		SchemaVersion: bgphe.ASNCacheSchemaVersion,
		ASNNumber:     132246,
		PeersV4:       []int{45349},
		PeersV6:       []int{45349},
		FetchedAt:     now,
	}); err != nil {
		t.Fatal(err)
	}

	pacific := &config.PacificList{Countries: []config.PacificCountry{
		{ISO2: "FJ", Name: "Fiji"},
		{ISO2: "TO", Name: "Tonga"},
	}}
	if err := Rebuild(dir, pacific); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var idx model.Index
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatal(err)
	}
	if idx.CountryPeerGraph == nil || len(idx.CountryPeerGraph.Edges) != 1 {
		t.Fatalf("country_peer_graph: %+v", idx.CountryPeerGraph)
	}
	e := idx.CountryPeerGraph.Edges[0]
	if e.A != "FJ" || e.B != "TO" || !e.IPv4 || !e.IPv6 {
		t.Fatalf("edge: %+v", e)
	}
}

func TestRebuild_skipHEPeerGraphRetainsPrevious(t *testing.T) {
	dir := t.TempDir()
	countries := filepath.Join(dir, "countries")
	_ = os.MkdirAll(countries, 0o755)
	writeCountry(t, countries, "FJ", "Fiji", nil)

	prev := &model.CountryPeerGraph{
		BuiltAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Source:  "bgp.he.net",
		Nodes:   []model.CountryPeerNode{{ISO2: "FJ", Name: "Fiji", ASNCount: 1}},
		Edges:   nil,
	}
	if err := storage.WriteJSON(filepath.Join(dir, "index.json"), model.Index{
		GeneratedAt:      time.Now().UTC(),
		CollectorVersion: "test",
		Countries:        []model.IndexCountry{{ISO2: "FJ"}},
		CountryPeerGraph: prev,
	}); err != nil {
		t.Fatal(err)
	}

	t.Setenv("COLLECTOR_SKIP_HE_PEER_GRAPH", "1")
	pacific := &config.PacificList{Countries: []config.PacificCountry{{ISO2: "FJ", Name: "Fiji"}}}
	if err := Rebuild(dir, pacific); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "index.json"))
	var idx model.Index
	_ = json.Unmarshal(raw, &idx)
	if idx.CountryPeerGraph == nil || len(idx.CountryPeerGraph.Nodes) != 1 || idx.CountryPeerGraph.Nodes[0].ISO2 != "FJ" {
		t.Fatalf("want retained prev graph: %+v", idx.CountryPeerGraph)
	}
}

func writeCountry(t *testing.T, dir, iso, name string, networks []model.BGPHENetworkRow) {
	t.Helper()
	cf := model.CountryFile{
		ISO2:             iso,
		Name:             name,
		GeneratedAt:      time.Now().UTC(),
		CollectorVersion: "test",
	}
	if networks != nil {
		cf.BGPHurricaneElectric = &model.BGPHETable{Networks: networks}
	}
	if err := storage.WriteJSON(filepath.Join(dir, iso+".json"), cf); err != nil {
		t.Fatal(err)
	}
}
