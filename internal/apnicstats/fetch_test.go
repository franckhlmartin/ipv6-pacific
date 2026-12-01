package apnicstats

import (
	"testing"
)

func TestAssertAllowlistedCountryURL(t *testing.T) {
	if err := assertAllowlistedCountryURL("https://stats.labs.apnic.net/ipv6/TV", "TV"); err != nil {
		t.Fatalf("bare: %v", err)
	}
	if err := assertAllowlistedCountryURL("https://stats.labs.apnic.net/ipv6/TV?c=TV", "TV"); err != nil {
		t.Fatalf("c=: %v", err)
	}
	if err := assertAllowlistedCountryURL("https://stats.labs.apnic.net/ipv6/TV?c=tv", "TV"); err != nil {
		t.Fatalf("c= case: %v", err)
	}
	if err := assertAllowlistedCountryURL("https://evil.example/ipv6/TV", "TV"); err == nil {
		t.Fatal("expected reject host")
	}
	if err := assertAllowlistedCountryURL("https://stats.labs.apnic.net/ipv6/TV?c=FJ", "TV"); err == nil {
		t.Fatal("expected reject mismatched c=")
	}
	if err := assertAllowlistedCountryURL("https://stats.labs.apnic.net/ipv6/TV?raw=1", "TV"); err == nil {
		t.Fatal("expected reject raw=")
	}
}
