package bgphe

import (
	"fmt"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

// RowClass returns the CSS class for hybrid BGP/APNIC row coloring.
// Known HE peer counts: green when IPv6 BGP peers are observed, red otherwise.
// APNIC-only rows without peer counts: green/red from ipv6preferred.
func RowClass(row model.BGPHENetworkRow) string {
	if row.HEPeersKnown {
		if row.PeersV6 > 0 {
			return "bgphe-row--v6"
		}
		return "bgphe-row--pref-none"
	}
	if row.HERoutesNA {
		if row.IPv6PreferredPct > 0 {
			return "bgphe-row--pref-ok"
		}
		return "bgphe-row--pref-none"
	}
	return "bgphe-row--pref-none"
}

// RowAriaLabel describes the row for screen readers.
func RowAriaLabel(row model.BGPHENetworkRow) string {
	if row.HEPeersKnown {
		if row.PeersV6 > 0 {
			return fmt.Sprintf("%s, %d IPv6 BGP peers observed by Hurricane Electric", row.ASN, row.PeersV6)
		}
		if row.IPv6PreferredPct > 0 {
			return fmt.Sprintf("%s, no IPv6 BGP peers observed; APNIC IPv6 preferred %.2f%%", row.ASN, row.IPv6PreferredPct)
		}
		return row.ASN + ", no IPv6 BGP peers observed by Hurricane Electric"
	}
	if row.HERoutesNA {
		if row.IPv6PreferredPct > 0 {
			return fmt.Sprintf("%s, not on Hurricane Electric; IPv6 preferred %.2f%%", row.ASN, row.IPv6PreferredPct)
		}
		return row.ASN + ", not listed on Hurricane Electric; may not be connected to other ASNs in this economy"
	}
	return row.ASN + ", IPv6 BGP peer count unavailable"
}
