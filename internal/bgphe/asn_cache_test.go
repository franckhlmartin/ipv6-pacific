package bgphe

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestASNCache_saveLoadFresh(t *testing.T) {
	dir := t.TempDir()
	rec := &ASNCacheRecord{
		SchemaVersion: ASNCacheSchemaVersion,
		ASNNumber:     45349,
		Name:          "Telecom Fiji Ltd",
		RoutesV4:      103,
		RoutesV6:      1,
		PeersV4:       []int{4637, 4638},
		PeersV6:       []int{4637, 174, 4638},
		SourceURL:     "https://bgp.he.net/AS45349",
		FetchedAt:     time.Now().UTC(),
	}
	if err := SaveASNCache(dir, rec); err != nil {
		t.Fatal(err)
	}
	got, err := LoadASNCache(dir, 45349)
	if err != nil || got == nil {
		t.Fatalf("load: %v %#v", err, got)
	}
	if got.RoutesV6 != 1 || len(got.PeersV6) != 3 || got.PeersV6[2] != 4638 {
		t.Fatalf("got %+v", got)
	}
	if !cacheFresh(got, time.Hour, time.Now().UTC()) {
		t.Fatal("expected fresh")
	}
	if cacheFresh(got, time.Nanosecond, time.Now().UTC().Add(time.Second)) {
		t.Fatal("expected stale")
	}
}

func TestASNCache_rejectsBadPeer(t *testing.T) {
	dir := t.TempDir()
	path := asnCachePath(dir, 1)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := map[string]any{
		"schema_version": ASNCacheSchemaVersion,
		"asn_number":     1,
		"peers_v6":       []int{2, -1},
		"fetched_at":     time.Now().UTC(),
	}
	raw, _ := json.Marshal(bad)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadASNCache(dir, 1); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestEnsureASNCache_hitSkipBudget(t *testing.T) {
	dir := t.TempDir()
	rec := &ASNCacheRecord{
		SchemaVersion: ASNCacheSchemaVersion,
		ASNNumber:     99,
		PeersV6:       []int{},
		FetchedAt:     time.Now().UTC(),
		SourceURL:     "https://bgp.he.net/AS99",
	}
	if err := SaveASNCache(dir, rec); err != nil {
		t.Fatal(err)
	}
	var stats CacheStats
	got, err := EnsureASNCache(context.Background(), 99, nil, CacheOptions{Dir: dir, TTL: time.Hour, SkipFetch: true}, &stats)
	if err != nil || got == nil || stats.Hits != 1 {
		t.Fatalf("hit: err=%v got=%v stats=%+v", err, got, stats)
	}

	stats = CacheStats{Fetches: 40}
	_, err = EnsureASNCache(context.Background(), 100, nil, CacheOptions{
		Dir: dir, TTL: time.Hour, MaxFetches: 40, Pause: 0,
	}, &stats)
	if err == nil || stats.BudgetStops != 1 {
		t.Fatalf("budget: err=%v stats=%+v", err, stats)
	}

	_, err = EnsureASNCache(context.Background(), 101, nil, CacheOptions{Dir: dir, TTL: time.Hour, SkipFetch: true}, &CacheStats{})
	if err == nil {
		t.Fatal("expected miss error when skip fetch")
	}
}
