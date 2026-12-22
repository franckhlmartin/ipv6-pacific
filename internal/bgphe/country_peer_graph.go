package bgphe

import (
	"sort"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

// MaxCountryPeerPairsPerEdge caps ASN-pair evidence stored on each economy edge.
const MaxCountryPeerPairsPerEdge = 12

// EconomyASNInput is one economy's BGP table used to build the regional peer graph.
type EconomyASNInput struct {
	ISO2     string
	Name     string
	Centroid []float64 // optional [lon, lat]
	Networks []model.BGPHENetworkRow
}

// HECountryListed reports whether a row comes from the HE country listing
// (not APNIC-only / Atlas-only / global-route enrich).
func HECountryListed(row model.BGPHENetworkRow) bool {
	return row.ASNNumber > 0 && !row.HERoutesNA && !row.HERoutesGlobal
}

// BuildCountryPeerGraph projects HE peers onto HE country-listed ASNs across economies.
// All input economies become nodes (for map-like layout); edges use HE country-listed ASNs only.
// records maps ASN → cache (peers_v4 / peers_v6). Missing cache marks incomplete.
func BuildCountryPeerGraph(
	economies []EconomyASNInput,
	records map[int]*ASNCacheRecord,
	cacheTTL time.Duration,
	now time.Time,
) *model.CountryPeerGraph {
	if len(economies) == 0 {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if cacheTTL <= 0 {
		cacheTTL = DefaultHEASNCacheTTL
	}

	// Per-economy HE country ASN set (may be empty).
	byISO := make(map[string]map[int]model.BGPHENetworkRow)
	isoOrder := make([]string, 0, len(economies))
	isoName := make(map[string]string, len(economies))
	isoCentroid := make(map[string][]float64, len(economies))
	// ASN → economies that list it (HE country only).
	asnEconomies := make(map[int][]string)

	for _, eco := range economies {
		iso := strings.ToUpper(strings.TrimSpace(eco.ISO2))
		if iso == "" {
			continue
		}
		if _, exists := byISO[iso]; exists {
			continue
		}
		set := make(map[int]model.BGPHENetworkRow)
		for _, row := range eco.Networks {
			if !HECountryListed(row) {
				continue
			}
			set[row.ASNNumber] = row
			asnEconomies[row.ASNNumber] = appendUniqueISO(asnEconomies[row.ASNNumber], iso)
		}
		byISO[iso] = set
		isoName[iso] = strings.TrimSpace(eco.Name)
		if isoName[iso] == "" {
			isoName[iso] = iso
		}
		if len(eco.Centroid) == 2 {
			isoCentroid[iso] = []float64{eco.Centroid[0], eco.Centroid[1]}
		}
		isoOrder = append(isoOrder, iso)
	}
	sort.Strings(isoOrder)
	if len(isoOrder) == 0 {
		return nil
	}

	incomplete := false
	type edgeAcc struct {
		v4, v6 bool
		pairs  map[[2]int]*model.CountryPeerASNPair
	}
	edges := make(map[[2]string]*edgeAcc)

	hasRoutesV4 := func(row model.BGPHENetworkRow) bool {
		return !row.HERoutesNA && row.RoutesV4 > 0
	}
	hasRoutesV6 := func(row model.BGPHENetworkRow) bool {
		return !row.HERoutesNA && row.RoutesV6 > 0
	}

	addPair := func(isoA, isoB string, asnA, asnB int, family string, rowA, rowB model.BGPHENetworkRow) {
		if isoA == isoB || asnA == asnB || asnA <= 0 || asnB <= 0 {
			return
		}
		if family == "v6" {
			if !hasRoutesV6(rowA) || !hasRoutesV6(rowB) {
				return
			}
		} else {
			if !hasRoutesV4(rowA) || !hasRoutesV4(rowB) {
				return
			}
		}
		aISO, bISO := isoA, isoB
		if aISO > bISO {
			aISO, bISO = bISO, aISO
		}
		key := [2]string{aISO, bISO}
		acc := edges[key]
		if acc == nil {
			acc = &edgeAcc{pairs: make(map[[2]int]*model.CountryPeerASNPair)}
			edges[key] = acc
		}
		pa, pb := asnA, asnB
		nameA, nameB := rowA.Name, rowB.Name
		isoForA, isoForB := isoA, isoB
		if pa > pb {
			pa, pb = pb, pa
			nameA, nameB = nameB, nameA
			isoForA, isoForB = isoForB, isoForA
		}
		pk := [2]int{pa, pb}
		pair := acc.pairs[pk]
		if pair == nil {
			pair = &model.CountryPeerASNPair{
				A:     pa,
				B:     pb,
				AName: strings.TrimSpace(nameA),
				BName: strings.TrimSpace(nameB),
				AISO:  isoForA,
				BISO:  isoForB,
			}
			acc.pairs[pk] = pair
		} else {
			if pair.AName == "" && strings.TrimSpace(nameA) != "" {
				pair.AName = strings.TrimSpace(nameA)
			}
			if pair.BName == "" && strings.TrimSpace(nameB) != "" {
				pair.BName = strings.TrimSpace(nameB)
			}
			if pair.AISO == "" {
				pair.AISO = isoForA
			}
			if pair.BISO == "" {
				pair.BISO = isoForB
			}
		}
		if family == "v6" {
			acc.v6 = true
			pair.IPv6 = true
		} else {
			acc.v4 = true
			pair.IPv4 = true
		}
	}

	for _, iso := range isoOrder {
		set := byISO[iso]
		asns := make([]int, 0, len(set))
		for asn := range set {
			asns = append(asns, asn)
		}
		sort.Ints(asns)
		for _, asn := range asns {
			row := set[asn]
			rec := records[asn]
			if rec == nil {
				incomplete = true
				continue
			}
			for _, peer := range rec.PeersV4 {
				for _, otherISO := range asnEconomies[peer] {
					if otherISO == iso {
						continue
					}
					otherRow, ok := byISO[otherISO][peer]
					if !ok {
						continue
					}
					addPair(iso, otherISO, asn, peer, "v4", row, otherRow)
				}
			}
			for _, peer := range rec.PeersV6 {
				for _, otherISO := range asnEconomies[peer] {
					if otherISO == iso {
						continue
					}
					otherRow, ok := byISO[otherISO][peer]
					if !ok {
						continue
					}
					addPair(iso, otherISO, asn, peer, "v6", row, otherRow)
				}
			}
		}
	}

	nodes := make([]model.CountryPeerNode, 0, len(isoOrder))
	for _, iso := range isoOrder {
		set := byISO[iso]
		hasV6 := false
		for _, row := range set {
			if hasRoutesV6(row) {
				hasV6 = true
				break
			}
		}
		n := model.CountryPeerNode{
			ISO2:          iso,
			Name:          isoName[iso],
			ASNCount:      len(set),
			HasIPv6Routes: hasV6,
		}
		if c, ok := isoCentroid[iso]; ok {
			n.Centroid = c
		}
		nodes = append(nodes, n)
	}

	outEdges := make([]model.CountryPeerEdge, 0, len(edges))
	edgeKeys := make([][2]string, 0, len(edges))
	for k := range edges {
		edgeKeys = append(edgeKeys, k)
	}
	sort.Slice(edgeKeys, func(i, j int) bool {
		if edgeKeys[i][0] != edgeKeys[j][0] {
			return edgeKeys[i][0] < edgeKeys[j][0]
		}
		return edgeKeys[i][1] < edgeKeys[j][1]
	})
	for _, k := range edgeKeys {
		acc := edges[k]
		pairs := make([]model.CountryPeerASNPair, 0, len(acc.pairs))
		for _, p := range acc.pairs {
			pairs = append(pairs, *p)
		}
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].A != pairs[j].A {
				return pairs[i].A < pairs[j].A
			}
			return pairs[i].B < pairs[j].B
		})
		truncated := false
		if len(pairs) > MaxCountryPeerPairsPerEdge {
			pairs = pairs[:MaxCountryPeerPairsPerEdge]
			truncated = true
		}
		outEdges = append(outEdges, model.CountryPeerEdge{
			A:              k[0],
			B:              k[1],
			IPv4:           acc.v4,
			IPv6:           acc.v6,
			Pairs:          pairs,
			PairsTruncated: truncated,
		})
	}

	return &model.CountryPeerGraph{
		BuiltAt:    now,
		Source:     "bgp.he.net",
		CacheTTL:   formatCacheTTL(cacheTTL),
		Incomplete: incomplete,
		Nodes:      nodes,
		Edges:      outEdges,
	}
}

// ResolveCountryPeerGraph chooses the regional graph to publish.
// Retains a previous complete graph when the candidate is nil or incomplete with no nodes.
func ResolveCountryPeerGraph(candidate, previous *model.CountryPeerGraph) *model.CountryPeerGraph {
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

func appendUniqueISO(list []string, iso string) []string {
	for _, existing := range list {
		if existing == iso {
			return list
		}
	}
	return append(list, iso)
}
