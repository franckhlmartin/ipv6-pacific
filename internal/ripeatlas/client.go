package ripeatlas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

const (
	allowedHost   = "atlas.ripe.net"
	starlinkASN   = 14593
	pageSize      = 500
	maxBodyBytes  = 5 << 20
	userAgent     = "pacific-ipv6-monitor/0.5 (+https://github.com/franckhlmartin/ipv6-pacific)"
	BecomeHostURL = "https://atlas.ripe.net/docs/getting-started/become-a-host/"
)

// Selected tag slugs we keep in public JSON (privacy-safe advocacy signals).
var keptTagSlugs = map[string]struct{}{
	"system-ipv4-capable": {},
	"system-ipv4-works":   {},
	"system-ipv6-capable": {},
	"system-ipv6-works":   {},
	"satellite":           {},
}

// Client fetches RIPE Atlas probes with hostname allowlisting and optional rate pacing.
type Client struct {
	HTTP        *http.Client
	MinInterval time.Duration
	lastReq     time.Time
}

// NewClient builds a client. MinInterval <= 0 disables pacing.
func NewClient(hc *http.Client, minInterval time.Duration) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{HTTP: hc, MinInterval: minInterval}
}

func (c *Client) wait(ctx context.Context) error {
	if c.MinInterval <= 0 {
		return nil
	}
	since := time.Since(c.lastReq)
	if since < c.MinInterval {
		d := c.MinInterval - since
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	c.lastReq = time.Now()
	return nil
}

func allowlistedURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "https" || parsed.Hostname() != allowedHost {
		return nil, errors.New("ripeatlas: host not allowlisted")
	}
	return parsed, nil
}

func (c *Client) getJSON(ctx context.Context, rawURL string) ([]byte, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	parsed, err := allowlistedURL(rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("ripeatlas: http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ripeatlas: http %d", resp.StatusCode)
	}
	return body, nil
}

type listResponse struct {
	Count    int               `json:"count"`
	Next     *string           `json:"next"`
	Previous *string           `json:"previous"`
	Results  []json.RawMessage `json:"results"`
}

const maxDescriptionLen = 120

type apiProbe struct {
	ID          int     `json:"id"`
	IsAnchor    bool    `json:"is_anchor"`
	Description *string `json:"description"`
	ASNv4       *int    `json:"asn_v4"`
	ASNv6       *int    `json:"asn_v6"`
	Status      struct {
		Name  string  `json:"name"`
		Since *string `json:"since"` // RFC3339 or null
	} `json:"status"`
	Tags []struct {
		Slug string `json:"slug"`
	} `json:"tags"`
}

// FetchCountry pulls all probes for an ISO2 country code and returns a privacy-safe snapshot.
func (c *Client) FetchCountry(ctx context.Context, iso2 string) (*model.RipeAtlasSnapshot, error) {
	iso2 = strings.ToUpper(strings.TrimSpace(iso2))
	if len(iso2) != 2 {
		return nil, fmt.Errorf("ripeatlas: invalid iso2: %q", iso2)
	}
	first := fmt.Sprintf("https://%s/api/v2/probes/?country_code=%s&page_size=%d&format=json",
		allowedHost, url.QueryEscape(iso2), pageSize)
	sourceURL := first

	var probes []model.RipeAtlasProbe
	nextURL := first
	for nextURL != "" {
		body, err := c.getJSON(ctx, nextURL)
		if err != nil {
			return nil, err
		}
		var page listResponse
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, err
		}
		for _, raw := range page.Results {
			p, err := summarizeProbe(raw)
			if err != nil {
				continue
			}
			probes = append(probes, p)
		}
		if page.Next == nil || strings.TrimSpace(*page.Next) == "" {
			break
		}
		// Re-allowlist every pagination URL (do not trust next blindly).
		if _, err := allowlistedURL(*page.Next); err != nil {
			return nil, err
		}
		nextURL = *page.Next
	}

	snap := Aggregate(sourceURL, probes)
	return snap, nil
}

func summarizeProbe(raw json.RawMessage) (model.RipeAtlasProbe, error) {
	var ap apiProbe
	if err := json.Unmarshal(raw, &ap); err != nil {
		return model.RipeAtlasProbe{}, err
	}
	if ap.ID <= 0 {
		return model.RipeAtlasProbe{}, errors.New("ripeatlas: missing probe id")
	}
	out := model.RipeAtlasProbe{
		ID:       ap.ID,
		Status:   strings.TrimSpace(ap.Status.Name),
		IsAnchor: ap.IsAnchor,
	}
	if ap.Description != nil {
		out.Description = truncateDescription(strings.TrimSpace(*ap.Description))
	}
	if ap.Status.Since != nil && strings.TrimSpace(*ap.Status.Since) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(*ap.Status.Since)); err == nil {
			u := ts.UTC()
			out.StatusSince = &u
		}
	}
	if ap.ASNv4 != nil && *ap.ASNv4 > 0 {
		out.ASNv4 = *ap.ASNv4
	}
	if ap.ASNv6 != nil && *ap.ASNv6 > 0 {
		out.ASNv6 = *ap.ASNv6
	}
	for _, t := range ap.Tags {
		slug := strings.TrimSpace(t.Slug)
		if _, ok := keptTagSlugs[slug]; ok {
			out.Tags = append(out.Tags, slug)
		}
	}
	return out, nil
}

// StatusEmoji returns a short status marker for UI (after the probe id).
// Known Atlas names include Connected, Disconnected, Abandoned, Never Connected, Written Off.
func StatusEmoji(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "connected":
		return "🟢"
	case "disconnected":
		return "🟠"
	case "abandoned":
		return "⚫"
	case "written off":
		return "⬛"
	case "never connected":
		return "⚪"
	default:
		return "❔"
	}
}

// StatusTitle is accessible hover text for the status marker.
func StatusTitle(p model.RipeAtlasProbe) string {
	base := strings.TrimSpace(p.Status)
	if base == "" {
		base = "Unknown status"
	}
	switch strings.ToLower(base) {
	case "connected":
		base = "Connected (online, available for measurements)"
	case "disconnected":
		base = "Disconnected (was online, currently offline)"
	case "abandoned":
		base = "Abandoned (offline for several months)"
	case "written off":
		base = "Written off (retired / permanently removed from service)"
	case "never connected":
		base = "Never connected to the Atlas network"
	}
	if p.StatusSince != nil && !p.StatusSince.IsZero() {
		return fmt.Sprintf("%s · since %s UTC", base, p.StatusSince.Format("2006-01-02"))
	}
	return base
}

// Aggregate builds census counters from a privacy-safe probe list.
func Aggregate(sourceURL string, probes []model.RipeAtlasProbe) *model.RipeAtlasSnapshot {
	snap := &model.RipeAtlasSnapshot{
		SourceURL: sourceURL,
		FetchedAt: time.Now().UTC(),
		Total:     len(probes),
		Probes:    probes,
	}
	for _, p := range probes {
		if strings.EqualFold(p.Status, "Connected") {
			snap.Connected++
		}
		if p.IsAnchor {
			snap.Anchors++
		}
		hasIPv4Capable := false
		hasIPv4Works := false
		hasIPv6Capable := false
		hasIPv6Works := false
		hasSatellite := false
		for _, slug := range p.Tags {
			switch slug {
			case "system-ipv4-capable":
				hasIPv4Capable = true
			case "system-ipv4-works":
				hasIPv4Works = true
			case "system-ipv6-capable":
				hasIPv6Capable = true
			case "system-ipv6-works":
				hasIPv6Works = true
			case "satellite":
				hasSatellite = true
			}
		}
		if hasIPv4Capable {
			snap.IPv4Capable++
		}
		if hasIPv4Works {
			snap.IPv4Works++
		}
		if hasIPv6Capable {
			snap.IPv6Capable++
		}
		if hasIPv6Works {
			snap.IPv6Works++
		}
		if hasSatellite {
			snap.SatelliteTagged++
		}
		if (p.ASNv4 == starlinkASN || p.ASNv6 == starlinkASN) && strings.EqualFold(p.Status, "Connected") {
			snap.StarlinkConnected++
		}
	}
	return snap
}

// ProbeURL returns the public RIPE Atlas probe detail page.
func ProbeURL(id int) string {
	return fmt.Sprintf("https://%s/probes/%d/", allowedHost, id)
}

// ProbesForASN returns probes whose asn_v4 or asn_v6 matches asn.
func ProbesForASN(snap *model.RipeAtlasSnapshot, asn int) []model.RipeAtlasProbe {
	if snap == nil || asn <= 0 {
		return nil
	}
	var out []model.RipeAtlasProbe
	for _, p := range snap.Probes {
		if p.ASNv4 == asn || p.ASNv6 == asn {
			out = append(out, p)
		}
	}
	return out
}

// AnyIPv6Works reports whether any probe has the system-ipv6-works tag.
func AnyIPv6Works(probes []model.RipeAtlasProbe) bool {
	for _, p := range probes {
		if probeHasTag(p, "system-ipv6-works") {
			return true
		}
	}
	return false
}

func probeHasTag(p model.RipeAtlasProbe, slug string) bool {
	for _, t := range p.Tags {
		if t == slug {
			return true
		}
	}
	return false
}

// ProbeStackLabel is a short dual-stack hint: v4+v6, v4, v6, or — .
// Prefers Atlas system-*-works tags; falls back to ASN presence when tags are absent.
func ProbeStackLabel(p model.RipeAtlasProbe) string {
	v4w := probeHasTag(p, "system-ipv4-works")
	v6w := probeHasTag(p, "system-ipv6-works")
	if v4w && v6w {
		return "v4+v6"
	}
	if v4w {
		return "v4"
	}
	if v6w {
		return "v6"
	}
	// No works tags (older snapshot or never assessed): infer from ASN / capable tags.
	v4 := probeHasTag(p, "system-ipv4-capable") || p.ASNv4 > 0
	v6 := probeHasTag(p, "system-ipv6-capable") || p.ASNv6 > 0
	if v4 && v6 {
		return "v4+v6?"
	}
	if v4 {
		return "v4?"
	}
	if v6 {
		return "v6?"
	}
	return "—"
}

// ProbeStackTitle explains ProbeStackLabel for tooltips.
func ProbeStackTitle(p model.RipeAtlasProbe) string {
	v4w := probeHasTag(p, "system-ipv4-works")
	v6w := probeHasTag(p, "system-ipv6-works")
	if v4w || v6w {
		parts := make([]string, 0, 2)
		if v4w {
			parts = append(parts, "IPv4 works")
		} else if probeHasTag(p, "system-ipv4-capable") || p.ASNv4 > 0 {
			parts = append(parts, "IPv4 present (not tagged working)")
		} else {
			parts = append(parts, "no IPv4 works tag")
		}
		if v6w {
			parts = append(parts, "IPv6 works")
		} else if probeHasTag(p, "system-ipv6-capable") || p.ASNv6 > 0 {
			parts = append(parts, "IPv6 present (not tagged working)")
		} else {
			parts = append(parts, "no IPv6 works tag")
		}
		return strings.Join(parts, "; ") + " (RIPE Atlas system tags)"
	}
	v4 := probeHasTag(p, "system-ipv4-capable") || p.ASNv4 > 0
	v6 := probeHasTag(p, "system-ipv6-capable") || p.ASNv6 > 0
	if !v4 && !v6 {
		return "No IPv4/IPv6 capability signal from Atlas tags or ASN"
	}
	parts := make([]string, 0, 2)
	if v4 {
		if p.ASNv4 > 0 {
			parts = append(parts, fmt.Sprintf("IPv4 ASN AS%d", p.ASNv4))
		} else {
			parts = append(parts, "IPv4 capable tag")
		}
	}
	if v6 {
		if p.ASNv6 > 0 {
			parts = append(parts, fmt.Sprintf("IPv6 ASN AS%d", p.ASNv6))
		} else {
			parts = append(parts, "IPv6 capable tag")
		}
	}
	return strings.Join(parts, "; ") + " (no system-*-works tags yet — re-collect Atlas for works assessment)"
}

// truncateDescription keeps public Atlas labels short for JSON/UI.
func truncateDescription(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxDescriptionLen {
		return s
	}
	return string(runes[:maxDescriptionLen-1]) + "…"
}

// MergeIntoBGP writes NetworksWithAtlasASNs back onto he (or creates a table).
// Call before RPKI enrichment so Atlas-only ASNs get the same RIPEstat treatment.
func MergeIntoBGP(he *model.BGPHETable, snap *model.RipeAtlasSnapshot) *model.BGPHETable {
	nets := NetworksWithAtlasASNs(he, snap)
	if len(nets) == 0 {
		return he
	}
	if he == nil {
		return &model.BGPHETable{
			FetchedAt: time.Now().UTC(),
			Networks:  nets,
		}
	}
	he.Networks = nets
	return he
}

// NetworksWithAtlasASNs returns HE/APNIC BGP rows plus synthetic rows for ASNs
// seen only on Atlas probes (so those probes appear in the Atlas column).
// Synthetic rows use HERoutesNA and a name ending in " (RIPE Atlas only)".
func NetworksWithAtlasASNs(he *model.BGPHETable, snap *model.RipeAtlasSnapshot) []model.BGPHENetworkRow {
	var out []model.BGPHENetworkRow
	known := map[int]struct{}{}
	if he != nil {
		for _, row := range he.Networks {
			out = append(out, row)
			if row.ASNNumber > 0 {
				known[row.ASNNumber] = struct{}{}
			}
		}
	}
	if snap == nil {
		return out
	}
	// First non-empty description per ASN for synthetic row names.
	nameByASN := map[int]string{}
	var order []int
	addASN := func(asn int, desc string) {
		if asn <= 0 {
			return
		}
		if _, ok := known[asn]; ok {
			return
		}
		if _, seen := nameByASN[asn]; !seen {
			order = append(order, asn)
			nameByASN[asn] = ""
		}
		if nameByASN[asn] == "" && desc != "" {
			nameByASN[asn] = desc
		}
	}
	for _, p := range snap.Probes {
		addASN(p.ASNv4, p.Description)
		addASN(p.ASNv6, p.Description)
	}
	for _, asn := range order {
		name := nameByASN[asn]
		if name == "" {
			name = "RIPE Atlas only"
		} else {
			name = name + " (RIPE Atlas only)"
		}
		out = append(out, model.BGPHENetworkRow{
			ASN:        fmt.Sprintf("AS%d", asn),
			ASNNumber:  asn,
			Name:       name,
			HERoutesNA: true,
		})
		known[asn] = struct{}{}
	}
	return out
}

// OrphanProbes returns probes with no usable ASN (cannot join the BGP table).
// Prefer NetworksWithAtlasASNs so probes that have an ASN appear on a table row.
func OrphanProbes(snap *model.RipeAtlasSnapshot, he *model.BGPHETable) []model.RipeAtlasProbe {
	_ = he // networks are augmented separately; orphans are ASN-less only
	return ProbesWithoutASN(snap)
}

// ProbesWithoutASN returns probes that have neither asn_v4 nor asn_v6.
func ProbesWithoutASN(snap *model.RipeAtlasSnapshot) []model.RipeAtlasProbe {
	if snap == nil || len(snap.Probes) == 0 {
		return nil
	}
	var out []model.RipeAtlasProbe
	for _, p := range snap.Probes {
		if p.ASNv4 <= 0 && p.ASNv6 <= 0 {
			out = append(out, p)
		}
	}
	return out
}

// IndexSummary builds the compact home-table fields.
func IndexSummary(snap *model.RipeAtlasSnapshot) *model.RipeAtlasIndexSummary {
	if snap == nil {
		return nil
	}
	return &model.RipeAtlasIndexSummary{
		Connected: snap.Connected,
		Total:     snap.Total,
		IPv4Works: snap.IPv4Works,
		IPv6Works: snap.IPv6Works,
		FetchedAt: snap.FetchedAt,
	}
}
