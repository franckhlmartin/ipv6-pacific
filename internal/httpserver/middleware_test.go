package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityHeaders_allowsGoogleAnalyticsHosts(t *testing.T) {
	h := SecurityHeaders(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	csp := rec.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("missing Content-Security-Policy")
	}

	want := []string{
		"https://www.google-analytics.com",
		"https://*.google-analytics.com",
		"https://analytics.google.com",
		"https://*.analytics.google.com",
	}
	connect := cspDirective(csp, "connect-src")
	img := cspDirective(csp, "img-src")
	for _, host := range want {
		if !strings.Contains(connect, host) {
			t.Errorf("connect-src missing %s: %s", host, connect)
		}
		if !strings.Contains(img, host) {
			t.Errorf("img-src missing %s: %s", host, img)
		}
	}
}

func cspDirective(csp, name string) string {
	for _, part := range strings.Split(csp, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, name+" ") || part == name {
			return part
		}
	}
	return ""
}
