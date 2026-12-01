package bgphe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/model"
)

// FetchASNNetwork downloads https://bgp.he.net/AS{n} and returns announced prefix counts.
func FetchASNNetwork(ctx context.Context, asnNumber int, client *http.Client) (*ASNPageInfo, error) {
	if asnNumber <= 0 {
		return nil, fmt.Errorf("bgphe: invalid ASN %d", asnNumber)
	}
	if client == nil {
		client = http.DefaultClient
	}
	rawURL := fmt.Sprintf("https://bgp.he.net/AS%d", asnNumber)
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "https" || parsed.Hostname() != allowedHost || parsed.Path != "/AS"+strconv.Itoa(asnNumber) {
		return nil, errors.New("bgphe: asn url not allowlisted")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bgphe: AS%d http %d", asnNumber, resp.StatusCode)
	}

	info, err := ParseASNPageHTML(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	info.ASNNumber = asnNumber
	return info, nil
}

// EnrichHERoutesFromASNPages fills RoutesV4/V6 for rows with HERoutesNA by scraping
// each ASN's HE detail page (global announced prefixes). Source brackets in Name are kept.
// pause spaces requests; use 0 for tests.
func EnrichHERoutesFromASNPages(ctx context.Context, he *model.BGPHETable, client *http.Client, pause time.Duration) (filled int, errs []error) {
	if he == nil {
		return 0, nil
	}
	for i := range he.Networks {
		row := &he.Networks[i]
		if !row.HERoutesNA || row.ASNNumber <= 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			return filled, errs
		}
		info, err := FetchASNNetwork(ctx, row.ASNNumber, client)
		if err != nil {
			errs = append(errs, fmt.Errorf("AS%d: %w", row.ASNNumber, err))
			if pause > 0 {
				select {
				case <-ctx.Done():
					errs = append(errs, ctx.Err())
					return filled, errs
				case <-time.After(pause):
				}
			}
			continue
		}
		row.RoutesV4 = info.RoutesV4
		row.RoutesV6 = info.RoutesV6
		row.HERoutesNA = false
		row.HERoutesGlobal = true
		if info.Name != "" {
			row.Name = retainSourceBracket(row.Name, info.Name)
		}
		filled++
		if pause > 0 {
			select {
			case <-ctx.Done():
				errs = append(errs, ctx.Err())
				return filled, errs
			case <-time.After(pause):
			}
		}
	}
	return filled, errs
}

// retainSourceBracket keeps an existing " (… only)" suffix while replacing the base name.
func retainSourceBracket(oldName, newBase string) string {
	newBase = strings.TrimSpace(newBase)
	oldName = strings.TrimSpace(oldName)
	if newBase == "" {
		return oldName
	}
	for _, reason := range []string{"RIPE Atlas only", "APNIC Labs only"} {
		tag := " (" + reason + ")"
		if strings.HasSuffix(oldName, tag) {
			return withSourceBracket(newBase, reason)
		}
	}
	return newBase
}
