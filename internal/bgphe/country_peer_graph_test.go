package bgphe

import (
	"testing"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

func TestBuildCountryPeerGraph_crossEconomy(t *testing.T) {
	economies := []EconomyASNInput{
		{
			ISO2: "FJ",
			Name: "Fiji",
			Networks: []model.BGPHENetworkRow{
				{ASNNumber: 45349, Name: "Telecom Fiji", RoutesV4: 10, RoutesV6: 1},
				{ASNNumber: 14593, Name: "Starlink (APNIC Labs only)", RoutesV4: 100, RoutesV6: 50, HERoutesGlobal: true},
			},
		},
		{
			ISO2: "TO",
			Name: "Tonga",
			Networks: []model.BGPHENetworkRow{
				{ASNNumber: 132246, Name: "Tonga Communications", RoutesV4: 5, RoutesV6: 2},
				{ASNNumber: 14593, Name: "Starlink (APNIC Labs only)", RoutesV4: 100, RoutesV6: 50, HERoutesGlobal: true},
			},
		},
		{
			ISO2: "TK",
			Name: "Tokelau",
			Networks: []model.BGPHENetworkRow{
				{ASNNumber: 55523, Name: "Teletok", RoutesV4: 3, RoutesV6: 0},
			},
		},
	}
	records := map[int]*ASNCacheRecord{
		45349:  {PeersV4: []int{132246, 14593}, PeersV6: []int{132246}},
		132246: {PeersV4: []int{45349}, PeersV6: []int{45349}},
		55523:  {PeersV4: []int{14593}, PeersV6: nil},
		14593:  {PeersV4: []int{45349, 55523, 132246}, PeersV6: []int{45349, 132246}},
	}
	g := BuildCountryPeerGraph(economies, records, time.Hour, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if g == nil || g.Incomplete {
		t.Fatalf("graph: %+v", g)
	}
	if len(g.Nodes) != 3 {
		t.Fatalf("nodes=%d want 3", len(g.Nodes))
	}
	byISO := map[string]model.CountryPeerNode{}
	for _, n := range g.Nodes {
		byISO[n.ISO2] = n
	}
	if !byISO["FJ"].HasIPv6Routes || !byISO["TO"].HasIPv6Routes || byISO["TK"].HasIPv6Routes {
		t.Fatalf("has_ipv6_routes: %+v", g.Nodes)
	}
	if byISO["FJ"].ASNCount != 1 || byISO["TO"].ASNCount != 1 || byISO["TK"].ASNCount != 1 {
		t.Fatalf("asn_count (HE-listed only): %+v", g.Nodes)
	}
	// Starlink is HERoutesGlobal — must not create FJ↔TK via 14593, nor inflate ASN counts.
	// Real edge: 45349↔132246 → FJ↔TO dual.
	if len(g.Edges) != 1 {
		t.Fatalf("edges=%v want 1 (FJ↔TO)", g.Edges)
	}
	e := g.Edges[0]
	if e.A != "FJ" || e.B != "TO" || !e.IPv4 || !e.IPv6 {
		t.Fatalf("edge want FJ↔TO dual: %+v", e)
	}
	if len(e.Pairs) != 1 || e.Pairs[0].A != 45349 || e.Pairs[0].B != 132246 {
		t.Fatalf("pairs: %+v", e.Pairs)
	}
	if e.Pairs[0].AName == "" || e.Pairs[0].BName == "" {
		t.Fatalf("pair names: %+v", e.Pairs[0])
	}
}

func TestBuildCountryPeerGraph_includesZeroASNEconomies(t *testing.T) {
	economies := []EconomyASNInput{
		{ISO2: "FJ", Name: "Fiji", Centroid: []float64{178.1, -17.7}, Networks: []model.BGPHENetworkRow{
			{ASNNumber: 45349, RoutesV4: 1, RoutesV6: 1},
		}},
		{ISO2: "WS", Name: "Samoa", Centroid: []float64{-172.1, -13.8}}, // no HE ASNs yet
	}
	records := map[int]*ASNCacheRecord{45349: {PeersV4: []int{}, PeersV6: []int{}}}
	g := BuildCountryPeerGraph(economies, records, time.Hour, time.Time{})
	if g == nil || len(g.Nodes) != 2 {
		t.Fatalf("want both economies as nodes: %+v", g)
	}
	by := map[string]model.CountryPeerNode{}
	for _, n := range g.Nodes {
		by[n.ISO2] = n
	}
	if by["WS"].ASNCount != 0 || len(by["WS"].Centroid) != 2 {
		t.Fatalf("WS node: %+v", by["WS"])
	}
}

func TestBuildCountryPeerGraph_sameASNBothCountriesNoEdge(t *testing.T) {
	economies := []EconomyASNInput{
		{ISO2: "FJ", Name: "Fiji", Networks: []model.BGPHENetworkRow{
			{ASNNumber: 100, Name: "Shared", RoutesV4: 1, RoutesV6: 1},
		}},
		{ISO2: "TO", Name: "Tonga", Networks: []model.BGPHENetworkRow{
			{ASNNumber: 100, Name: "Shared", RoutesV4: 1, RoutesV6: 1},
		}},
	}
	records := map[int]*ASNCacheRecord{
		100: {PeersV4: []int{100}, PeersV6: []int{999}},
	}
	g := BuildCountryPeerGraph(economies, records, time.Hour, time.Time{})
	if g == nil || len(g.Nodes) != 2 {
		t.Fatalf("nodes: %+v", g)
	}
	if len(g.Edges) != 0 {
		t.Fatalf("same ASN alone must not create edge: %+v", g.Edges)
	}
}

func TestBuildCountryPeerGraph_incomplete(t *testing.T) {
	economies := []EconomyASNInput{
		{ISO2: "FJ", Networks: []model.BGPHENetworkRow{{ASNNumber: 1, RoutesV4: 1, RoutesV6: 1}}},
		{ISO2: "TO", Networks: []model.BGPHENetworkRow{{ASNNumber: 2, RoutesV4: 1, RoutesV6: 1}}},
	}
	records := map[int]*ASNCacheRecord{1: {PeersV6: []int{2}}}
	g := BuildCountryPeerGraph(economies, records, time.Hour, time.Time{})
	if g == nil || !g.Incomplete {
		t.Fatalf("want incomplete: %+v", g)
	}
	if len(g.Edges) != 1 || !g.Edges[0].IPv6 {
		t.Fatalf("partial edge from available cache: %+v", g.Edges)
	}
}

func TestResolveCountryPeerGraph(t *testing.T) {
	prev := &model.CountryPeerGraph{Nodes: []model.CountryPeerNode{{ISO2: "FJ"}}}
	if ResolveCountryPeerGraph(nil, prev) != prev {
		t.Fatal("nil candidate should keep prev")
	}
	complete := &model.CountryPeerGraph{Nodes: []model.CountryPeerNode{{ISO2: "TO"}}}
	if ResolveCountryPeerGraph(complete, prev) != complete {
		t.Fatal("complete candidate wins")
	}
	incompleteEmpty := &model.CountryPeerGraph{Incomplete: true}
	if ResolveCountryPeerGraph(incompleteEmpty, prev) != prev {
		t.Fatal("empty incomplete should keep prev")
	}
	incompleteNodes := &model.CountryPeerGraph{Incomplete: true, Nodes: []model.CountryPeerNode{{ISO2: "TK"}}}
	if ResolveCountryPeerGraph(incompleteNodes, prev) != incompleteNodes {
		t.Fatal("incomplete with nodes should publish")
	}
}

func TestASNIPv6Coverage(t *testing.T) {
	listed, withV6, known := ASNIPv6Coverage([]model.BGPHENetworkRow{
		{ASNNumber: 1, RoutesV6: 2, PeersV6: 3, HEPeersKnown: true},
		{ASNNumber: 2, RoutesV6: 1, PeersV6: 0, HEPeersKnown: true},
		{ASNNumber: 3, RoutesV6: 9, PeersV6: 8, HEPeersKnown: true, HERoutesGlobal: true},
		{ASNNumber: 4, RoutesV6: 1, PeersV6: 2, HEPeersKnown: true, HERoutesNA: true},
		{ASNNumber: 5, RoutesV6: 4, PeersV6: 1},
	})
	if listed != 3 || withV6 != 1 || known != 2 {
		t.Fatalf("listed=%d withV6=%d known=%d", listed, withV6, known)
	}
	if ASNIPv6Pct(0, 0) != nil {
		t.Fatal("empty denominator")
	}
	p := ASNIPv6Pct(2, 1)
	if p == nil || *p != 50 {
		t.Fatalf("pct=%v", p)
	}
}

func TestBuildCountryPeerGraph_transitHub(t *testing.T) {
	economies := []EconomyASNInput{
		{ISO2: "FJ", Name: "Fiji", Networks: []model.BGPHENetworkRow{
			{ASNNumber: 45349, Name: "Telecom Fiji", RoutesV4: 4, RoutesV6: 1},
		}},
		{ISO2: "TK", Name: "Tokelau", Networks: []model.BGPHENetworkRow{
			{ASNNumber: 55523, Name: "Teletok", RoutesV4: 2, RoutesV6: 1},
		}},
	}
	records := map[int]*ASNCacheRecord{
		45349: {PeersV4: []int{4637}, PeersV6: []int{4637}},
		55523: {PeersV4: []int{4637}, PeersV6: nil},
	}
	transit := []TransitCountryInput{{
		ISO2: "AU", Name: "Australia", Centroid: []float64{134, -25},
		Networks: []model.BGPHENetworkRow{
			{ASNNumber: 4637, Name: "Telstra", RoutesV4: 100, RoutesV6: 20},
		},
	}}
	g := BuildCountryPeerGraphWithTransit(economies, records, time.Hour, time.Time{}, transit, false)
	if g == nil || g.Incomplete {
		t.Fatalf("graph: %+v", g)
	}
	roles := map[string]string{}
	for _, n := range g.Nodes {
		roles[n.ISO2] = n.Role
	}
	if roles["FJ"] != PeerRoleListed || roles["AU"] != PeerRoleTransit {
		t.Fatalf("roles: %+v", g.Nodes)
	}
	if len(g.Edges) != 2 {
		t.Fatalf("want FJ-AU and TK-AU, got %+v", g.Edges)
	}
}

func TestHECountryListed(t *testing.T) {
	if !HECountryListed(model.BGPHENetworkRow{ASNNumber: 1}) {
		t.Fatal("plain HE row")
	}
	if HECountryListed(model.BGPHENetworkRow{ASNNumber: 1, HERoutesGlobal: true}) {
		t.Fatal("global enrich")
	}
	if HECountryListed(model.BGPHENetworkRow{ASNNumber: 1, HERoutesNA: true}) {
		t.Fatal("routes NA")
	}
	if HECountryListed(model.BGPHENetworkRow{}) {
		t.Fatal("zero ASN")
	}
}
