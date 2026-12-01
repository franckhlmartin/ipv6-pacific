package ripeatlas

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

func TestAllowlistedURL(t *testing.T) {
	if _, err := allowlistedURL("https://evil.example/api/v2/probes/"); err == nil {
		t.Fatal("expected reject")
	}
	if _, err := allowlistedURL("http://atlas.ripe.net/api/v2/probes/"); err == nil {
		t.Fatal("expected reject http")
	}
	if _, err := allowlistedURL("https://atlas.ripe.net/api/v2/probes/?page=2"); err != nil {
		t.Fatal(err)
	}
}

func TestSummarizeProbe_stripsAddresses(t *testing.T) {
	raw := json.RawMessage(`{
		"id": 60575,
		"address_v4": "202.0.156.21",
		"address_v6": "2001:db8::1",
		"asn_v4": 141695,
		"asn_v6": null,
		"description": "Secret lab, Suva",
		"geometry": {"type":"Point","coordinates":[178.46,-18.12]},
		"is_anchor": false,
		"status": {"id":1,"name":"Connected","since":"2026-11-30T12:55:32Z"},
		"tags": [
			{"name":"ISP","slug":"isp"},
			{"name":"system: IPv6 Works","slug":"system-ipv6-works"},
			{"name":"system: IPv6 Capable","slug":"system-ipv6-capable"}
		]
	}`)
	p, err := summarizeProbe(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != 60575 || p.Status != "Connected" || p.ASNv4 != 141695 || p.ASNv6 != 0 {
		t.Fatalf("probe: %+v", p)
	}
	if p.Description != "Secret lab, Suva" {
		t.Fatalf("description: %q", p.Description)
	}
	if p.StatusSince == nil || p.StatusSince.Year() != 2026 {
		t.Fatalf("status_since: %v", p.StatusSince)
	}
	if len(p.Tags) != 2 {
		t.Fatalf("tags: %v", p.Tags)
	}
	b, _ := json.Marshal(p)
	s := string(b)
	for _, leak := range []string{"202.0.156", "2001:db8", "178.46"} {
		if strings.Contains(s, leak) {
			t.Fatalf("leaked %q in %s", leak, s)
		}
	}
}

func TestAggregate_emptyAndTags(t *testing.T) {
	snap := Aggregate("https://atlas.ripe.net/api/v2/probes/?country_code=XX", nil)
	if snap.Total != 0 || snap.Connected != 0 {
		t.Fatalf("empty: %+v", snap)
	}
	probes := []model.RipeAtlasProbe{
		{ID: 1, Status: "Connected", ASNv4: starlinkASN, Tags: []string{"system-ipv6-capable", "system-ipv6-works", "satellite"}},
		{ID: 2, Status: "Disconnected", ASNv4: 1, Tags: []string{"system-ipv6-capable"}},
	}
	snap = Aggregate("https://atlas.ripe.net/api/v2/probes/?country_code=FJ", probes)
	if snap.Total != 2 || snap.Connected != 1 || snap.IPv6Capable != 2 || snap.IPv6Works != 1 {
		t.Fatalf("agg: %+v", snap)
	}
	if snap.StarlinkConnected != 1 || snap.SatelliteTagged != 1 {
		t.Fatalf("starlink/sat: %+v", snap)
	}
}

func TestFetchCountry_invalidISO(t *testing.T) {
	c := NewClient(http.DefaultClient, 0)
	_, err := c.FetchCountry(context.Background(), "X")
	if err == nil {
		t.Fatal("expected invalid iso")
	}
}

func TestFetchCountry_paginationAndEmpty(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		switch hits {
		case 1:
			next := "https://" + allowedHost + "/api/v2/probes/?country_code=FJ&page=2&page_size=500&format=json"
			_ = json.NewEncoder(w).Encode(map[string]any{
				"count": 2,
				"next":  next,
				"results": []map[string]any{
					{
						"id": 1, "asn_v4": 10, "asn_v6": nil, "is_anchor": false,
						"status":     map[string]any{"name": "Connected"},
						"tags":       []map[string]string{{"slug": "system-ipv6-works"}},
						"address_v4": "1.2.3.4", "description": "nope",
					},
				},
			})
		case 2:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"count": 2,
				"next":  nil,
				"results": []map[string]any{
					{
						"id": 2, "asn_v4": nil, "asn_v6": nil, "is_anchor": true,
						"status": map[string]any{"name": "Disconnected"},
						"tags":   []any{},
					},
				},
			})
		default:
			http.Error(w, "too many", 500)
		}
	}))
	defer srv.Close()

	c := NewClient(&http.Client{Transport: rewriteAtlas{target: srv.URL}}, 0)
	snap, err := c.FetchCountry(context.Background(), "FJ")
	if err != nil {
		t.Fatal(err)
	}
	if hits != 2 {
		t.Fatalf("hits=%d", hits)
	}
	if snap.Total != 2 || snap.Connected != 1 || snap.Anchors != 1 || snap.IPv6Works != 1 {
		t.Fatalf("snap: %+v", snap)
	}
	b, _ := json.Marshal(snap)
	if strings.Contains(string(b), "1.2.3.4") {
		t.Fatalf("leaked address: %s", b)
	}
	if snap.Probes[0].Description != "nope" {
		t.Fatalf("expected description kept, got %q", snap.Probes[0].Description)
	}
}

func TestFetchCountry_rejectsEvilNext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		evil := "https://evil.example/page2"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"count":   1,
			"next":    evil,
			"results": []map[string]any{{"id": 1, "status": map[string]any{"name": "Connected"}, "tags": []any{}}},
		})
	}))
	defer srv.Close()

	c := NewClient(&http.Client{Transport: rewriteAtlas{target: srv.URL}}, 0)
	_, err := c.FetchCountry(context.Background(), "FJ")
	if err == nil || !strings.Contains(err.Error(), "allowlisted") {
		t.Fatalf("expected allowlist error, got %v", err)
	}
}

func TestFetchCountry_emptyCountry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"count": 0, "next": nil, "results": []any{}})
	}))
	defer srv.Close()

	c := NewClient(&http.Client{Transport: rewriteAtlas{target: srv.URL}}, 0)
	snap, err := c.FetchCountry(context.Background(), "TV")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Total != 0 || len(snap.Probes) != 0 {
		t.Fatalf("%+v", snap)
	}
}

func TestProbesForASNAndOrphans(t *testing.T) {
	snap := &model.RipeAtlasSnapshot{
		Probes: []model.RipeAtlasProbe{
			{ID: 1, ASNv4: 10, Status: "Connected", Tags: []string{"system-ipv6-works"}},
			{ID: 2, ASNv6: 20, Status: "Connected"},
			{ID: 3, ASNv4: 99, Status: "Connected", Description: "Lab"},
			{ID: 4, Status: "Never Connected", Description: "No ASN yet"},
		},
	}
	got := ProbesForASN(snap, 10)
	if len(got) != 1 || got[0].ID != 1 || !AnyIPv6Works(got) {
		t.Fatalf("for asn: %+v", got)
	}
	he := &model.BGPHETable{Networks: []model.BGPHENetworkRow{{ASNNumber: 10}, {ASNNumber: 20}}}
	nets := NetworksWithAtlasASNs(he, snap)
	if len(nets) != 3 || nets[2].ASNNumber != 99 || !nets[2].HERoutesNA {
		t.Fatalf("augmented: %+v", nets)
	}
	if !strings.Contains(nets[2].Name, "Lab") || !strings.Contains(nets[2].Name, "RIPE Atlas only") {
		t.Fatalf("name: %q", nets[2].Name)
	}
	merged := MergeIntoBGP(he, snap)
	if merged == nil || len(merged.Networks) != 3 {
		t.Fatalf("MergeIntoBGP: %+v", merged)
	}
	orphans := ProbesWithoutASN(snap)
	if len(orphans) != 1 || orphans[0].ID != 4 {
		t.Fatalf("orphans: %+v", orphans)
	}
}

func TestProbeURL(t *testing.T) {
	if ProbeURL(60575) != "https://atlas.ripe.net/probes/60575/" {
		t.Fatal(ProbeURL(60575))
	}
}

func TestProbeStackLabel(t *testing.T) {
	both := model.RipeAtlasProbe{Tags: []string{"system-ipv4-works", "system-ipv6-works"}}
	if ProbeStackLabel(both) != "v4+v6" {
		t.Fatal(ProbeStackLabel(both))
	}
	v4only := model.RipeAtlasProbe{Tags: []string{"system-ipv4-works"}}
	if ProbeStackLabel(v4only) != "v4" {
		t.Fatal(ProbeStackLabel(v4only))
	}
	fallback := model.RipeAtlasProbe{ASNv4: 1, ASNv6: 2}
	if ProbeStackLabel(fallback) != "v4+v6?" {
		t.Fatal(ProbeStackLabel(fallback))
	}
}

func TestStatusEmojiAndTitle(t *testing.T) {
	if StatusEmoji("Connected") != "🟢" || StatusEmoji("Disconnected") != "🟠" {
		t.Fatal(StatusEmoji("Connected"), StatusEmoji("Disconnected"))
	}
	if StatusEmoji("Abandoned") != "⚫" || StatusEmoji("Never Connected") != "⚪" {
		t.Fatal(StatusEmoji("Abandoned"), StatusEmoji("Never Connected"))
	}
	if StatusEmoji("Written Off") != "⬛" {
		t.Fatal(StatusEmoji("Written Off"))
	}
	since := mustTime("2016-11-03T21:57:58Z")
	p := model.RipeAtlasProbe{Status: "Abandoned", StatusSince: &since}
	title := StatusTitle(p)
	if !strings.Contains(title, "Abandoned") || !strings.Contains(title, "2016-11-03") {
		t.Fatal(title)
	}
}

func mustTime(s string) time.Time {
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return ts.UTC()
}

// rewriteAtlas sends requests for atlas.ripe.net to the httptest target URL.
type rewriteAtlas struct {
	target string
}

func (r rewriteAtlas) RoundTrip(req *http.Request) (*http.Response, error) {
	u, err := url.Parse(r.target)
	if err != nil {
		return nil, err
	}
	req2 := req.Clone(req.Context())
	req2.URL.Scheme = u.Scheme
	req2.URL.Host = u.Host
	req2.Host = u.Host
	resp, err := http.DefaultTransport.RoundTrip(req2)
	if err != nil {
		return nil, err
	}
	// Drain unused bodies in tests is fine; ensure Close is called by caller.
	_ = io.NopCloser
	return resp, nil
}
