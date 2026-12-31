package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pacific-monitor/pacific-monitor/internal/advice"
	"github.com/pacific-monitor/pacific-monitor/internal/bgphe"
	"github.com/pacific-monitor/pacific-monitor/internal/checks"
	"github.com/pacific-monitor/pacific-monitor/internal/config"
	"github.com/pacific-monitor/pacific-monitor/internal/domainlookup"
	"github.com/pacific-monitor/pacific-monitor/internal/domainmiss"
	"github.com/pacific-monitor/pacific-monitor/internal/dotenv"
	"github.com/pacific-monitor/pacific-monitor/internal/httpserver"
	"github.com/pacific-monitor/pacific-monitor/internal/ipv4outage"
	"github.com/pacific-monitor/pacific-monitor/internal/model"
	"github.com/pacific-monitor/pacific-monitor/internal/ogmap"
	"github.com/pacific-monitor/pacific-monitor/internal/probeurls"
	"github.com/pacific-monitor/pacific-monitor/internal/rampscore"
	"github.com/pacific-monitor/pacific-monitor/internal/ripeatlas"
	"github.com/pacific-monitor/pacific-monitor/internal/scoring"
	"github.com/pacific-monitor/pacific-monitor/internal/siteurl"
	"github.com/pacific-monitor/pacific-monitor/internal/summary"
)

//go:embed templates/*.html templates/partials/*.html
var templateFS embed.FS

//go:embed static/css static/js static/img static/favicon.svg static/favicon-16px.ico static/favicon-32px.ico static/favicon-48px.ico static/robots.txt static/well-known/pki-validation
var staticFS embed.FS

func main() {
	dotenv.Load()

	root := getenv("PROJECT_ROOT", ".")
	regionID := config.RegionIDFromEnv()
	region, err := config.ResolveRegion(root, regionID)
	if err != nil {
		log.Fatalf("region: %v", err)
	}
	if err := config.ValidateNoISOOverlap(root); err != nil {
		log.Fatalf("region ISO overlap: %v", err)
	}

	probeurls.SetDefaultHost(region.DefaultHost)
	ipv4outage.SetDefaultOutageHost(region.DefaultHost)

	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = config.DefaultDataDir(region.ID)
	}
	addr := getenv("LISTEN", region.DevListen)
	if addr == "" {
		addr = ":8082"
	}

	economies, err := config.LoadEconomies(root, region.ID)
	if err != nil {
		log.Fatalf("load economies for REGION=%s: %v", region.ID, err)
	}
	allowed := config.AllowedISO(economies)

	titleMap, err := ogmap.LoadTitleToISOFile(config.EEZTitleISOPath(root, region.ID))
	if err != nil {
		if !os.IsNotExist(err) {
			log.Fatalf("eez title map: %v", err)
		}
		titleMap = map[string]string{}
		log.Printf("web: no eez title map at %s — map paths will not link until the file exists", config.EEZTitleISOPath(root, region.ID))
	}
	ogmap.SetTitleToISO(titleMap)
	titleISOJSON, _ := json.Marshal(titleMap)

	eezPath := "static/img/" + region.EEZSVG
	_, eezErr := staticFS.ReadFile(eezPath)
	showEEZMap := eezErr == nil

	log.Printf("web: REGION=%s DATA_DIR=%s LISTEN=%s PUBLIC_SITE_URL=%q site=%q eez_map=%v",
		region.ID, dataDir, addr, strings.TrimSpace(os.Getenv("PUBLIC_SITE_URL")), region.SiteName, showEEZMap)

	tmpl, err := template.New("").Funcs(template.FuncMap{
		"rowScore":           scoring.RowScore,
		"dnssecCellClass":    scoring.DNSSECCellClass,
		"bgpheRowClass":      bgphe.RowClass,
		"bgpheRowAria":       bgphe.RowAriaLabel,
		"dmarcPctAttr":       dmarcPctAttr,
		"dmarcInspectorURL":  dmarcInspectorURL,
		"dnsvizURL":          dnsvizURL,
		"rpkiPctAttr":        rpkiPctAttr,
		"rpkiDisplayPct":     rpkiDisplayPct,
		"rpkiStatURL":        rpkiStatURL,
		"rpkiStatusText":     rpkiStatusText,
		"rpkiStatusTitle":    rpkiStatusTitle,
		"atlasProbesForASN":  ripeatlas.ProbesForASN,
		"atlasOrphanProbes":  ripeatlas.OrphanProbes,
		"atlasProbeURL":      ripeatlas.ProbeURL,
		"atlasStatusEmoji":   ripeatlas.StatusEmoji,
		"atlasStatusTitle":   ripeatlas.StatusTitle,
		"atlasStackLabel":    ripeatlas.ProbeStackLabel,
		"atlasStackTitle":    ripeatlas.ProbeStackTitle,
		"atlasBecomeHostURL": func() string { return ripeatlas.BecomeHostURL },
		"joinStrings":        strings.Join,
		"checkAdvice":        checkAdviceFor,
		"replaceAll":         strings.ReplaceAll,
		"deployClassLabel":   deployClassLabel,
		"dnssecStateLabel":   dnssecStateLabel,
	}).ParseFS(templateFS, "templates/*.html", "templates/partials/*.html")
	if err != nil {
		log.Fatal(err)
	}
	tmplUnavailable, err := template.New("ipv4-unavailable.html").ParseFS(templateFS, "templates/ipv4-unavailable.html", "templates/partials/conn-status.html")
	if err != nil {
		log.Fatal(err)
	}

	probeV4, probeV6, probeDS := probeURLsFromEnv()
	publicSiteURL := strings.TrimSpace(os.Getenv("PUBLIC_SITE_URL"))
	connBundle, err := loadConnStatusBundle(probeV4, probeV6, probeDS, publicSiteURL)
	if err != nil {
		log.Fatalf("conn-status embed bundle: %v", err)
	}
	enrichOutage := enrichOutagePage(connBundle, publicSiteURL, region)

	outageCfg := ipv4outage.LoadConfig()
	ipv4outage.WarnForceInProduction(outageCfg)

	static, _ := fs.Sub(staticFS, "static")
	wellKnown, _ := fs.Sub(staticFS, "static/well-known")
	rl := httpserver.NewRateLimit(20, 40)
	ogRL := httpserver.NewRateLimit(15, 30)
	mux := http.NewServeMux()

	// Use explicit GET for static assets so Go 1.22+ ServeMux does not conflict with "GET /".
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.Handle("GET /.well-known/", http.StripPrefix("/.well-known/", http.FileServer(http.FS(wellKnown))))
	mux.HandleFunc("GET /.well-known/pki-validation/starfield.html", func(w http.ResponseWriter, r *http.Request) {
		serveStarfieldValidation(w, r, region.ID)
	})
	mux.HandleFunc("GET /favicon.ico", serveRootFaviconICO)
	mux.HandleFunc("GET /robots.txt", serveRobotsTxt)
	mux.HandleFunc("GET /sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		serveSitemap(w, r, dataDir, economies, allowed)
	})
	mux.HandleFunc("GET /og/map.png", func(w http.ResponseWriter, r *http.Request) {
		serveOGMapPNG(w, r, dataDir, region, showEEZMap)
	})
	mux.HandleFunc("GET /embed", func(w http.ResponseWriter, r *http.Request) { embedPage(tmpl, w, r, region) })
	mux.HandleFunc("GET /embed/conn-status", func(w http.ResponseWriter, r *http.Request) {
		serveEmbedConnStatus(tmpl, connBundle, w, r, publicSiteURL, region)
	})
	mux.HandleFunc("GET /embed/conn-status/details", func(w http.ResponseWriter, r *http.Request) {
		serveEmbedConnStatusDetails(tmpl, connBundle, w, r, publicSiteURL, region)
	})
	mux.HandleFunc("GET /embed/conn-status.js", func(w http.ResponseWriter, r *http.Request) {
		serveEmbedScript(w, connBundle)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		home(tmpl, w, r, dataDir, economies, region, showEEZMap, string(titleISOJSON))
	})
	mux.HandleFunc("GET /about", func(w http.ResponseWriter, r *http.Request) { aboutPage(tmpl, w, r, region) })
	mux.HandleFunc("GET /country/{iso}", func(w http.ResponseWriter, r *http.Request) {
		countryPage(tmpl, w, r, dataDir, economies, allowed, region)
	})
	mux.HandleFunc("GET /domain/{name}", func(w http.ResponseWriter, r *http.Request) {
		domainPage(tmpl, w, r, dataDir, economies, allowed, region)
	})
	mux.HandleFunc("GET /api/index.json", func(w http.ResponseWriter, r *http.Request) { serveFile(w, filepath.Join(dataDir, "index.json")) })
	// {iso} must be a full path segment (Go 1.22+); use /api/countries/FJ not .../FJ.json
	mux.HandleFunc("GET /api/countries/{iso}", func(w http.ResponseWriter, r *http.Request) {
		iso := strings.ToUpper(strings.TrimSpace(r.PathValue("iso")))
		if err := config.ValidateISO(allowed, iso); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		serveFile(w, filepath.Join(dataDir, "countries", iso+".json"))
	})
	mux.HandleFunc("GET /.well-known/security.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("Contact: mailto:security@example.com\nPreferred-Languages: en\n"))
	})
	healthz := func(w http.ResponseWriter, r *http.Request) {
		ipv4outage.LogProbe(r, outageCfg, time.Now())
		httpserver.HealthzCORSAllowOrigin(w, r)
		w.Header().Set("Content-Type", "application/json")
		ip, family := httpserver.ClientIPFamily(r)
		payload := struct {
			OK     bool   `json:"ok"`
			IP     string `json:"ip,omitempty"`
			Family string `json:"family"`
		}{OK: true, IP: ip, Family: family}
		_ = json.NewEncoder(w).Encode(payload)
	}
	mux.HandleFunc("GET /api/healthz", healthz)
	mux.HandleFunc("OPTIONS /api/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpserver.HealthzCORSAllowOrigin(w, r)
		w.WriteHeader(http.StatusNoContent)
	})

	probeConnect := httpserver.ConnectSrcFromProbeEnv()
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := httpserver.RemoteIP(r)
		if strings.HasPrefix(r.URL.Path, "/og/") && !ogRL.Allow(ip) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/healthz" && !rl.Allow(ip) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		mux.ServeHTTP(w, r)
	})
	handler := httpserver.SecurityHeaders(probeConnect,
		ipv4outage.Middleware(outageCfg, tmplUnavailable, enrichOutage, nil, app))

	certFile := tlsCertPath(root, getenv("TLS_CERT_FILE", "certs/cert.pem"))
	keyFile := tlsCertPath(root, getenv("TLS_KEY_FILE", "certs/key.pem"))
	if _, err := os.Stat(certFile); err != nil {
		log.Fatalf("TLS cert not usable at %s (PROJECT_ROOT=%q): %v", certFile, root, err)
	}
	if _, err := os.Stat(keyFile); err != nil {
		log.Fatalf("TLS key not readable at %s (PROJECT_ROOT=%q): %v", keyFile, root, err)
	}

	if strings.TrimSpace(os.Getenv("PROBE_V4_URL")) != "" && strings.TrimSpace(os.Getenv("PROBE_V6_URL")) != "" {
		log.Print("web: dual-stack border probes configured (PROBE_V4_URL and PROBE_V6_URL set)")
	} else {
		log.Printf("web: dual-stack border probes using defaults for %s (override with PROBE_V4_URL / PROBE_V6_URL in .env)", probeurls.SiteHost())
	}
	if strings.TrimSpace(os.Getenv("PROBE_DS_URL")) != "" {
		log.Print("web: dual-stack preferred probe configured (PROBE_DS_URL set)")
	} else {
		log.Printf("web: PROBE_DS_URL unset — using default https://%s/api/healthz for preferred stack", probeurls.SiteHost())
	}

	if strings.TrimSpace(os.Getenv("PUBLIC_SITE_URL")) == "" {
		log.Print("web: PUBLIC_SITE_URL is unset — canonical and Open Graph URLs use each request's Host; set PUBLIC_SITE_URL when behind a reverse proxy (see .env.example)")
	}

	log.Printf("web listening with TLS on %s (cert %s)", addr, certFile)
	if err := http.ListenAndServeTLS(addr, certFile, keyFile, handler); err != nil {
		log.Fatal(err)
	}
}

func tlsCertPath(root, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(root, p)
}

func getenv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func mergeOutagePageData(data map[string]any) {
	now := time.Now()
	data["PreOutageBanner"] = ipv4outage.InPreOutageWindow(now)
	data["PreOutageDaysUntil"] = ipv4outage.DaysUntilOutage(now)
}

func probeURLsFromEnv() (v4, v6, ds string) {
	cfg := probeurls.Load()
	return cfg.V4, cfg.V6, cfg.DS
}

func serveRootFaviconICO(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("static/favicon-32px.ico")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/vnd.microsoft.icon")
	_, _ = w.Write(data)
}

// serveStarfieldValidation serves GoDaddy/Starfield domain validation at a fixed URL,
// selecting the token file for the active REGION.
func serveStarfieldValidation(w http.ResponseWriter, r *http.Request, regionID string) {
	path := "static/well-known/pki-validation/starfield_" + regionID + ".html"
	data, err := staticFS.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func serveRobotsTxt(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("static/robots.txt")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "sitemap:") {
			continue
		}
		lines = append(lines, line)
	}
	body := strings.Join(lines, "\n")
	if body != "" {
		body += "\n"
	}
	body += "\nSitemap: " + siteurl.AbsoluteURL(r, "/sitemap.xml") + "\n"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

func serveFile(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	raw, err := os.ReadFile(path)
	if err != nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	w.Write(raw)
}

func seoMerge(r *http.Request, data map[string]any, title, metaDescription, siteName string) {
	p := r.URL.Path
	if p == "" {
		p = "/"
	}
	data["MetaDescription"] = metaDescription
	data["CanonicalURL"] = siteurl.AbsoluteURL(r, p)
	data["OgTitle"] = title
	data["OgSiteName"] = siteName
	data["OgImageURL"] = siteurl.AbsoluteURL(r, "/og/map.png")
	data["SiteName"] = siteName
}

func serveOGMapPNG(w http.ResponseWriter, r *http.Request, dataDir string, region *config.RegionMeta, showEEZMap bool) {
	if !showEEZMap || region == nil {
		writeOGFallback(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	indexPath := filepath.Join(dataDir, "index.json")
	indexJSON, err := os.ReadFile(indexPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("og map: read index: %v", err)
		}
		indexJSON = []byte("{}")
	}

	svgBytes, err := staticFS.ReadFile("static/img/" + region.EEZSVG)
	if err != nil {
		log.Printf("og map: read svg: %v", err)
		writeOGFallback(w)
		return
	}

	type gen struct {
		png  []byte
		etag string
		err  error
	}
	ch := make(chan gen, 1)
	go func() {
		png, etag, err := ogmap.BuildMapPNG(indexJSON, svgBytes)
		ch <- gen{png: png, etag: etag, err: err}
	}()

	select {
	case <-ctx.Done():
		log.Print("og map: generation timed out")
		writeOGFallback(w)
	case out := <-ch:
		if out.err != nil {
			log.Printf("og map: build: %v", out.err)
			writeOGFallback(w)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("ETag", `"`+out.etag+`"`)
		if inm := strings.Trim(r.Header.Get("If-None-Match"), `"`); inm != "" && inm == out.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(out.png)
	}
}

func writeOGFallback(w http.ResponseWriter) {
	b, err := ogmap.FallbackPNG()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("ETag", `"og-fallback-v1"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func home(tmpl *template.Template, w http.ResponseWriter, r *http.Request, dataDir string, pacific *config.PacificList, region *config.RegionMeta, showEEZMap bool, titleISOJSON string) {
	idxPath := filepath.Join(dataDir, "index.json")
	raw, err := os.ReadFile(idxPath)
	var idx model.Index
	switch {
	case err == nil:
		_ = json.Unmarshal(raw, &idx)
	case os.IsNotExist(err):
		// empty index below
	default:
		log.Printf("home: cannot read %s (check DATA_DIR permissions vs systemd User): %v", idxPath, err)
	}
	gen := "—"
	if !idx.GeneratedAt.IsZero() {
		gen = idx.GeneratedAt.Format(time.RFC3339)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	borderClass := "border--ipv4"
	if httpserver.IsIPv6Client(r) {
		borderClass = "border--ipv6"
	}
	probeV4, probeV6, probeDS := probeURLsFromEnv()
	pageTitle := region.SiteName
	metaDesc := region.MetaDescription
	countryPeerGraph := idx.CountryPeerGraph
	hasCountryPeerGraph := countryPeerGraph != nil
	countryPeerGraphJSON := template.JS("null")
	countryPeerGraphNodeCount := 0
	countryPeerGraphIncomplete := false
	countryPeerGraphCacheTTL := ""
	if countryPeerGraph != nil {
		if rawGraph, err := json.Marshal(countryPeerGraph); err == nil {
			countryPeerGraphJSON = template.JS(rawGraph)
		}
		countryPeerGraphNodeCount = len(countryPeerGraph.Nodes)
		countryPeerGraphIncomplete = countryPeerGraph.Incomplete
		countryPeerGraphCacheTTL = prettyDurationLabel(countryPeerGraph.CacheTTL)
		if countryPeerGraphCacheTTL == "" {
			countryPeerGraphCacheTTL = "84h"
		}
	}
	data := map[string]any{
		"Index":                      idx,
		"Title":                      pageTitle,
		"SiteName":                   region.SiteName,
		"BorderClass":                borderClass,
		"FooterVariant":              "home",
		"Generated":                  gen,
		"EEZNotice":                  region.EEZNotice,
		"EEZSVG":                     region.EEZSVG,
		"MapAriaLabel":               region.MapAriaLabel,
		"ShowEEZMap":                 showEEZMap,
		"TitleISOJSON":               titleISOJSON,
		"ProbeV4":                    probeV4,
		"ProbeV6":                    probeV6,
		"ProbeDS":                    probeDS,
		"ShowDualProbe":              probeV4 != "" && probeV6 != "",
		"Nonce":                      httpserver.CSPNonce(r),
		"HasCountryPeerGraph":        hasCountryPeerGraph,
		"CountryPeerGraphJSON":       countryPeerGraphJSON,
		"CountryPeerGraphNodeCount":  countryPeerGraphNodeCount,
		"CountryPeerGraphIncomplete": countryPeerGraphIncomplete,
		"CountryPeerGraphCacheTTL":   countryPeerGraphCacheTTL,
	}
	seoMerge(r, data, pageTitle, metaDesc, region.SiteName)
	mergeOutagePageData(data)
	_ = tmpl.ExecuteTemplate(w, "home.html", data)
}

func aboutPage(tmpl *template.Template, w http.ResponseWriter, r *http.Request, region *config.RegionMeta) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	borderClass := "border--ipv4"
	if httpserver.IsIPv6Client(r) {
		borderClass = "border--ipv6"
	}
	probeV4, probeV6, probeDS := probeURLsFromEnv()
	pageTitle := "About — " + region.SiteName
	metaDesc := region.AboutMetaDescription
	data := map[string]any{
		"Title":         pageTitle,
		"SiteName":      region.SiteName,
		"DefaultHost":   region.DefaultHost,
		"BorderClass":   borderClass,
		"FooterVariant": "about",
		"ProbeV4":       probeV4,
		"ProbeV6":       probeV6,
		"ProbeDS":       probeDS,
		"ShowDualProbe": probeV4 != "" && probeV6 != "",
		"Nonce":         httpserver.CSPNonce(r),
	}
	seoMerge(r, data, pageTitle, metaDesc, region.SiteName)
	mergeOutagePageData(data)
	tpl := region.AboutTemplate
	if tpl == "" {
		tpl = "about_pacific.html"
	}
	_ = tmpl.ExecuteTemplate(w, tpl, data)
}

func countryPage(tmpl *template.Template, w http.ResponseWriter, r *http.Request, dataDir string, pacific *config.PacificList, allowed map[string]struct{}, region *config.RegionMeta) {
	iso := strings.ToUpper(strings.TrimSpace(r.PathValue("iso")))
	if err := config.ValidateISO(allowed, iso); err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	path := filepath.Join(dataDir, "countries", iso+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		countryComingSoon(tmpl, w, r, iso, pacific, region)
		return
	}
	var cf model.CountryFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		http.Error(w, "invalid data", http.StatusInternalServerError)
		return
	}
	name := cf.Name
	if pacific != nil {
		for _, c := range pacific.Countries {
			if strings.ToUpper(c.ISO2) == iso {
				name = c.Name
				break
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	borderClass := "border--ipv4"
	if httpserver.IsIPv6Client(r) {
		borderClass = "border--ipv6"
	}
	probeV4, probeV6, probeDS := probeURLsFromEnv()
	sum := summary.FromDomains(cf.Domains)
	economyScorePct := scoring.EconomyDeploymentScorePct(cf.Domains)
	checkLegend := checks.CountryLegendCheckExplanations()
	statusLegend := checks.CountryLegendStatusItems()
	locationLegend := checks.CountryLegendLocationItems()
	scoreLegend := scoring.CountryScoreLegend()
	bgpNetworks := ripeatlas.NetworksWithAtlasASNs(cf.BGPHurricaneElectric, cf.RipeAtlas)
	hasBGPHETable := len(bgpNetworks) > 0
	var peerGraph *model.BGPHEIPv6PeerGraph
	if cf.BGPHurricaneElectric != nil {
		peerGraph = cf.BGPHurricaneElectric.IPv6PeerGraph
	}
	bgphe.ApplyPeerCountsFromGraph(bgpNetworks, peerGraph)
	listedASN, ipv6ASN := 0, 0
	asnIPv6Pct := 0.0
	hasASNIPv6Pct := false
	if len(bgpNetworks) > 0 {
		listed, withV6, known := bgphe.ASNIPv6Coverage(bgpNetworks)
		listedASN, ipv6ASN = listed, withV6
		if known > 0 {
			if p := bgphe.ASNIPv6Pct(listedASN, ipv6ASN); p != nil {
				asnIPv6Pct = *p
				hasASNIPv6Pct = true
			}
		}
	}
	atlasOrphans := ripeatlas.ProbesWithoutASN(cf.RipeAtlas)
	hasIPv6PeerGraph := peerGraph != nil
	peerGraphJSON := template.JS("null")
	peerGraphNodeCount := 0
	peerGraphIncomplete := false
	peerGraphCacheTTL := ""
	if peerGraph != nil {
		peerGraph = enrichPeerGraphIPv6Routes(peerGraph, bgpNetworks)
		if rawGraph, err := json.Marshal(peerGraph); err == nil {
			peerGraphJSON = template.JS(rawGraph)
		}
		peerGraphNodeCount = len(peerGraph.Nodes)
		peerGraphIncomplete = peerGraph.Incomplete
		peerGraphCacheTTL = prettyDurationLabel(peerGraph.CacheTTL)
		if peerGraphCacheTTL == "" {
			peerGraphCacheTTL = "84h"
		}
	}
	log.Printf("country legend rendered iso=%s status_items=%d check_items=%d location_items=%d has_results=%t has_bgp_he=%t", iso, len(statusLegend), len(checkLegend), len(locationLegend), len(cf.Domains) > 0, hasBGPHETable)
	pageTitle := name + " — " + region.SiteName
	metaDesc := fmt.Sprintf("%s — IPv6 deployment estimates from DNS, mail, web checks and APNIC Labs data (%s).", name, region.SiteName)
	data := map[string]any{
		"ISO":                 iso,
		"Name":                name,
		"SiteName":            region.SiteName,
		"Country":             cf,
		"Summary":             sum,
		"Title":               pageTitle,
		"BorderClass":         borderClass,
		"FooterVariant":       "country",
		"ProbeV4":             probeV4,
		"ProbeV6":             probeV6,
		"ProbeDS":             probeDS,
		"ShowDualProbe":       probeV4 != "" && probeV6 != "",
		"HasResults":          len(cf.Domains) > 0,
		"HasBGPHETable":       hasBGPHETable,
		"BGPNetworks":         bgpNetworks,
		"AtlasOrphans":        atlasOrphans,
		"HasIPv6PeerGraph":    hasIPv6PeerGraph,
		"PeerGraphJSON":       peerGraphJSON,
		"PeerGraphNodeCount":  peerGraphNodeCount,
		"PeerGraphIncomplete": peerGraphIncomplete,
		"PeerGraphCacheTTL":   peerGraphCacheTTL,
		"EconomyScorePct":     economyScorePct,
		"ListedASNCount":      listedASN,
		"IPv6ASNCount":        ipv6ASN,
		"HasASNIPv6Pct":       hasASNIPv6Pct,
		"ASNIPv6Pct":          asnIPv6Pct,
		"Generated":           cf.GeneratedAt.Format(time.RFC3339),
		"LegendStatus":        statusLegend,
		"LegendChecks":        checkLegend,
		"LegendLocation":      locationLegend,
		"ScoreLegend":         scoreLegend,
		"DMARCRampLegend":     scoring.DMARCRampLegend(),
		"RPKIRampLegend":      scoring.RPKIRampLegend(),
		"Nonce":               httpserver.CSPNonce(r),
	}
	seoMerge(r, data, pageTitle, metaDesc, region.SiteName)
	mergeOutagePageData(data)
	_ = tmpl.ExecuteTemplate(w, "country.html", data)
}

func countryComingSoon(tmpl *template.Template, w http.ResponseWriter, r *http.Request, iso string, pacific *config.PacificList, region *config.RegionMeta) {
	name := iso
	if pacific != nil {
		for _, c := range pacific.Countries {
			if strings.ToUpper(c.ISO2) == iso {
				name = c.Name
				break
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	borderClass := "border--ipv4"
	if httpserver.IsIPv6Client(r) {
		borderClass = "border--ipv6"
	}
	probeV4, probeV6, probeDS := probeURLsFromEnv()
	pageTitle := name + " — " + region.SiteName
	metaDesc := fmt.Sprintf("%s — %s; collector results for this economy are not yet published.", name, region.SiteName)
	data := map[string]any{
		"ISO":           iso,
		"Name":          name,
		"SiteName":      region.SiteName,
		"Title":         pageTitle,
		"BorderClass":   borderClass,
		"FooterVariant": "country",
		"ProbeV4":       probeV4,
		"ProbeV6":       probeV6,
		"ProbeDS":       probeDS,
		"ShowDualProbe": probeV4 != "" && probeV6 != "",
		"Nonce":         httpserver.CSPNonce(r),
	}
	seoMerge(r, data, pageTitle, metaDesc, region.SiteName)
	mergeOutagePageData(data)
	_ = tmpl.ExecuteTemplate(w, "country_soon.html", data)
}

func domainPage(tmpl *template.Template, w http.ResponseWriter, r *http.Request, dataDir string, pacific *config.PacificList, allowed map[string]struct{}, region *config.RegionMeta) {
	name := domainlookup.Normalize(r.PathValue("name"))
	if name == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	found, ok := domainlookup.Find(dataDir, allowed, name)
	if !ok {
		domainmiss.Default.Log(r, name, region.ID)
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	economyName := found.Name
	if pacific != nil {
		for _, c := range pacific.Countries {
			if strings.ToUpper(c.ISO2) == found.ISO2 {
				economyName = c.Name
				break
			}
		}
	}
	d := found.Domain
	adviceReport := advice.ForDomain(d)
	checkLegend := checks.CountryLegendCheckExplanations()
	legendByID := map[string]checks.LegendCheckExplanation{}
	for _, L := range checkLegend {
		legendByID[L.ID] = L
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	borderClass := "border--ipv4"
	if httpserver.IsIPv6Client(r) {
		borderClass = "border--ipv6"
	}
	probeV4, probeV6, probeDS := probeURLsFromEnv()
	collected := ""
	if !d.CollectedAt.IsZero() {
		collected = d.CollectedAt.UTC().Format("2006-01-02 15:04 UTC")
	} else if !found.Country.GeneratedAt.IsZero() {
		collected = found.Country.GeneratedAt.UTC().Format("2006-01-02 15:04 UTC")
	}
	pageTitle := d.Domain + " — " + region.SiteName
	metaDesc := fmt.Sprintf("%s (%s) — DNS, mail, web, DNSSEC, and DMARC measurement estimates for %s.", d.Domain, economyName, region.SiteName)
	data := map[string]any{
		"ISO":            found.ISO2,
		"EconomyName":    economyName,
		"SiteName":       region.SiteName,
		"Domain":         d,
		"Title":          pageTitle,
		"BorderClass":    borderClass,
		"FooterVariant":  "domain",
		"ProbeV4":        probeV4,
		"ProbeV6":        probeV6,
		"ProbeDS":        probeDS,
		"ShowDualProbe":  probeV4 != "" && probeV6 != "",
		"RowScore":       scoring.RowScore(d),
		"MaxRowScore":    scoring.MaxRowScore,
		"Collected":      collected,
		"Advice":         adviceReport,
		"HasHostDetail":  advice.HasHostDetail(d),
		"LegendByID":     legendByID,
		"LegendStatus":   checks.CountryLegendStatusItems(),
		"DNSVizURL":      dnsvizURL(d.Domain),
		"DMARCInspector": dmarcInspectorURL(d.Domain),
		"Nonce":          httpserver.CSPNonce(r),
	}
	seoMerge(r, data, pageTitle, metaDesc, region.SiteName)
	mergeOutagePageData(data)
	_ = tmpl.ExecuteTemplate(w, "domain.html", data)
}

// checkAdviceFor returns actionable (non-OK) advice items for a check id.
func checkAdviceFor(r advice.Report, id string) []advice.Item {
	for _, c := range r.Checks {
		if c.ID != id {
			continue
		}
		var out []advice.Item
		for _, it := range c.Items {
			if it.OK {
				continue
			}
			out = append(out, it)
		}
		return out
	}
	return nil
}

// deployClassLabel returns the human legend label for a DNS/Mail/Web class chip.
func deployClassLabel(class model.DeployClass) string {
	switch class {
	case model.DeployIPv4Only:
		return "IPv4-only"
	case model.DeployDual:
		return "Dual-stack"
	case model.DeployIPv6Only:
		return "IPv6-only"
	case model.DeployUnknown:
		return "Unknown"
	default:
		if class == "" {
			return "Unknown"
		}
		return string(class)
	}
}

// dnssecStateLabel returns a short human label for DNSSEC state.
func dnssecStateLabel(col model.DNSSECColumn) string {
	switch col.State {
	case "signed":
		return "Signed"
	case "unsigned":
		return "Unsigned"
	case "error":
		return "Error"
	default:
		if col.State == "" {
			return "Unknown"
		}
		return col.State
	}
}

// dmarcPctAttr returns data-pct for ramp coloring (empty = grey).
func dmarcPctAttr(col model.DMARCColumn) string {
	switch col.State {
	case "absent":
		return "0"
	case "present":
		return fmt.Sprintf("%.6f", col.ScorePct)
	default:
		return ""
	}
}

// rpkiDisplayPct returns the RPKI ramp percentage from sampled counts (not stored JSON).
func rpkiDisplayPct(row model.BGPHENetworkRow) float64 {
	pct, ok := rampscore.RPKIScorePct(row.RPKIValid, row.RPKIInvalid, row.RPKIUnknown, row.RPKICheckedPrefixes, row.RPKIError)
	if !ok {
		return 0
	}
	return pct
}

// rpkiPctAttr returns data-pct when sampled RPKI data exists.
func rpkiPctAttr(row model.BGPHENetworkRow) string {
	if row.RPKIError != "" || row.RPKICheckedPrefixes <= 0 {
		return ""
	}
	return fmt.Sprintf("%.6f", rpkiDisplayPct(row))
}

// dmarcInspectorURL links to dmarcian DMARC Inspector for the apex domain.
func dmarcInspectorURL(domain string) string {
	domain = strings.TrimSpace(strings.ToLower(domain))
	if domain == "" {
		return "https://dmarcian.com/dmarc-inspector/"
	}
	v := url.Values{}
	v.Set("domain", domain)
	return "https://dmarcian.com/dmarc-inspector/?" + v.Encode()
}

// enrichPeerGraphIPv6Routes copies current BGP table route/peer counts onto graph nodes
// and keeps edge family flags only when both ends announce that family.
// Node fill (has_ipv6_routes) follows IPv6 BGP peer presence so it matches the table.
func enrichPeerGraphIPv6Routes(g *model.BGPHEIPv6PeerGraph, networks []model.BGPHENetworkRow) *model.BGPHEIPv6PeerGraph {
	if g == nil || len(g.Nodes) == 0 {
		return g
	}
	byASN := make(map[int]model.BGPHENetworkRow, len(networks))
	for _, row := range networks {
		if row.ASNNumber > 0 {
			byASN[row.ASNNumber] = row
		}
	}
	out := *g
	out.Nodes = make([]model.BGPHEIPv6PeerNode, len(g.Nodes))
	copy(out.Nodes, g.Nodes)
	hasV4 := make(map[int]bool, len(out.Nodes))
	hasV6 := make(map[int]bool, len(out.Nodes))
	for i := range out.Nodes {
		row, ok := byASN[out.Nodes[i].ASNNumber]
		if !ok {
			hasV4[out.Nodes[i].ASNNumber] = out.Nodes[i].RoutesV4 > 0
			hasV6[out.Nodes[i].ASNNumber] = out.Nodes[i].RoutesV6 > 0
			out.Nodes[i].HasIPv6Routes = out.Nodes[i].PeersV6Total > 0
			continue
		}
		out.Nodes[i].RoutesV4 = row.RoutesV4
		out.Nodes[i].RoutesV6 = row.RoutesV6
		if row.HEPeersKnown {
			out.Nodes[i].PeersV4Total = row.PeersV4
			out.Nodes[i].PeersV6Total = row.PeersV6
		}
		out.Nodes[i].HasIPv6Routes = out.Nodes[i].PeersV6Total > 0
		hasV4[out.Nodes[i].ASNNumber] = !row.HERoutesNA && row.RoutesV4 > 0
		hasV6[out.Nodes[i].ASNNumber] = !row.HERoutesNA && row.RoutesV6 > 0
	}
	if len(g.Edges) == 0 {
		return &out
	}
	filtered := make([]model.BGPHEIPv6PeerEdge, 0, len(g.Edges))
	for _, e := range g.Edges {
		// Older JSON edges had no family flags — treat as IPv6-only for back-compat.
		v4, v6 := e.IPv4, e.IPv6
		if !v4 && !v6 {
			v6 = true
		}
		v4 = v4 && hasV4[e.A] && hasV4[e.B]
		v6 = v6 && hasV6[e.A] && hasV6[e.B]
		if !v4 && !v6 {
			continue
		}
		filtered = append(filtered, model.BGPHEIPv6PeerEdge{A: e.A, B: e.B, IPv4: v4, IPv6: v6})
	}
	out.Edges = filtered
	return &out
}

// prettyDurationLabel turns Go duration strings like "84h0m0s" into "84h".
func prettyDurationLabel(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return s
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

// dnsvizURL links to DNSViz DNSSEC analysis for the apex domain.
func dnsvizURL(domain string) string {
	domain = strings.TrimSpace(strings.ToLower(domain))
	domain = strings.TrimSuffix(domain, ".")
	if domain == "" {
		return "https://dnsviz.net/"
	}
	return "https://dnsviz.net/d/" + url.PathEscape(domain) + "/dnssec/"
}

// rpkiStatURL links to the RIPEstat resource overview for this ASN.
func rpkiStatURL(row model.BGPHENetworkRow) string {
	asn := strings.TrimSpace(row.ASN)
	if asn == "" && row.ASNNumber > 0 {
		asn = fmt.Sprintf("AS%d", row.ASNNumber)
	}
	if !strings.HasPrefix(strings.ToUpper(asn), "AS") && row.ASNNumber > 0 {
		asn = fmt.Sprintf("AS%d", row.ASNNumber)
	}
	if asn == "" {
		return "https://stat.ripe.net/"
	}
	return "https://stat.ripe.net/resource/" + url.PathEscape(asn) + "#tab=overview"
}

// rpkiStatusText summarizes RPKI sampling for the status column.
func rpkiStatusText(row model.BGPHENetworkRow) string {
	if row.RPKIError != "" {
		return "error"
	}
	if row.RPKICheckedPrefixes <= 0 {
		return "—"
	}
	if row.RPKIWorstStatus != "" {
		return fmt.Sprintf("%s (%d/%d valid)", row.RPKIWorstStatus, row.RPKIValid, row.RPKICheckedPrefixes)
	}
	return fmt.Sprintf("%d/%d valid", row.RPKIValid, row.RPKICheckedPrefixes)
}

// rpkiStatusTitle is the hover text for the RPKI status cell (full error when present).
func rpkiStatusTitle(row model.BGPHENetworkRow) string {
	if err := strings.TrimSpace(row.RPKIError); err != "" {
		return err
	}
	return rpkiStatusText(row)
}
