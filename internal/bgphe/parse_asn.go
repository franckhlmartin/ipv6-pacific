package bgphe

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// ASNPageInfo is route/name/peer data scraped from bgp.he.net/AS{n}.
type ASNPageInfo struct {
	ASNNumber int
	Name      string
	RoutesV4  int
	RoutesV6  int
	// PeersV4 are ASN numbers from #table_peers4 (HE-visible IPv4 peers). May be empty.
	PeersV4 []int
	// PeersV6 are ASN numbers from #table_peers6 (HE-visible IPv6 peers). May be empty.
	PeersV6 []int
}

var (
	reAnnouncedV4 = regexp.MustCompile(`(?i)Prefixes\s+Announced\s*\(v4\)\s*:\s*([\d,]+)`)
	reAnnouncedV6 = regexp.MustCompile(`(?i)Prefixes\s+Announced\s*\(v6\)\s*:\s*([\d,]+)`)
)

// ParseASNPageHTML extracts announced prefix counts, display name, and IPv6 peer ASNs from an HE ASN page.
func ParseASNPageHTML(r io.Reader) (*ASNPageInfo, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	text := innerText(doc)
	v4, ok4 := matchInt(reAnnouncedV4, text)
	v6, ok6 := matchInt(reAnnouncedV6, text)
	if !ok4 || !ok6 {
		return nil, fmt.Errorf("bgphe: ASN page missing announced prefix counts")
	}
	return &ASNPageInfo{
		RoutesV4: v4,
		RoutesV6: v6,
		Name:     asnPageName(doc),
		PeersV4:  parsePeersTable(doc, "table_peers4"),
		PeersV6:  parsePeersTable(doc, "table_peers6"),
	}, nil
}

// parsePeersTable extracts peer ASN numbers from an HE peers table by element id.
// Missing table yields nil/empty (not an error). Only /AS{n} anchors are accepted.
func parsePeersTable(doc *html.Node, tableID string) []int {
	table := findElementByID(doc, tableID)
	if table == nil {
		return nil
	}
	seen := make(map[int]struct{})
	var out []int
	for _, a := range collectTag(table, "a") {
		href := ""
		for _, attr := range a.Attr {
			if attr.Key == "href" {
				href = strings.TrimSpace(attr.Val)
				break
			}
		}
		num := asnFromHEPath(href)
		if num <= 0 {
			_, num = parseASNCell(a)
		}
		if num <= 0 {
			continue
		}
		if _, ok := seen[num]; ok {
			continue
		}
		seen[num] = struct{}{}
		out = append(out, num)
	}
	return out
}

func asnFromHEPath(href string) int {
	href = strings.TrimSpace(href)
	if href == "" {
		return 0
	}
	// /AS4637 or AS4637
	href = strings.TrimPrefix(href, "https://bgp.he.net")
	href = strings.TrimPrefix(href, "http://bgp.he.net")
	parts := strings.Split(strings.Trim(href, "/"), "/")
	if len(parts) == 0 {
		return 0
	}
	return asnNumber(normalizeASN(parts[len(parts)-1]))
}

func findElementByID(n *html.Node, id string) *html.Node {
	if id == "" {
		return nil
	}
	var found *html.Node
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if found != nil || node == nil {
			return
		}
		if node.Type == html.ElementNode {
			for _, attr := range node.Attr {
				if attr.Key == "id" && attr.Val == id {
					found = node
					return
				}
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return found
}

func matchInt(re *regexp.Regexp, text string) (int, bool) {
	m := re.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0, false
	}
	raw := strings.ReplaceAll(m[1], ",", "")
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, false
	}
	return n, true
}

func asnPageName(doc *html.Node) string {
	for _, h1 := range collectTag(doc, "h1") {
		raw := strings.TrimSpace(innerText(h1))
		if raw == "" {
			continue
		}
		fields := strings.Fields(raw)
		if len(fields) >= 2 && asnNumber(normalizeASN(fields[0])) > 0 {
			return strings.Join(fields[1:], " ")
		}
		return raw
	}
	return ""
}
