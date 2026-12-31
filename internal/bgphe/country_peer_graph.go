package bgphe

import (
	"sort"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

// MaxCountryPeerPairsPerEdge caps ASN-pair evidence stored on each economy edge.
const MaxCountryPeerPairsPerEdge = 12

// MaxTransitGraphNodes caps curated transit countries drawn on the home peer graph.
const MaxTransitGraphNodes = 12

// PeerRoleListed is a monitored economy node.
const PeerRoleListed = "listed"

// PeerRoleTransit is a curated non-monitored country shown as a third-party hub.
const PeerRoleTransit = "transit"

// EconomyASNInput is one economy's BGP table used to build the regional peer graph.
type EconomyASNInput struct {
	ISO2     string
	Name     string
	Centroid []float64 // optional [lon, lat]
	Networks []model.BGPHENetworkRow
}

// TransitCountryInput is one curated third-party country HE listing used as a graph hub.
type TransitCountryInput struct {
	ISO2     string
	Name     string
	Centroid []float64
	Networks []model.BGPHENetworkRow
}

// ASNIPv6Coverage counts HE country-listed ASNs and those with HE-observed IPv6 BGP peers.
// APNIC-only, Atlas-only, and global-enrich rows are excluded.
// known is how many listed ASNs have peer counts; 0 known means the metric should be hidden.
func ASNIPv6Coverage(networks []model.BGPHENetworkRow) (listed, withV6, known int) {
	for _, row := range networks {
		if !HECountryListed(row) {
			continue
		}
		listed++
		if !row.HEPeersKnown {
			continue
		}
		known++
		if row.PeersV6 > 0 {
			withV6++
		}
	}
	return listed, withV6, known
}

// ASNIPv6Pct returns the listed-ASN IPv6 percentage when the denominator is positive.
func ASNIPv6Pct(listed, withV6 int) *float64 {
	if listed <= 0 {
		return nil
	}
	p := 100 * float64(withV6) / float64(listed)
	return &p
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
	return BuildCountryPeerGraphWithTransit(economies, records, cacheTTL, now, nil, false)
}

// BuildCountryPeerGraphWithTransit adds curated transit-country hubs when listings are provided.
// transitIncomplete is true when a configured transit listing cache is missing.
func BuildCountryPeerGraphWithTransit(
	economies []EconomyASNInput,
	records map[int]*ASNCacheRecord,
	cacheTTL time.Duration,
	now time.Time,
	transit []TransitCountryInput,
	transitIncomplete bool,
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

	incomplete := transitIncomplete
	edges := make(map[[2]string]*countryPeerEdgeAcc)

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
			acc = &countryPeerEdgeAcc{pairs: make(map[[2]int]*model.CountryPeerASNPair)}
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

	listedISO := make(map[string]struct{}, len(isoOrder))
	for _, iso := range isoOrder {
		listedISO[iso] = struct{}{}
	}

	transitByISO := make(map[string]map[int]model.BGPHENetworkRow)
	transitName := make(map[string]string)
	transitCentroid := make(map[string][]float64)
	transitOrder := make([]string, 0, len(transit))
	asnTransit := make(map[int]string) // ASN → first transit ISO (listed economies win)
	for _, tc := range transit {
		iso := strings.ToUpper(strings.TrimSpace(tc.ISO2))
		if iso == "" {
			continue
		}
		if _, listed := listedISO[iso]; listed {
			continue
		}
		if _, exists := transitByISO[iso]; exists {
			continue
		}
		set := make(map[int]model.BGPHENetworkRow)
		for _, row := range tc.Networks {
			if row.ASNNumber <= 0 {
				continue
			}
			if _, inListed := asnEconomies[row.ASNNumber]; inListed {
				continue
			}
			set[row.ASNNumber] = row
			if _, taken := asnTransit[row.ASNNumber]; !taken {
				asnTransit[row.ASNNumber] = iso
			}
		}
		transitByISO[iso] = set
		name := strings.TrimSpace(tc.Name)
		if name == "" {
			name = iso
		}
		transitName[iso] = name
		if len(tc.Centroid) == 2 {
			transitCentroid[iso] = []float64{tc.Centroid[0], tc.Centroid[1]}
		}
		transitOrder = append(transitOrder, iso)
	}

	if len(asnTransit) > 0 {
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
					continue
				}
				addTransitPeers := func(peers []int, family string) {
					for _, peer := range peers {
						tISO, ok := asnTransit[peer]
						if !ok || tISO == iso {
							continue
						}
						otherRow, ok := transitByISO[tISO][peer]
						if !ok {
							continue
						}
						addPair(iso, tISO, asn, peer, family, row, otherRow)
					}
				}
				addTransitPeers(rec.PeersV4, "v4")
				addTransitPeers(rec.PeersV6, "v6")
			}
		}
	}

	keepTransit, omittedTransit := capTransitCountries(isoOrder, transitOrder, edges)

	nodes := make([]model.CountryPeerNode, 0, len(isoOrder)+len(keepTransit))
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
			Role:          PeerRoleListed,
			ASNCount:      len(set),
			HasIPv6Routes: hasV6,
		}
		if c, ok := isoCentroid[iso]; ok {
			n.Centroid = c
		}
		nodes = append(nodes, n)
	}
	keepTransitSet := make(map[string]struct{}, len(keepTransit))
	for _, iso := range keepTransit {
		keepTransitSet[iso] = struct{}{}
		set := transitByISO[iso]
		hasV6 := false
		for _, row := range set {
			if hasRoutesV6(row) {
				hasV6 = true
				break
			}
		}
		n := model.CountryPeerNode{
			ISO2:          iso,
			Name:          transitName[iso],
			Role:          PeerRoleTransit,
			ASNCount:      len(set),
			HasIPv6Routes: hasV6,
		}
		if c, ok := transitCentroid[iso]; ok {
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
		if _, aListed := listedISO[k[0]]; !aListed {
			if _, aKeep := keepTransitSet[k[0]]; !aKeep {
				continue
			}
		}
		if _, bListed := listedISO[k[1]]; !bListed {
			if _, bKeep := keepTransitSet[k[1]]; !bKeep {
				continue
			}
		}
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

	g := &model.CountryPeerGraph{
		BuiltAt:    now,
		Source:     "bgp.he.net",
		CacheTTL:   formatCacheTTL(cacheTTL),
		Incomplete: incomplete,
		Nodes:      nodes,
		Edges:      outEdges,
	}
	if len(transit) > 0 {
		g.TransitCap = MaxTransitGraphNodes
		g.TransitOmitted = omittedTransit
	}
	return g
}

type countryPeerEdgeAcc struct {
	v4, v6 bool
	pairs  map[[2]int]*model.CountryPeerASNPair
}

func capTransitCountries(listedOrder, transitOrder []string, edges map[[2]string]*countryPeerEdgeAcc) (keep, omitted []string) {
	listed := make(map[string]struct{}, len(listedOrder))
	for _, iso := range listedOrder {
		listed[iso] = struct{}{}
	}
	type score struct {
		iso     string
		listedN int
		pairs   int
	}
	scores := make([]score, 0, len(transitOrder))
	for _, iso := range transitOrder {
		listedN := 0
		pairs := 0
		seenListed := make(map[string]struct{})
		for k, acc := range edges {
			other := ""
			if k[0] == iso {
				other = k[1]
			} else if k[1] == iso {
				other = k[0]
			} else {
				continue
			}
			if _, ok := listed[other]; !ok {
				continue
			}
			if _, dup := seenListed[other]; !dup {
				seenListed[other] = struct{}{}
				listedN++
			}
			if acc != nil {
				pairs += len(acc.pairs)
			}
		}
		if listedN == 0 {
			continue
		}
		scores = append(scores, score{iso: iso, listedN: listedN, pairs: pairs})
	}
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].listedN != scores[j].listedN {
			return scores[i].listedN > scores[j].listedN
		}
		if scores[i].pairs != scores[j].pairs {
			return scores[i].pairs > scores[j].pairs
		}
		return scores[i].iso < scores[j].iso
	})
	if len(scores) > MaxTransitGraphNodes {
		for _, s := range scores[MaxTransitGraphNodes:] {
			omitted = append(omitted, s.iso)
		}
		scores = scores[:MaxTransitGraphNodes]
	}
	sort.Strings(omitted)
	keep = make([]string, 0, len(scores))
	for _, s := range scores {
		keep = append(keep, s.iso)
	}
	sort.Strings(keep)
	return keep, omitted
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
