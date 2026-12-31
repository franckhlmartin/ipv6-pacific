package bgphe

import (
	"testing"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

func TestRowClass(t *testing.T) {
	tests := []struct {
		name string
		row  model.BGPHENetworkRow
		want string
	}{
		{"v6 peers", model.BGPHENetworkRow{RoutesV6: 0, PeersV6: 3, HEPeersKnown: true}, "bgphe-row--v6"},
		{"v6 routes but no v6 peers", model.BGPHENetworkRow{RoutesV6: 1, PeersV4: 1, PeersV6: 0, HEPeersKnown: true}, "bgphe-row--pref-none"},
		{"v6 peers even with pref", model.BGPHENetworkRow{PeersV6: 1, HEPeersKnown: true, IPv6PreferredPct: 0.38}, "bgphe-row--v6"},
		{"unknown peers HE row", model.BGPHENetworkRow{RoutesV6: 4}, "bgphe-row--pref-none"},
		{"apnic only pref", model.BGPHENetworkRow{HERoutesNA: true, IPv6PreferredPct: 88.89}, "bgphe-row--pref-ok"},
		{"apnic only no pref", model.BGPHENetworkRow{HERoutesNA: true, IPv6PreferredPct: 0}, "bgphe-row--pref-none"},
		{"apnic only with v6 peers", model.BGPHENetworkRow{HERoutesNA: true, HERoutesGlobal: true, PeersV6: 12, HEPeersKnown: true, IPv6PreferredPct: 0}, "bgphe-row--v6"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := RowClass(tc.row); got != tc.want {
				t.Fatalf("RowClass() = %q, want %q", got, tc.want)
			}
		})
	}
}
