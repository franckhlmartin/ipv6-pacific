package bgphe

import (
	"fmt"
	"sort"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

// BuildIPv6PeerGraph projects HE IPv4/IPv6 peers onto the country ASN set.
// records maps ASN → cache (peers_v4 / peers_v6). ASNs missing from records mark incomplete.
func BuildIPv6PeerGraph(
	networks []model.BGPHENetworkRow,
	records map[int]*ASNCacheRecord,
	stats *CacheStats,
	cacheTTL time.Duration,
	now time.Time,
) *model.BGPHEIPv6PeerGraph {
	if len(networks) == 0 {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if cacheTTL <= 0 {
		cacheTTL = DefaultHEASNCacheTTL
	}

	countrySet := make(map[int]model.BGPHENetworkRow, len(networks))
	for _, row := range networks {
		if row.ASNNumber <= 0 {
			continue
		}
		countrySet[row.ASNNumber] = row
	}
	if len(countrySet) == 0 {
		return nil
	}

	incomplete := false
	nodes := make([]model.BGPHEIPv6PeerNode, 0, len(countrySet))
	type edgeFlags struct{ v4, v6 bool }
	edgeSet := make(map[[2]int]*edgeFlags)

	asns := make([]int, 0, len(countrySet))
	for asn := range countrySet {
		asns = append(asns, asn)
	}
	sort.Ints(asns)

	hasRoutesV4 := func(row model.BGPHENetworkRow) bool {
		return !row.HERoutesNA && row.RoutesV4 > 0
	}
	hasRoutesV6 := func(row model.BGPHENetworkRow) bool {
		return !row.HERoutesNA && row.RoutesV6 > 0
	}
	addEdges := func(asn int, peers []int, family string) {
		row := countrySet[asn]
		for _, peer := range peers {
			if peer <= 0 || peer == asn {
				continue
			}
			other, inCountry := countrySet[peer]
			if !inCountry {
				continue
			}
			if family == "v6" {
				if !hasRoutesV6(row) || !hasRoutesV6(other) {
					continue
				}
			} else {
				if !hasRoutesV4(row) || !hasRoutesV4(other) {
					continue
				}
			}
			a, b := asn, peer
			if a > b {
				a, b = b, a
			}
			key := [2]int{a, b}
			fl := edgeSet[key]
			if fl == nil {
				fl = &edgeFlags{}
				edgeSet[key] = fl
			}
			if family == "v6" {
				fl.v6 = true
			} else {
				fl.v4 = true
			}
		}
	}

	for _, asn := range asns {
		row := countrySet[asn]
		rec := records[asn]
		var peersV4, peersV6 []int
		if rec == nil {
			incomplete = true
		} else {
			peersV4 = rec.PeersV4
			peersV6 = rec.PeersV6
		}
		hasV6 := hasRoutesV6(row)
		nodes = append(nodes, model.BGPHEIPv6PeerNode{
			ASN:           fmt.Sprintf("AS%d", asn),
			ASNNumber:     asn,
			Name:          row.Name,
			PeersV4Total:  len(peersV4),
			PeersV6Total:  len(peersV6),
			RoutesV4:      row.RoutesV4,
			RoutesV6:      row.RoutesV6,
			HasIPv6Routes: hasV6,
		})
		addEdges(asn, peersV4, "v4")
		addEdges(asn, peersV6, "v6")
	}

	edges := make([]model.BGPHEIPv6PeerEdge, 0, len(edgeSet))
	for key, fl := range edgeSet {
		edges = append(edges, model.BGPHEIPv6PeerEdge{
			A:    key[0],
			B:    key[1],
			IPv4: fl.v4,
			IPv6: fl.v6,
		})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].A != edges[j].A {
			return edges[i].A < edges[j].A
		}
		return edges[i].B < edges[j].B
	})

	g := &model.BGPHEIPv6PeerGraph{
		BuiltAt:    now,
		Source:     "bgp.he.net",
		CacheTTL:   formatCacheTTL(cacheTTL),
		Incomplete: incomplete,
		Nodes:      nodes,
		Edges:      edges,
	}
	if stats != nil {
		g.CacheHits = stats.Hits
		g.FetchErrors = stats.FetchErrors
		if stats.BudgetStops > 0 {
			g.Incomplete = true
		}
	}
	return g
}

func formatCacheTTL(d time.Duration) string {
	if d <= 0 {
		return DefaultHEASNCacheTTL.String()
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return d.String()
}

// ResolveIPv6PeerGraph chooses the graph to publish given a newly built candidate and previous snapshot.
// Retains a previous complete graph when the candidate is nil or incomplete with no usable nodes from cache.
func ResolveIPv6PeerGraph(candidate, previous *model.BGPHEIPv6PeerGraph) *model.BGPHEIPv6PeerGraph {
	if candidate == nil {
		return previous
	}
	if !candidate.Incomplete {
		return candidate
	}
	if len(candidate.Nodes) > 0 {
		return candidate
	}
	if previous != nil {
		return previous
	}
	return candidate
}
