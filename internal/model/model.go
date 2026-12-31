package model

import "time"

// CollectorVersion is embedded in generated JSON for traceability.
const CollectorVersion = "0.5.3"

// DeployClass matches UI color semantics (orange / blue / green).
type DeployClass string

const (
	DeployIPv4Only DeployClass = "ipv4_only"
	DeployDual     DeployClass = "dual_stack"
	DeployIPv6Only DeployClass = "ipv6_only"
	DeployUnknown  DeployClass = "unknown"
)

// Index is written to data/index.json.
type Index struct {
	GeneratedAt      time.Time         `json:"generated_at"`
	CollectorVersion string            `json:"collector_version"`
	Countries        []IndexCountry    `json:"countries"`
	CountryPeerGraph *CountryPeerGraph `json:"country_peer_graph,omitempty"` // HE-visible peering among economies
}

// IndexCountry summarizes one economy for the map and listing APIs.
type IndexCountry struct {
	ISO2               string                 `json:"iso2"`
	Name               string                 `json:"name"`
	DomainCount        int                    `json:"domain_count"`
	Summary            DeploymentSummary      `json:"summary"`
	DeploymentScorePct float64                `json:"deployment_score_pct"` // mean RowScore / 4 · 100 (0–100); comparable across economies
	Centroid           []float64              `json:"centroid,omitempty"`   // [lon, lat] for GeoJSON/map
	APNICLabs          *APNICSnapshot         `json:"apnic_labs,omitempty"`
	RipeAtlas          *RipeAtlasIndexSummary `json:"ripe_atlas,omitempty"` // compact probe census for home table
	// HE country-listed ASN IPv6 coverage from HE ASN-page IPv6 BGP peers > 0
	// (excludes APNIC-only / Atlas-only / global-enrich rows).
	ListedASNCount int        `json:"listed_asn_count,omitempty"`
	IPv6ASNCount   int        `json:"ipv6_asn_count,omitempty"`
	ASNIPv6Pct     *float64   `json:"asn_ipv6_pct,omitempty"` // set when listed_asn_count > 0 and peer counts are known; 0 is valid
	LastCollected  *time.Time `json:"last_collected,omitempty"`
}

// HasASNIPv6Pct reports whether ASN IPv6 % can be shown.
func (c IndexCountry) HasASNIPv6Pct() bool {
	return c.ListedASNCount > 0 && c.ASNIPv6Pct != nil
}

// ASNIPv6PctValue returns the ASN IPv6 percentage, or 0 when unset.
func (c IndexCountry) ASNIPv6PctValue() float64 {
	if c.ASNIPv6Pct == nil {
		return 0
	}
	return *c.ASNIPv6Pct
}

// DeploymentSummary rolls up domain deployment classes for counters on /country header.
type DeploymentSummary struct {
	IPv4Only int `json:"ipv4_only"`
	Dual     int `json:"dual_stack"`
	IPv6Only int `json:"ipv6_only"`
	DNS      int `json:"dns_measured"` // domains with DNS column populated
	Mail     int `json:"mail_measured"`
	Web      int `json:"web_measured"`
	DNSSEC   int `json:"dnssec_measured"`
}

// CountryFile is data/countries/{ISO2}.json.
type CountryFile struct {
	ISO2                 string             `json:"iso2"`
	Name                 string             `json:"name"`
	GeneratedAt          time.Time          `json:"generated_at"` // UTC wall time when this file was last written
	CollectorVersion     string             `json:"collector_version"`
	Domains              []DomainResult     `json:"domains"`
	APNICLabs            *APNICSnapshot     `json:"apnic_labs,omitempty"`
	BGPHurricaneElectric *BGPHETable        `json:"bgp_he_net,omitempty"` // Hurricane Electric country BGP listing (scraped)
	RipeAtlas            *RipeAtlasSnapshot `json:"ripe_atlas,omitempty"` // RIPE Atlas probe census (privacy-safe)
}

// RipeAtlasIndexSummary is the compact probe census copied into index.json for the home table.
type RipeAtlasIndexSummary struct {
	Connected int       `json:"connected"`
	Total     int       `json:"total"`
	IPv4Works int       `json:"ipv4_works"`
	IPv6Works int       `json:"ipv6_works"`
	FetchedAt time.Time `json:"fetched_at"`
}

// RipeAtlasSnapshot is a privacy-safe RIPE Atlas probe census for one economy.
type RipeAtlasSnapshot struct {
	SourceURL         string           `json:"source_url"`
	FetchedAt         time.Time        `json:"fetched_at"`
	Total             int              `json:"total"`
	Connected         int              `json:"connected"`
	IPv4Capable       int              `json:"ipv4_capable"`
	IPv4Works         int              `json:"ipv4_works"`
	IPv6Capable       int              `json:"ipv6_capable"`
	IPv6Works         int              `json:"ipv6_works"`
	StarlinkConnected int              `json:"starlink_connected"`
	SatelliteTagged   int              `json:"satellite_tagged"`
	Anchors           int              `json:"anchors"`
	Probes            []RipeAtlasProbe `json:"probes,omitempty"`
}

// RipeAtlasProbe is a short public summary; never store addresses or geometry.
// Description is the public Atlas host label (may be empty); used for Atlas-only ASN rows / no-ASN table.
type RipeAtlasProbe struct {
	ID          int        `json:"id"`
	Status      string     `json:"status"`                 // Connected, Disconnected, Abandoned, Never Connected, Written Off, …
	StatusSince *time.Time `json:"status_since,omitempty"` // when status last changed (from Atlas)
	Description string     `json:"description,omitempty"`  // public Atlas description (truncated)
	ASNv4       int        `json:"asn_v4,omitempty"`
	ASNv6       int        `json:"asn_v6,omitempty"`
	Tags        []string   `json:"tags,omitempty"` // selected slugs only
	IsAnchor    bool       `json:"is_anchor,omitempty"`
}

// BGPHETable is a merged snapshot: HE country BGP listing plus APNIC Labs per-ASN IPv6 preference.
type BGPHETable struct {
	SourceURL           string            `json:"source_url"`
	FetchedAt           time.Time         `json:"fetched_at"`
	APNICStatsSourceURL string            `json:"apnic_stats_source_url,omitempty"`
	APNICStatsFetchedAt time.Time         `json:"apnic_stats_fetched_at,omitempty"`
	Networks            []BGPHENetworkRow `json:"networks"`
	// IPv6PeerGraph is HE-visible IPv6 peering among Networks only (optional).
	IPv6PeerGraph *BGPHEIPv6PeerGraph `json:"ipv6_peer_graph,omitempty"`
}

// BGPHEIPv6PeerGraph is an undirected subgraph of HE IPv6 peers restricted to this economy's ASN list.
type BGPHEIPv6PeerGraph struct {
	BuiltAt     time.Time           `json:"built_at"`
	Source      string              `json:"source"`
	CacheTTL    string              `json:"cache_ttl,omitempty"`
	Incomplete  bool                `json:"incomplete,omitempty"`
	CacheHits   int                 `json:"cache_hits,omitempty"`
	FetchErrors int                 `json:"fetch_errors,omitempty"`
	Nodes       []BGPHEIPv6PeerNode `json:"nodes"`
	Edges       []BGPHEIPv6PeerEdge `json:"edges"`
}

// BGPHEIPv6PeerNode is one ASN in the country-local peer graph.
type BGPHEIPv6PeerNode struct {
	ASN           string `json:"asn"`
	ASNNumber     int    `json:"asn_number"`
	Name          string `json:"name"`
	PeersV4Total  int    `json:"peers_v4_total"` // global HE IPv4 peer count
	PeersV6Total  int    `json:"peers_v6_total"` // global HE IPv6 peer count
	RoutesV4      int    `json:"routes_v4"`
	RoutesV6      int    `json:"routes_v6"`
	HasIPv6Routes bool   `json:"has_ipv6_routes"` // UI fill: IPv6 BGP peers > 0 when peer counts are known
}

// BGPHEIPv6PeerEdge is an undirected HE-visible peer link (A < B).
// IPv4 / IPv6 flags may both be set when HE observes peering in both families.
type BGPHEIPv6PeerEdge struct {
	A    int  `json:"a"`
	B    int  `json:"b"`
	IPv4 bool `json:"ipv4,omitempty"`
	IPv6 bool `json:"ipv6,omitempty"`
}

// CountryPeerGraph is HE-visible peering among economies (home-page regional graph).
// Nodes are ISO2 economies; edges exist when distinct HE country-listed ASNs peer across economies.
// Transit nodes (role=transit) are curated non-monitored countries used as HE-visible third parties.
type CountryPeerGraph struct {
	BuiltAt        time.Time         `json:"built_at"`
	Source         string            `json:"source"`
	CacheTTL       string            `json:"cache_ttl,omitempty"`
	Incomplete     bool              `json:"incomplete,omitempty"`
	TransitCap     int               `json:"transit_cap,omitempty"`
	TransitOmitted []string          `json:"transit_omitted,omitempty"`
	Nodes          []CountryPeerNode `json:"nodes"`
	Edges          []CountryPeerEdge `json:"edges"`
}

// CountryPeerNode is one economy in the regional peer graph.
type CountryPeerNode struct {
	ISO2          string    `json:"iso2"`
	Name          string    `json:"name"`
	Role          string    `json:"role,omitempty"`     // empty/"listed" = monitored economy; "transit" = curated third party
	ASNCount      int       `json:"asn_count"`          // HE country-listed ASNs only
	HasIPv6Routes bool      `json:"has_ipv6_routes"`    // any HE-listed ASN with routes_v6 > 0
	Centroid      []float64 `json:"centroid,omitempty"` // [lon, lat] for map-like layout fallback
}

// CountryPeerEdge is an undirected economy↔economy edge (ISO2 A < B lexicographically).
type CountryPeerEdge struct {
	A              string               `json:"a"`
	B              string               `json:"b"`
	IPv4           bool                 `json:"ipv4,omitempty"`
	IPv6           bool                 `json:"ipv6,omitempty"`
	Pairs          []CountryPeerASNPair `json:"pairs,omitempty"`
	PairsTruncated bool                 `json:"pairs_truncated,omitempty"`
}

// CountryPeerASNPair is one HE-visible ASN peer pair that contributed to a country edge.
type CountryPeerASNPair struct {
	A     int    `json:"a"`
	B     int    `json:"b"`
	AName string `json:"a_name,omitempty"`
	BName string `json:"b_name,omitempty"`
	AISO  string `json:"a_iso,omitempty"` // economy of ASN A
	BISO  string `json:"b_iso,omitempty"` // economy of ASN B
	IPv4  bool   `json:"ipv4,omitempty"`
	IPv6  bool   `json:"ipv6,omitempty"`
}

// BGPHENetworkRow is one ASN in the merged BGP / APNIC table.
type BGPHENetworkRow struct {
	ASN              string  `json:"asn"`        // e.g. AS38442
	ASNNumber        int     `json:"asn_number"` // numeric ASN for sorting
	Name             string  `json:"name"`
	RoutesV4         int     `json:"routes_v4"`
	RoutesV6         int     `json:"routes_v6"`
	IPv6PreferredPct float64 `json:"ipv6preferred"` // APNIC Labs IPv6 preferred % for this economy (country-scoped)
	HERoutesNA       bool    `json:"he_routes_na,omitempty"`
	// HERoutesGlobal is true when RoutesV4/V6 came from bgp.he.net/AS{n} (worldwide announced
	// prefixes) rather than the HE country listing. IPv6PreferredPct remains country-scoped.
	HERoutesGlobal bool `json:"he_routes_global,omitempty"`
	// PeersV4 / PeersV6 are HE ASN-page "BGP Peers Observed" counts (worldwide).
	// HEPeersKnown is false when the ASN cache/page was unavailable; 0 peers is valid when known.
	PeersV4      int  `json:"peers_v4"`
	PeersV6      int  `json:"peers_v6"`
	HEPeersKnown bool `json:"he_peers_known,omitempty"`
	APNICSamples int  `json:"apnic_samples,omitempty"`
	// RPKI (RIPEstat sampled prefix validation)
	RPKICheckedPrefixes int       `json:"rpki_checked_prefixes,omitempty"`
	RPKIValid           int       `json:"rpki_valid,omitempty"`
	RPKIInvalid         int       `json:"rpki_invalid,omitempty"`
	RPKIUnknown         int       `json:"rpki_unknown,omitempty"`
	RPKIScorePct        float64   `json:"rpki_score_pct,omitempty"`
	RPKIWorstStatus     string    `json:"rpki_worst_status,omitempty"` // valid, invalid, unknown
	RPKIError           string    `json:"rpki_error,omitempty"`
	RPKISourceURL       string    `json:"rpki_source_url,omitempty"`
	RPKICheckedAt       time.Time `json:"rpki_checked_at,omitempty"`
}

// DomainResult is one row in the Afrinic-style table.
type DomainResult struct {
	Domain       string          `json:"domain"`
	Organization string          `json:"organization,omitempty"`
	Sector       string          `json:"sector,omitempty"`
	DNS          ServiceColumn   `json:"dns"`
	Mail         ServiceColumn   `json:"mail"`
	Web          ServiceColumn   `json:"web"`
	DNSSEC       DNSSECColumn    `json:"dnssec"`
	DMARC        DMARCColumn     `json:"dmarc"`
	DNSHosts     []ServiceHost   `json:"dns_hosts,omitempty"`  // collector ≥0.4
	MailHosts    []ServiceHost   `json:"mail_hosts,omitempty"` // collector ≥0.4
	WebHosts     []ServiceHost   `json:"web_hosts,omitempty"`  // collector ≥0.4 discovered HTTPS host + A/AAAA
	WebHost      string          `json:"web_host,omitempty"`   // collector ≥0.4; same as WebHosts[0].Host when set
	WebProbes    []ProbeEndpoint `json:"web_probes,omitempty"` // collector ≥0.4 family-level HTTPS probes
	RollupClass  DeployClass     `json:"rollup_class"`
	Error        string          `json:"error,omitempty"`
	CollectedAt  time.Time       `json:"collected_at,omitempty"` // UTC when this row's checks finished
}

// ProbeEndpoint is one IP (or family-level) probe outcome with a stable error token.
type ProbeEndpoint struct {
	IP     string `json:"ip,omitempty"` // empty for family-level web probes
	Family string `json:"family"`       // "ipv4" | "ipv6"
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"` // timeout, refused, no_banner, http_5xx, dns_error, …
}

// ServiceHost is one NS or MX hostname with resolved addresses and per-IP probes.
type ServiceHost struct {
	Host     string          `json:"host"`
	Location string          `json:"location,omitempty"` // I, P, O
	IPv4     []string        `json:"ipv4,omitempty"`
	IPv6     []string        `json:"ipv6,omitempty"`
	Probes   []ProbeEndpoint `json:"probes,omitempty"`
}

// ServiceMetrics holds NIST-style counts per address family.
type ServiceMetrics struct {
	Configured  int `json:"configured"`
	Reachable   int `json:"reachable"`
	Operational int `json:"operational"`
}

// ServiceColumn combines v4/v6 metrics + location tag + display string for table cells.
type ServiceColumn struct {
	Location        string         `json:"location"` // I, P, O, M, -, S, L
	IPv4            ServiceMetrics `json:"ipv4"`
	IPv6            ServiceMetrics `json:"ipv6"`
	Class           DeployClass    `json:"class"`
	Display         string         `json:"display"` // compact summary for UI
	IntentionallyNA bool           `json:"intentionally_na,omitempty"`
}

// DNSSECColumn stores a simplified DNSSEC state for the zone apex.
type DNSSECColumn struct {
	State   string `json:"state"`   // good, island, unsigned, error
	Summary string `json:"summary"` // e.g. S/V/C shorthand when applicable
	Display string `json:"display"`
}

// DMARCColumn stores DMARC policy from _dmarc.{apex} TXT.
type DMARCColumn struct {
	State           string  `json:"state"` // absent, present, error
	Exists          bool    `json:"exists"`
	Policy          string  `json:"policy,omitempty"`           // effective org: none, quarantine, reject
	SubdomainPolicy string  `json:"subdomain_policy,omitempty"` // effective sp after inherit
	RawP            string  `json:"raw_p,omitempty"`
	RawSP           string  `json:"raw_sp,omitempty"`
	Record          string  `json:"record,omitempty"` // first v=DMARC1 TXT value when present
	Display         string  `json:"display"`
	ScorePct        float64 `json:"score_pct,omitempty"` // 0-100 for UI ramp; absent=0, error=omit
}

// APNICSnapshot is merged from v6economy/{CC}.json latest row.
type APNICSnapshot struct {
	Copyright string  `json:"copyright,omitempty"`
	SourceURL string  `json:"source_url"`
	Date      string  `json:"date"` // measurement date YYYY-MM-DD
	Updated   string  `json:"updated,omitempty"`
	Preferred float64 `json:"preferred_raw,omitempty"`
	// No omitempty: 0% is valid data; omitting the field made clients treat it like “no APNIC”.
	PreferredPct float64   `json:"preferred_pc_raw"`
	Seen         float64   `json:"seen_raw,omitempty"`
	FetchedAt    time.Time `json:"fetched_at"`
}
