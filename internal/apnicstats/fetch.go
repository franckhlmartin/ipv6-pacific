// Package apnicstats fetches and parses APNIC Labs per-ASN IPv6 stats from stats.labs.apnic.net/ipv6/{ISO2}.
package apnicstats

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const allowedHost = "stats.labs.apnic.net"

// APNIC intermittently serves a fixed-size shell HTML (~1.6KiB) without drawTable().
// Trying bare + ?c= and retrying after a short pause usually gets the full page.
const fetchAttempts = 3

var browserUA = "Mozilla/5.0 (compatible; PacificIPv6Monitor/1.0; +https://github.com/pacific-monitor/pacific-monitor)"

// FetchResult holds parsed ASN rows and fetch metadata.
type FetchResult struct {
	SourceURL string
	FetchedAt time.Time
	Rows      []ASNRow
}

// FetchCountryASNTable downloads the APNIC Labs country stats page and parses the ASN table.
func FetchCountryASNTable(ctx context.Context, iso2 string, client *http.Client) (*FetchResult, error) {
	if client == nil {
		client = http.DefaultClient
	}
	iso2 = strings.ToUpper(strings.TrimSpace(iso2))
	if len(iso2) != 2 || iso2[0] < 'A' || iso2[0] > 'Z' || iso2[1] < 'A' || iso2[1] > 'Z' {
		return nil, fmt.Errorf("apnicstats: invalid iso2 %q", iso2)
	}

	candidates := []string{
		fmt.Sprintf("https://stats.labs.apnic.net/ipv6/%s?c=%s", iso2, iso2),
		fmt.Sprintf("https://stats.labs.apnic.net/ipv6/%s", iso2),
	}
	for _, rawURL := range candidates {
		if err := assertAllowlistedCountryURL(rawURL, iso2); err != nil {
			return nil, err
		}
	}

	var lastErr error
	var tried []string
	for attempt := 1; attempt <= fetchAttempts; attempt++ {
		if attempt > 1 {
			delay := time.Duration(attempt-1) * 750 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}
		for _, rawURL := range candidates {
			body, err := getURL(ctx, client, rawURL)
			if err != nil {
				lastErr = err
				tried = append(tried, fmt.Sprintf("%s: %v", rawURL, err))
				continue
			}
			rows, err := ParseCountryASNTableHTMLString(string(body))
			if err != nil {
				lastErr = err
				tried = append(tried, fmt.Sprintf("%s: %v (%d bytes)", rawURL, err, len(body)))
				continue
			}
			return &FetchResult{
				SourceURL: rawURL,
				FetchedAt: time.Now().UTC(),
				Rows:      rows,
			}, nil
		}
	}
	if lastErr == nil {
		lastErr = errors.New("apnicstats: no candidate URL succeeded")
	}
	return nil, fmt.Errorf("%w (attempts=%d; %s)", lastErr, fetchAttempts, strings.Join(tried, "; "))
}

func assertAllowlistedCountryURL(rawURL, iso2 string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if parsed.Scheme != "https" || parsed.Hostname() != allowedHost || parsed.Path != "/ipv6/"+iso2 {
		return errors.New("apnicstats: url not allowlisted")
	}
	q := parsed.Query()
	for key := range q {
		if key != "c" {
			return errors.New("apnicstats: url not allowlisted")
		}
	}
	if v := q.Get("c"); v != "" && !strings.EqualFold(v, iso2) {
		return errors.New("apnicstats: url not allowlisted")
	}
	return nil
}

func getURL(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 15<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apnicstats: http %d", resp.StatusCode)
	}
	return body, nil
}
