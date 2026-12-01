package bgphe

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// ASNPageInfo is route/name data scraped from bgp.he.net/AS{n}.
type ASNPageInfo struct {
	ASNNumber int
	Name      string
	RoutesV4  int
	RoutesV6  int
}

var (
	reAnnouncedV4 = regexp.MustCompile(`(?i)Prefixes\s+Announced\s*\(v4\)\s*:\s*([\d,]+)`)
	reAnnouncedV6 = regexp.MustCompile(`(?i)Prefixes\s+Announced\s*\(v6\)\s*:\s*([\d,]+)`)
)

// ParseASNPageHTML extracts announced prefix counts and a display name from an HE ASN page.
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
	}, nil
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
