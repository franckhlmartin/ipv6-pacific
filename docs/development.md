# Development

## Prerequisites

- Go 1.22+
- Network access for DNS/HTTP measurement during collector runs

## Tests

Go tests live next to the packages they cover (`internal/**/**_test.go`, `cmd/collector`). From the repo root:

```bash
./scripts/test.sh                 # quiet: FAIL/SKIP lines + summary
./scripts/test.sh -v              # compact: one line per package (`.` pass, `F` fail, `S` skip)
./scripts/test.sh -vv             # full: every test name and log line (`go test -v`)
./scripts/test.sh ./internal/httpserver/... -run SecurityHeaders
```

`./scripts/test.sh` sources `.env.local` when present, then runs `go test -json` via [`scripts/gotest`](../scripts/gotest). Default packages are `./...` (same as CI). Example footer:

```
=== Summary ===
  packages: 20 passed, 0 failed, 0 skipped
  packages with no tests: 6
  tests:    111 run, 110 passed, 1 skipped, 0 failed
```

Raw `go test ./...` still works if you do not need the summary. The live APNIC fetch in `internal/apnicstats` skips unless `APNIC_LIVE_TEST=1`.

## Local setup

```bash
cp .env.example .env.local
cp .env.pacific.example .env.pacific   # optional; start scripts source .env.{region}
# DATA_DIR defaults to ./data/{region} via start scripts / REGION
```

### TLS for local web

```bash
./scripts/gen_dev_certs.sh
```

This writes self-signed **localhost** pairs under **`certs/pacific/`** and **`certs/caribbean/`** (gitignored). Region env files set **`TLS_CERT_FILE`** / **`TLS_KEY_FILE`** to those paths — see **`certs/README.md`**. Then:

### Run web UI

```bash
./scripts/start_server.sh pacific      # :8082 → data/pacific
./scripts/start_server.sh caribbean   # :8083 → data/caribbean (second terminal)
```

Open **`https://127.0.0.1:8082/`** (accept the browser warning for the self-signed cert). Without collector output, the map and index may be empty — run the collector (below).

### Run collector

```bash
./scripts/start_collector.sh pacific -run-once
./scripts/start_collector.sh caribbean -run-once -country=JM
```

**Local timeouts:** `./scripts/start_collector.sh` applies shorter measurement defaults when unset (`DNS_TIMEOUT=3s`, `HTTP_CLIENT_TIMEOUT=5s`, `SMTP_TIMEOUT=3s`, `CHECK_DOMAIN_DEADLINE=45s`) so slow/unreachable SMTP and HTTPS fail faster during development. Override any of these in the environment or `.env.local`. **Production** (systemd) should leave them unset so `internal/checks` defaults remain **5s / 15s / 10s / 120s**.

### Run collector

**Foreground, one full pass then exit** (all economies that have `config/domains/{ISO}.yaml`):

```bash
./scripts/start_collector.sh -run-once
```

**Foreground, only Fiji once then exit**:

```bash
./scripts/start_collector.sh -run-once -country=FJ
```

**Daemon** — collects **one country immediately**, then waits `COLLECTOR_PER_COUNTRY_INTERVAL` (default **10m** in code; production often **`4h`** via env), then continues through the rest in a **shuffled** order (new order each restart):

```bash
./scripts/start_collector.sh
```

**Daemon, start the rotation with Fiji first** (remaining economies in a shuffled order):

```bash
./scripts/start_collector.sh -country=FJ
```

**Background** (same flags; logs to `nohup.out` unless you redirect):

```bash
nohup ./scripts/start_collector.sh -country=FJ >> collector.log 2>&1 &
```

Use two terminals for **web + collector** during integration testing.

### Hurricane Electric BGP + APNIC per-ASN table

Each economy pass downloads the public **Hurricane Electric** country networks HTML (`bgp.he.net/country/{ISO2}`), scrapes per-ASN **IPv6 preferred** from **APNIC Labs** (`stats.labs.apnic.net/ipv6/{ISO2}` — the `drawTable()` ASN list; **country-scoped**), merges both into **`bgp_he_net`** on `data/countries/{ISO2}.json`, and the country page renders the combined table above the domain results when rows exist. APNIC sometimes returns a short shell page without `drawTable()`; the collector tries `?c={ISO2}` and the bare URL, and retries a few times with backoff before giving up. APNIC-only ASNs (often Starlink **AS14593**) are named with **“(APNIC Labs only)”**. Rows still missing HE routes (APNIC-only or Atlas-only) then get **Prefixes Announced (v4/v6)** from each ASN’s HE page (`bgp.he.net/AS{n}`), paced politely, stored with **`he_routes_global: true`** and shown as **global** in the UI (worldwide counts, not country-scoped).

The same HE ASN pages also supply **IPv4/IPv6 peers** (`#table_peers4` / `#table_peers6`). Per-ASN route + peer snapshots are stored under **`DATA_DIR/cache/he_asn/AS{n}.json`** (atomic write, TTL default **84h** via **`COLLECTOR_HE_ASN_CACHE_TTL`**) so shared ASNs (e.g. Starlink) are not re-fetched for every economy. The collector projects **`bgp_he_net.ipv6_peer_graph`**: nodes = ASNs on that economy’s list; edges = HE-visible peers **among that list only**, tagged IPv4 and/or IPv6, and only when both ends announce routes in that family. Country pages show a secondary SVG (green = IPv6, red = IPv4, blue = dual) + accessible peer-pair list under the BGP table. This is **routing visibility**, not interconnect health or score input.

The country BGP table also shows **IPv4 BGP peers** and **IPv6 BGP peers**: Hurricane Electric **BGP Peers Observed** counts from each ASN page (`#table_peers4` / `#table_peers6`). Table rows are green when that ASN has at least one IPv6 BGP peer, otherwise red. The home economies table and EEZ map show **ASN IPv6 %**: the share of **HE country-listed** ASNs with `peers_v6 > 0` (APNIC-only, Atlas-only, and `he_routes_global` rows omitted). A **†** on the home table marks economies with fewer than 5 HE-listed ASNs. Empty HE listings, or snapshots with no peer counts yet, show **—**. This is routing visibility, distinct from APNIC **IPv6 pref. %**, HE IPv6 route announcements, and domain **Deploy %**, and is not used in scores.

After country JSON is written, the collector refreshes curated transit-country HE listings (`config/{region}_transit.yaml`) into **`DATA_DIR/cache/he_country/{ISO2}.json`** (TTL default **24h**). **`indexbuilder.Rebuild`** then projects a regional **`country_peer_graph`** onto **`data/{region}/index.json`** (cache-only; no new HE fetches). Nodes are monitored economies plus optional **transit** countries; an edge exists when a **HE country-listed** ASN in economy A peers with a **distinct** HE country-listed ASN in economy B, or with an ASN on a transit country’s HE listing (`peers_v4` / `peers_v6`). Rows with **`he_routes_na`** or **`he_routes_global`** (APNIC-only / Atlas-only enrich) are not in those sets. Listed node fill is green when the economy has any HE-listed ASN with IPv6 routes. Transit nodes are drawn as slate squares and capped (top 12 by how many listed economies they connect). The home page defaults to listed economies and can include transit countries. Not used in scores.

Ops (see `.env.example`):

| Variable | Role |
|----------|------|
| **`COLLECTOR_SKIP_HE_BGP=1`** | Kill switch; no new HE traffic; keep previous `bgp_he_net` (including peer graph) |
| **`COLLECTOR_SKIP_HE_PEER_GRAPH=1`** | Skip country ASN peer graphs **and** regional `country_peer_graph` rebuild (retain previous on index); route enrich may still use the ASN cache |
| **`COLLECTOR_SKIP_HE_TRANSIT=1`** | Skip fetching curated transit-country HE listings; index rebuild still uses any existing `cache/he_country` files |
| **`COLLECTOR_HE_ASN_CACHE_TTL`** | Default **84h** — reuse `cache/he_asn` records while fresh |
| **`COLLECTOR_HE_TRANSIT_CACHE_TTL`** | Default **24h** — reuse `cache/he_country` listings while fresh |
| **`COLLECTOR_HE_ASN_MAX_FETCHES_PER_PASS`** | Default **40** — cap new HE ASN GETs per economy; mark graph incomplete when hit |

For a fast integration check use **Tokelau (`-country=TK`)**: two APNIC ASNs and three domains in config. Per-ASN APNIC stats are skipped when `exclude_apnic` is set on an economy.

### RIPE Atlas probe census

Each economy pass can fetch public probes for that ISO2 from **`https://atlas.ripe.net/api/v2/probes/?country_code={ISO2}`** (anonymous; no API key). Results land in top-level **`ripe_atlas`** on the country JSON (privacy-safe: id, status, ASNs, selected tags, aggregates — no addresses/geometry/descriptions). The index copies a compact summary (`connected`, `total`, `ipv6_works`) for the home **Atlas** column. Country pages show matching probe links in a BGP table **Atlas** column (with status markers). ASNs present only on Atlas probes are merged into **`bgp_he_net`** during collection (name ends with “RIPE Atlas only”), then get HE ASN-page route counts when possible, the same APNIC preferred overlay (when listed), and RIPEstat RPKI sampling as other rows. Probes with no ASN appear in a small table (id, status, description). Link: [How to host an Atlas probe](https://atlas.ripe.net/docs/getting-started/become-a-host/).

Ops (see `.env.example`):

| Variable | Role |
|----------|------|
| **`COLLECTOR_SKIP_ATLAS=1`** | Kill switch; keep previous `ripe_atlas` |
| **`COLLECTOR_ATLAS_REFRESH_INTERVAL`** | Default **24h** — reuse previous snapshot when still fresh |
| **`COLLECTOR_ATLAS_MIN_INTERVAL`** | Default **200ms** between Atlas HTTP calls |

Volume: roughly one GET per economy per refresh (~22 Pacific / ~33 Caribbean). Pagination `next` URLs are re-allowlisted to `atlas.ripe.net` only.

#### Future: Atlas measurements (Phase 2)

User-defined traceroute/DNS measurements (in-region IPv6 reachability, hosting location, Starlink on path, regional interconnect) need a RIPE Atlas account, credits, and a create-measurement API key. Not implemented yet; prefer a small pilot once probe coverage exists.

## SEO and Open Graph

HTML responses include `meta`/`link` tags for description, canonical URL, Open Graph, and Twitter Cards (`cmd/web/templates/partials/seo.html`).

Set **`PUBLIC_SITE_URL`** in `.env` to your public HTTPS origin when TLS terminates in front of Go (reverse proxy, CDN). If unset, canonical and social URLs derive from each request’s **`Host`** (and forwarded HTTPS hints).

**`GET /og/map.png`** renders the EEZ overview map as a **1200×630 PNG** using the region’s embedded **`EEZ_*.svg`** (from `config/regions.yaml`) and **`data/{region}/index.json`**. Coloring matches the homepage EEZ map’s **default IPv6 pref. %** view: **`pct-color-ramp.js`** stops and interpolation in **`internal/ogmap/ramp.go`**, and **only APNIC Labs `preferred_pc_raw`** drives the percentage (same rule as the pref path in **`map-home.js`** — no deployment-score substitute). The browser home map can switch to **Deploy %** or **ASN IPv6 %** via a segmented control; **`/og/map.png` remains preferred-% only**. Gray on the OG image (and the default pref map view) means missing Labs data. If the SVG is missing, a small fallback PNG is returned. Responses include **`ETag`** and **`Cache-Control: public, max-age=300`**.

Rasterization is pure Go (**oksvg** + **rasterx**).

### Sitemap (Google / Bing)

**`GET /sitemap.xml`** returns a [sitemaps.org](https://www.sitemaps.org/protocol.html) **urlset** for indexable HTML pages: home (`/`), about (`/about`), embed (`/embed`), one URL per economy in the **active region** `config/{REGION}_iso2.yaml` as `/country/{ISO2}`, and one URL per monitored domain present in on-disk country JSON as `/domain/{name}` (e.g. `/domain/ag.gov.fj`). `lastmod` for `/` comes from `data/{region}/index.json`’s `generated_at`; for country and domain pages it uses the on-disk mtime of `data/{region}/countries/{ISO2}.json` when that file exists.

Implementation: **`serveSitemap`** in [`cmd/web/sitemap.go`](../cmd/web/sitemap.go), registered in [`cmd/web/main.go`](../cmd/web/main.go). **`GET /robots.txt`** serves the embedded rules from `cmd/web/static/robots.txt` and appends a fully qualified **`Sitemap:`** line built with the same origin logic as canonical URLs (`siteurl`), so crawlers discover `/sitemap.xml` without hard-coding the public hostname.

**When you add a new public HTML route** that should be crawled, update **`serveSitemap`** in the same change so the new path appears in the urlset. Do **not** list JSON APIs (`/api/…`), static assets, **`/og/map.png`**, or health-style endpoints — align with [`cmd/web/static/robots.txt`](../cmd/web/static/robots.txt) (`Disallow: /api/`).

For production, set **`PUBLIC_SITE_URL`** so every `<loc>` and the robots **`Sitemap:`** URL use your real HTTPS origin (same as canonical / Open Graph).

## Commit workflow

See **`docs/commit-workflow.md`** (check changes since last push, doc updates, commit/push).

## Deploy

### Build and rsync

See `scripts/push_to_prod.sh`. Set `PROD_DEST` to your `user@host:/path`. It builds Linux **`pacific-web`** and **`pacific-collector`**, rsyncs code + config — **never** ships `.env` / `.env.*`.

### Env loading contract

| Source | Role |
|--------|------|
| systemd `EnvironmentFile=.env.%i` + `Environment=REGION=%i` | Authoritative for region-specific keys in production |
| `.env` / `.env.local` (godotenv) | Optional shared non-region defaults only (timeouts, TLS paths) — or omit on prod |
| Local start scripts | Source `.env.{id}` when present, then set `REGION` / `DATA_DIR` / `LISTEN` |

**`pacific-web` and `pacific-collector` load `.env` / `.env.local` from the executable directory then cwd**; godotenv does **not** overwrite names already set. Prefer **`WorkingDirectory=/opt/ipv6-pacific`**. Do not put `DATA_DIR`, `LISTEN`, `PUBLIC_SITE_URL`, `PROBE_*`, `TLS_CERT_FILE`, `TLS_KEY_FILE`, or `REGION` in a shared `.env` used by multiple instances.

**DATA_DIR migration:** legacy `./data/countries` + `index.json` belong under `./data/pacific/`. Caribbean uses `./data/caribbean/`.

**`data/{region}/` must be readable by the web service user.** If the collector runs as **root**, set **`COLLECTOR_DATA_USER`**.

### systemd template units

```ini
# /etc/systemd/system/ipv6-web@.service
[Unit]
Description=IPv6 Monitor web (%i)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=franck
Group=franck
WorkingDirectory=/opt/ipv6-pacific
EnvironmentFile=/opt/ipv6-pacific/.env.%i
Environment=REGION=%i
ExecStart=/opt/ipv6-pacific/pacific-web
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

Same pattern for **`ipv6-collector@.service`** → `pacific-collector`. Missing `.env.%i` fails the unit (no `-` on `EnvironmentFile=`).

```bash
# Cutover from legacy ipv6-pacific-web:
# sudo systemctl disable --now ipv6-pacific-web
sudo systemctl daemon-reload
sudo systemctl enable --now ipv6-web@pacific ipv6-collector@pacific
sudo systemctl enable --now ipv6-web@caribbean ipv6-collector@caribbean
```

Put a reverse proxy in front; see `docs/security.md` for nginx examples (`pacific.ipv6forum.com`, `caribbean.ipv6forum.com`).

## TLS / dual-stack border

Three probe URLs (full `https://host/.../api/healthz` paths, TLS SAN coverage). When **`PROBE_*_URL`** is unset, **`internal/probeurls`** supplies defaults from **`PUBLIC_SITE_URL`** or the region **`default_host`** in `config/regions.yaml`: `https://ipv4.<host>/api/healthz`, `https://ipv6.<host>/api/healthz`, and `https://<host>/api/healthz`.

| Env | Hostname role | Purpose |
|-----|----------------|---------|
| **`PROBE_V4_URL`** | A-only (e.g. `ipv4.pacific.ipv6forum.com`) | Can the browser reach the service over IPv4? |
| **`PROBE_V6_URL`** | AAAA-only (e.g. `ipv6.pacific.ipv6forum.com`) | Can the browser reach the service over IPv6? |
| **`PROBE_DS_URL`** | Dual-stack (e.g. `pacific.ipv6forum.com`) | Which stack did the browser **prefer** for this site? |

Override any default in `.env` / `.env.local`. **`PROBE_V4_URL`** and **`PROBE_V6_URL`** together enable the blue “dual-stack” browser border.

At startup, **`pacific-web` logs** probe configuration. The HTML injects `window.__PROBE_V4__`, `window.__PROBE_V6__`, and `window.__PROBE_DS__` (inline bootstrap **before** `border.js`). Probe **`fetch()`** requests hit those hostnames’ access logs. **`Content-Security-Policy` `connect-src`** is extended automatically from all three `PROBE_*` origins.

**`GET /api/healthz`** responses are JSON: **`{"ok":true,"ip":"...","family":"ipv4"|"ipv6"}`** (client address and inet family as seen on that request, using **`RemoteIP`** / **`X-Forwarded-For`**). The border script uses **`ip`** from v4/v6 probes in the dialog IPv4/IPv6 rows and **`ip`** + **`family`** from the DS probe for **Preferred for this site**. Responses include **`Access-Control-Allow-Origin`** (default `*`, override with **`HEALTHZ_CORS_ALLOW_ORIGIN`**) so the main page can read the body cross-origin. Use a **comma-separated** list when multiple page origins must call probes (e.g. production site plus **`https://127.0.0.1:8082`** and **`https://localhost:8082`** — they are different origins). If a **reverse proxy** answers `/api/healthz` without forwarding to `pacific-web`, proxy to the app (or mirror CORS + JSON shape) on **ipv4**, **ipv6**, and **dual-stack** vhosts.

**Local dev:** When the page is served from **`localhost`** or **`127.0.0.1`** but **`PROBE_*_URL`** point at production hostnames, `border.js` uses **same-origin** `/api/healthz` only (no cross-origin probe `fetch`, so no CORS console errors). Separate IPv4/IPv6 probe rows need production **`HEALTHZ_CORS_ALLOW_ORIGIN`** to include your dev origin, or test on **`https://pacific.ipv6forum.com`**.

Same-origin **`GET /api/healthz`** also drives the header when v4/v6 cross-origin probes are unavailable (fallback path). The header shows **IPv4 only**, **IPv6 only**, or **Dual stack** (matching table legend wording) with optional details in a dialog.

For **privacy and trust** assumptions when showing addresses in the UI, see **`docs/security.md`** (Client IP in UI).

**Embed widget:** third-party sites can embed the connection-status control. See **[embed.md](embed.md)** for iframe/script snippets, nginx, and IPv4 drill exemptions.

## Monthly 6/6 IPv4 outage

On **UTC calendar day 6** of each month (00:00:00–23:59:59 UTC), the **main dual-stack hostname** (`pacific.ipv6forum.com` / `caribbean.ipv6forum.com`, or the host from **`PUBLIC_SITE_URL`** / **`IPV4_OUTAGE_HOST`**) returns HTTP **503 Service Unavailable** with **`Retry-Over-IPv6: ?1`** to **IPv4** clients for idempotent requests (`GET`, `HEAD`, `OPTIONS`). IPv6 clients receive normal responses. Signaling follows the v6ops Internet-Draft [HTTP Signaling of Planned IPv4 Unavailability](https://github.com/franckhlmartin/ietf-draft-retry-over-ipv6) (`Retry-Over-IPv6`, `IPv4-Unavailable-Until`, optional `Retry-Over-IPv6-Token`, and RFC 9457 Problem Details with `urn:ietf:params:problem:ipv4-unavailable` for `/api/*`).

Implementation: **`internal/ipv4outage`** middleware in **`cmd/web/main.go`** (runs before the mux). IPv4 users see HTML from **`cmd/web/templates/ipv4-unavailable.html`** on the **same URL** (not a redirect), including a human-readable link to the IPv6-only site derived from **`PROBE_V6_URL`** (default `https://ipv6.<host>/`). Probe vhosts (`ipv4.pacific…`, `ipv6.pacific…`) are **not** affected.

The outage page inlines the connection-status widget (`partials/conn-status.html`). **`ipv4outage.PageData`** must include every field that partial reads (`SiteURL`, `SiteName`, `InlineCSS`, `InlineJS`, `Nonce`, `OutageToken`, …); **`enrichOutagePage`** in **`cmd/web/embed.go`** fills them from the active region. A missing field makes `html/template` abort mid-`Execute` after headers are sent, so clients get truncated HTML with no outage copy. **`TestServeUnavailable_productionTemplates`** renders the real templates to catch that.

| Variable | Purpose |
|----------|---------|
| **`IPV4_OUTAGE_SKIP=1`** | Emergency rollback (no IPv4-unavailability signal for the month) |
| **`IPV4_OUTAGE_FORCE=1`** | Test 503 + Retry-Over-IPv6 outside day 6 (remove in production) |
| **`IPV4_OUTAGE_HOST`** | Override hostname when **`PUBLIC_SITE_URL`** is unset |

**Crawler exemptions** (still HTTP 200 on IPv4 during the drill): `/robots.txt`, `/sitemap.xml`, `/og/map.png`.

**Embed exemptions** (third-party widgets keep working on IPv4 during the drill): `/embed/conn-status`, `/embed/conn-status/details`, `/embed/conn-status.js`, `/static/css/conn-status-embed.css`, and **`/api/healthz`** on the main host (dual-stack **`PROBE_DS_URL`**). The iframe document inlines CSS/JS (no `/static/js` follow-ups). **`/embed`** (instructions page) is not exempt. The **IPv4-unavailable HTML page** includes an inlined connection-status button. See **[embed.md](embed.md)**.

**Advance notice:** the **7 calendar days** before each UTC day **6** show an optional banner on all main HTML pages (home, about, country, domain, embed). Permanent copy: `/about#ipv6-day-drill`.

**Local test** (with **`IPV4_OUTAGE_FORCE=1`** in `.env.local`):

```bash
curl -sk -H 'Host: pacific.ipv6forum.com' -H 'X-Forwarded-For: 203.0.113.1' https://127.0.0.1:8082/
curl -sk -H 'Host: pacific.ipv6forum.com' -H 'X-Forwarded-For: 203.0.113.1' https://127.0.0.1:8082/api/index.json
curl -sk -H 'Host: pacific.ipv6forum.com' -H 'X-Forwarded-For: 2001:db8::1' https://127.0.0.1:8082/
```

**Post-drill metrics** — run on the production server from `/opt/ipv6-pacific`:

```bash
./scripts/ipv4_outage_report.sh --date 2026-06-06
./scripts/ipv4_outage_report.sh --date 2026-06-06 -o /tmp/drill-2026-06-06.txt
./scripts/ipv4_outage_report.sh --date 2026-06-06 --geo   # optional country lookup via ip-api.com (~1h)
```

The report merges **journald** (`ipv4_outage` JSON lines from **`ipv6-web@pacific`** or **`ipv6-web@caribbean`**) and **nginx** access logs. Primary tables exclude **exempt paths** still reachable on IPv4 during the drill (`/api/healthz`, embed assets, crawler paths). It prints counts and **percentages** by connection stack (IPv4 vs IPv6) and a merged User-Agent family table (total, IPv4/IPv6 split, ×signal rate, unique IPs per stack). Requires `python3`, read access to `/var/log/nginx/`, and `journalctl` (often via `sudo`).

```bash
./scripts/ipv4_outage_report.sh --date 2026-06-06 --service ipv6-web@pacific
```

Local smoke test with fixtures:

```bash
./scripts/ipv4_outage_report.sh --date 2026-06-06 \
  --journal-file scripts/fixtures/ipv4_outage_journal.txt \
  --nginx-log scripts/fixtures/ipv4_outage_nginx.log
```

**App log shape** (one JSON object per line after the `ipv4_outage` prefix):

```json
{"event":"ipv4_unavailable","token":"…","path":"/","client_ip":"1.2.3.4","client_family":"ipv4","user_agent":"Mozilla/5.0…","host":"pacific.ipv6forum.com"}
{"event":"probe","path":"/api/healthz","client_ip":"2001:db8::1","client_family":"ipv6","family":"ipv6","referer":"https://pacific…/"}
{"event":"recovery","token":"…","client_ip":"2001:db8::1","client_family":"ipv6","user_agent":"…","host":"pacific.ipv6forum.com"}
```

The **IPv4-unavailable page** sends `Retry-Over-IPv6-Recovery` when the IPv6 probe succeeds (`data-outage-token` on the conn-status widget). Recovery token match rate appears in the report summary.

**Production rollout:** deploy binaries, set per-region **`.env.%i`** / **`PUBLIC_SITE_URL`**, confirm **`IPV4_OUTAGE_FORCE`** is unset and **`IPV4_OUTAGE_SKIP`** is unset (or `0`) for both Pacific and Caribbean, restart **`ipv6-web@*`** / **`ipv6-collector@*`**. Use **`IPV4_OUTAGE_SKIP=1`** only as an emergency rollback.

## DMARC, RPKI, and domain detail (collector v0.4+)

- **DMARC**: `_dmarc.{apex}` TXT per domain in `internal/checks/dmarc.go`; stored on `DomainResult.dmarc` (policy fields plus full `record` TXT when present); country table column uses 0–100% ramp (`internal/rampscore`). Country and domain pages link to dmarcian for policy inspection. Domain pages show the looked-up name (`_dmarc.{domain}`) and the raw TXT when available.
- **RPKI**: RIPEstat `announced-prefixes` + `rpki-validation` per ASN after HE/APNIC merge (`internal/collector/rpki.go`); sampled prefix cap via `COLLECTOR_RPKI_MAX_PREFIXES_PER_ASN`. Row score / economy deployment score **unchanged** in v1.
- **RIPE Atlas**: probe census in `ripe_atlas` (`internal/ripeatlas`); does **not** change deployment scores.
- **Domain detail pages**: `GET /domain/{name}` (e.g. `/domain/ag.gov.fj`) shows per-check meaning, host/IP lists, probe outcomes, and improvement guidance. Country table domain cells link here (website link lives on the detail page). DNSSEC cells link to [DNSViz](https://dnsviz.net/) for chain analysis.
- **Unknown domain requests**: valid hostname-shaped `/domain/{name}` misses log a journal line `domain_miss {"event":"domain_miss","domain":"…",…}` (at most once per domain per minute) so operators can see candidates for `config/domains`. Example tally: `journalctl -u ipv6-web@pacific --since today | grep 'domain_miss {' | sed 's/.*domain_miss //' | jq -r .domain | sort | uniq -c | sort -rn`.
- **Collector v0.4 host detail**: optional `dns_hosts`, `mail_hosts`, `web_hosts` (plus legacy `web_host` / `web_probes`) on each `DomainResult` — NS/MX/web hostnames, A/AAAA, and probe tokens (`timeout` / `refused`, …). Web HTTPS probes remain family-level (not per-IP), but resolved addresses are stored. Older JSON without these fields still renders aggregates only. Compact table `Display` / `Class` / scoring are unchanged.
- **Ops**: email **stat@ripe.net** to register `RIPESTAT_SOURCEAPP` before large `run-once` bursts.

## Adding a new test column (contract)

When adding a new checker or changing checker output, keep collection logic, user-facing legend text, and score semantics aligned.

Required structure:

- Implement the checker in `internal/checks` and keep compact cell output deterministic.
- Add checker-owned legend metadata in the same package so UI text lives with the test logic:
  - update `internal/checks/legend.go` aggregator
  - provide a per-check explanation function in the checker file (pattern used by DNS/Mail/Web/DNSSEC)
- Use shared status classes consistently (`ipv4_only`, `dual_stack`, `ipv6_only`, `unknown`) for color semantics in the web table.

Required outcome semantics:

- Keep compact output decodable: include what each count/triplet means (Configured / Reachable / Operational).
- If a test has partial assurance (like DNSSEC currently), include explicit wording that avoids over-claiming.
- Unknown/error states must remain safe defaults and must not be scored as healthy.

Scoring integration rules:

- If the new test affects score, update `internal/scoring/score.go`:
  - `RowScore(...)` composition
  - point mapping rules
  - `MaxRowScore` if row maximum changes
  - `EconomyDeploymentScorePct(...)` denominator assumptions
- Update score legend text in `internal/scoring/legend.go` so `/country/{ISO}` explains the new formula exactly.

PR validation checklist for new tests:

- Country page renders with no template errors on `https://127.0.0.1:8082/country/FJ`.
- End-of-page legend explains the new checker format and meaning.
- Status colors and points are still consistent with scoring implementation.
- Lints pass for touched files and no existing behavior regresses for DNS/Mail/Web/DNSSEC.
