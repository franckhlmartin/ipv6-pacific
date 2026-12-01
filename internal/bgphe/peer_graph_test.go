package bgphe

import (
	"testing"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

func TestBuildIPv6PeerGraph_v4AndV6(t *testing.T) {
	networks := []model.BGPHENetworkRow{
		{ASN: "AS45349", ASNNumber: 45349, Name: "Telecom Fiji Ltd", RoutesV4: 103, RoutesV6: 1},
		{ASN: "AS4638", ASNNumber: 4638, Name: "Telecom Fiji Limited", RoutesV4: 104, RoutesV6: 0},
		{ASN: "AS999", ASNNumber: 999, Name: "Peer With V6", RoutesV4: 5, RoutesV6: 2},
	}
	records := map[int]*ASNCacheRecord{
		45349: {PeersV4: []int{4638, 999}, PeersV6: []int{4638, 999}},
		4638:  {PeersV4: []int{45349}, PeersV6: []int{45349}},
		999:   {PeersV4: []int{45349}, PeersV6: []int{45349}},
	}
	g := BuildIPv6PeerGraph(networks, records, &CacheStats{Hits: 3}, time.Hour, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if g == nil || g.Incomplete {
		t.Fatalf("graph: %+v", g)
	}
	if len(g.Nodes) != 3 {
		t.Fatalf("nodes=%d", len(g.Nodes))
	}
	// 45349↔4638: IPv4 only (4638 has no v6 routes). 45349↔999: dual.
	if len(g.Edges) != 2 {
		t.Fatalf("edges=%v", g.Edges)
	}
	by := map[[2]int]model.BGPHEIPv6PeerEdge{}
	for _, e := range g.Edges {
		by[[2]int{e.A, e.B}] = e
	}
	eV4 := by[[2]int{4638, 45349}]
	if !eV4.IPv4 || eV4.IPv6 {
		t.Fatalf("45349↔4638 want v4-only: %+v", eV4)
	}
	eDual := by[[2]int{999, 45349}]
	if !eDual.IPv4 || !eDual.IPv6 {
		t.Fatalf("45349↔999 want dual: %+v", eDual)
	}
	byASN := map[int]model.BGPHEIPv6PeerNode{}
	for _, n := range g.Nodes {
		byASN[n.ASNNumber] = n
	}
	if !byASN[45349].HasIPv6Routes || byASN[4638].HasIPv6Routes {
		t.Fatalf("has_ipv6_routes: %+v", g.Nodes)
	}
}

func TestBuildIPv6PeerGraph_incompleteMissingASN(t *testing.T) {
	networks := []model.BGPHENetworkRow{
		{ASN: "AS1", ASNNumber: 1, Name: "A", RoutesV4: 1, RoutesV6: 1},
		{ASN: "AS2", ASNNumber: 2, Name: "B", RoutesV4: 1, RoutesV6: 1},
	}
	records := map[int]*ASNCacheRecord{1: {PeersV6: []int{2}}}
	g := BuildIPv6PeerGraph(networks, records, &CacheStats{BudgetStops: 1}, time.Hour, time.Time{})
	if g == nil || !g.Incomplete || len(g.Edges) != 1 || !g.Edges[0].IPv6 {
		t.Fatalf("got %+v", g)
	}
}

func TestResolveIPv6PeerGraph(t *testing.T) {
	prev := &model.BGPHEIPv6PeerGraph{Nodes: []model.BGPHEIPv6PeerNode{{ASNNumber: 1}}, Edges: nil}
	if ResolveIPv6PeerGraph(nil, prev) != prev {
		t.Fatal("nil candidate should keep prev")
	}
	complete := &model.BGPHEIPv6PeerGraph{Nodes: []model.BGPHEIPv6PeerNode{{ASNNumber: 2}}}
	if ResolveIPv6PeerGraph(complete, prev) != complete {
		t.Fatal("complete candidate wins")
	}
	incompleteEmpty := &model.BGPHEIPv6PeerGraph{Incomplete: true}
	if ResolveIPv6PeerGraph(incompleteEmpty, prev) != prev {
		t.Fatal("empty incomplete should keep prev")
	}
	incompleteNodes := &model.BGPHEIPv6PeerGraph{Incomplete: true, Nodes: []model.BGPHEIPv6PeerNode{{ASNNumber: 3}}}
	if ResolveIPv6PeerGraph(incompleteNodes, prev) != incompleteNodes {
		t.Fatal("incomplete with nodes should publish")
	}
}
