package bgphe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

func TestParseASNPageHTML_fixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "asn_141695_fragment.html"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := ParseASNPageHTML(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if info.RoutesV4 != 2 || info.RoutesV6 != 0 {
		t.Fatalf("routes: v4=%d v6=%d", info.RoutesV4, info.RoutesV6)
	}
	if info.Name != "Pacific Community" {
		t.Fatalf("name: %q", info.Name)
	}
	if len(info.PeersV6) != 0 {
		t.Fatalf("expected no peers table, got %v", info.PeersV6)
	}
}

func TestParseASNPageHTML_peersV6(t *testing.T) {
	info, err := ParseASNPageHTML(strings.NewReader(mustRead(t, "asn_45349_peers_fragment.html")))
	if err != nil {
		t.Fatal(err)
	}
	if info.RoutesV4 != 103 || info.RoutesV6 != 1 {
		t.Fatalf("routes: v4=%d v6=%d", info.RoutesV4, info.RoutesV6)
	}
	if info.Name != "Telecom Fiji Ltd" {
		t.Fatalf("name: %q", info.Name)
	}
	want4 := []int{4637, 4638}
	if len(info.PeersV4) != len(want4) {
		t.Fatalf("peers4 len=%d want %d (%v)", len(info.PeersV4), len(want4), info.PeersV4)
	}
	for i, n := range want4 {
		if info.PeersV4[i] != n {
			t.Fatalf("peers4[%d]=%d want %d", i, info.PeersV4[i], n)
		}
	}
	want6 := []int{4637, 174, 6939, 4638}
	if len(info.PeersV6) != len(want6) {
		t.Fatalf("peers6 len=%d want %d (%v)", len(info.PeersV6), len(want6), info.PeersV6)
	}
	for i, n := range want6 {
		if info.PeersV6[i] != n {
			t.Fatalf("peers6[%d]=%d want %d (full %v)", i, info.PeersV6[i], n, info.PeersV6)
		}
	}
}

func TestRetainSourceBracket(t *testing.T) {
	got := retainSourceBracket("Pacific Community, Suva, Fiji (RIPE Atlas only)", "Pacific Community")
	if got != "Pacific Community (RIPE Atlas only)" {
		t.Fatalf("got %q", got)
	}
	got = retainSourceBracket("Starlink (APNIC Labs only)", "SPACEX-STARLINK")
	if got != "SPACEX-STARLINK (APNIC Labs only)" {
		t.Fatalf("got %q", got)
	}
}

func TestEnrichHERoutesFromASNPages_appliesFixtureViaStub(t *testing.T) {
	// Unit-level apply path without HTTP: mimic Enrich result on a NA row.
	he := &model.BGPHETable{
		Networks: []model.BGPHENetworkRow{
			{ASN: "AS141695", ASNNumber: 141695, Name: "x (RIPE Atlas only)", HERoutesNA: true},
		},
	}
	info, err := ParseASNPageHTML(strings.NewReader(mustRead(t, "asn_141695_fragment.html")))
	if err != nil {
		t.Fatal(err)
	}
	row := &he.Networks[0]
	row.RoutesV4 = info.RoutesV4
	row.RoutesV6 = info.RoutesV6
	row.HERoutesNA = false
	row.HERoutesGlobal = true
	row.Name = retainSourceBracket(row.Name, info.Name)
	if row.HERoutesNA || !row.HERoutesGlobal || row.RoutesV4 != 2 || row.Name != "Pacific Community (RIPE Atlas only)" {
		t.Fatalf("enriched: %+v", row)
	}
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
