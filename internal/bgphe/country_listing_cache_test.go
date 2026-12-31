package bgphe

import (
	"testing"
	"time"
)

func TestCountryListingCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	rec := &CountryListingCacheRecord{
		SchemaVersion: CountryListingCacheSchemaVersion,
		ISO2:          "AU",
		Networks: []CountryListingASN{
			{ASNNumber: 4637, Name: "Telstra", RoutesV4: 10, RoutesV6: 2},
		},
		FetchedAt: time.Now().UTC(),
		SourceURL: "https://bgp.he.net/country/AU",
	}
	if err := SaveCountryListingCache(dir, rec); err != nil {
		t.Fatal(err)
	}
	got, err := LoadCountryListingCache(dir, "au")
	if err != nil || got == nil {
		t.Fatalf("load: %v %+v", err, got)
	}
	if got.ISO2 != "AU" || len(got.Networks) != 1 || got.Networks[0].ASNNumber != 4637 {
		t.Fatalf("got %+v", got)
	}
	rows := NetworksFromListing(got)
	if len(rows) != 1 || rows[0].RoutesV6 != 2 {
		t.Fatalf("rows %+v", rows)
	}
}
