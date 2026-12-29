# NullRoute DNS — Blueprint

This is the design and delivery document for **NullRoute DNS**, a self-hosted,
rebranded recreation of the uBlockDNS experience: a Go filtering server with
DNS-over-HTTPS, a React dashboard and landing site, a Go device client, and a
blocklist distribution pipeline. It contains the Phase 1 analysis, architecture,
data model, API reference, Go config structs, auth page structure, data flows,
blocklist automation, and the step-by-step deployment guide.

> **Attribution and independence.** NullRoute DNS is an independent project.
> The client in `client/` is a modified copy of the MIT-licensed
> [uBlockDNS Client](https://github.com/ugzv/ublockdnsclient); its license and
> notice are in `client/LICENSE` and `client/NOTICE.md`. The server and web app
> are original code. No logos, site copy, screenshots, or brand assets from the
> original are used. The original server is not open source; our server is a
> clean-room reconstruction of the observable HTTP/UI behavior. Placeholder
> domains `nullroute.example` and `dns.nullroute.example` are used everywhere
> and are set through environment variables at deploy time.

---

## 1. Goals

1. **Functional parity** with the reference service as observed publicly:
   key-based accounts, devices/profiles, DoH (and optional DoT), filter lists,
   presets, protection modules, site exceptions, custom rules, live stats and
   query log, device manager, settings/backup, Apple profile, install commands.
2. **Rebranded and owned by you**: brand name, logo, copy, layout styling,
   domains, installers, release repo, and database are all under your control.
3. **Runs for free**: single static Go binary + SQLite; React static bundle
   served by the same process; Caddy for free automatic TLS; GitHub Actions for
   daily list builds; no paid services, analytics, email, or SMS.
4. **Privacy by default**: no email, no password, no analytics, no third-party
   requests from the dashboard, 24-hour query retention, hashed account keys.
5. **Operable**: Docker Compose or systemd, hot-reloadable lists, health
   endpoint, retention cleanup, rate limits, reproducible tests.

Non-goals: native iOS/Android apps (devices use system DoH/DoT, a browser, or
the desktop client), multi-region clustering, billing, and email recovery
(which would contradict the key-only account model).

---

## 2. Phase 1 — Analysis of the reference

### 2.1 Client repository (`ugzv/ublockdnsclient`)

Observed from the public repository:

- A Go client derived from `github.com/nextdns/nextdns`, built as a single
  static binary for Linux, macOS, Windows, and FreeBSD, distributed with
  `install.sh` / `install.ps1` and GoReleaser.
- Runs a local DNS proxy on `127.0.0.1:53` and `[::1]:53`, forwards queries over
  encrypted DNS-over-HTTPS to the service, and caches answers locally.
- Installs itself as a system service (launchd / systemd / Windows service),
  persists a profile id, an optional API token, and install state under a
  root-only directory, and can uninstall cleanly.
- Subscribes to a rules/profile change stream. When policy changes, it bumps a
  `rules_version`, purges its local cache, and flushes the OS DNS cache.
- Has a plaintext fallback path when the encrypted endpoint is unreachable, and
  a signed auto-update mechanism (Ed25519 signature over the checksum manifest).
- MIT licensed.

**Reused as-is:** the client codebase, adapted as module
`nullroutedns/client`, with rebranded names, service identifiers, default URLs
(`DefaultDoHServer`, `DefaultAPIServer`), installer flow, token storage paths,
and a placeholder update-signing key so nothing auto-updates until you add your
own key.

### 2.2 Hosted service and dashboard (`ublockdns.com`)

Observed from the public site and dashboard flows:

- **Landing page**: hero, "how it works", live proof counters (queries blocked,
  accounts), filter list coverage, comparison section, per-platform setup tabs
  (macOS/Linux, Windows, iOS, Android, Chrome, Firefox, router), FAQ, privacy
  and terms pages, filter catalog page, light/dark theme toggle.
- **Account model**: no email or password. Creating an account returns a
  four-word key; the user must confirm they saved it (re-enter the words) before
  entering the dashboard. Login is entering the same four words.
- **Dashboard Overview**: device selector, account/device count, DNS-over-HTTPS
  URL with copy button, DNS-over-TLS hostname status, Connect Device and Apple
  profile actions, Settings; stat cards (total queries, blocked, allowed, block
  rate), hourly activity chart, DNS map (domains colored blocked/allowed, click
  for domain stats), top blocked and most visited ranked lists, recent queries
  with live updates, action filter, search, group-by-domain, and load more.
- **Protection**: presets **Standard / Family / Strict**, protection modules
  (**Adult content**, **Gambling**, **Social apps**), site exceptions (allow),
  advanced filter lists, and custom rules.
- **Devices**: up to three profiles, each with name, icon, independent lists,
  rules, history, and DoH URL; switching device changes the whole view.
- **Settings**: overview (account id, masked key, rule version, retention),
  connection, appearance (light/dark/system), backup export/import, danger
  zone (clear history, sign out, delete account).
- **Setup dialog**: platform tabs with copyable commands; hosted installer
  scripts served from the service domain.
- **Public metadata**: proof counters, filter catalog, policy/presets, runtime
  config, installer scripts, client version.

### 2.3 Deliberate differences and choices

| Topic | Reference behavior | Our choice |
| --- | --- | --- |
| Brand | uBlockDNS | **NullRoute DNS**, new logo/wordmark, self-hosted JetBrains Mono, crimson accent, original copy |
| Domain | ublockdns.com | `PUBLIC_URL` / `DOH_BASE_URL` / `DOH_HOSTS` env; placeholder `dns.nullroute.example` |
| Server internals | Not public | Original Go code; SQLite (pure-Go `modernc.org/sqlite`), `miekg/dns`, SSE hub |
| 48h / 72h windows | Buttons visible but disabled ("NOT YET") | Same: shown disabled; API accepts any window within retention (24h default) |
| DNS provider selector | Per-profile resolver choice | Per-profile provider routes allowed queries to its own pool configured with `UPSTREAM_DNS_<PROVIDER>`; `.env.example` ships reference pools (Privacy = Cloudflare + Quad9, Security = Quad9 + AdGuard DNS, Performance = Cloudflare + Google Public DNS, Filtering = AdGuard DNS + Cloudflare for Families). Providers without a pool configured, or whose pool fails, fall back to `UPSTREAM_DNS`; the settings panel shows pool status and active resolvers |
| Client auto-update | Signed releases | Placeholder public key rejects all signatures until you configure your own (safe default) |
| Filter lists | Large production lists | 16 sources; committed `lists/dist` is a **small seed** (125 entries) for offline/test use; run the aggregator for full lists (~0.8M+ entries) |
| Apple profile | Generated `.mobileconfig` | Generated unsigned `com.apple.dnsSettings.managed` profile per device (iOS warns "unverified"; install manually) |
| Client packaging | Inno Setup GUI installer possible | Inno Setup script kept optional in `client/packaging/windows/nullroutedns.iss`; hosted PowerShell installer is the primary path |

---

## 3. Parity matrix

| Area | Reference | NullRoute DNS | Status |
| --- | --- | --- | --- |
| Create account | Returns 4-word key; key confirmation step before dashboard | `POST /api/account` → 201 `{account_id, device_id, profile_id, token}`; key page with tiles, copy/save, re-entry confirmation | Complete |
| Login / logout | Enter 4 words; no password | `POST /api/auth` with `{token}`; 4-box input (paste-splitting, digits & words); `POST /api/logout`; session cookie | Complete |
| Account recovery | None | None by design; lost key → new account | Complete |
| Devices | Up to 3 profiles, name, icon, per-device policy/history | `DEVICE_LIMIT=3`; 12 icons; CRUD + switch; last device cannot be deleted | Complete |
| DoH | `https://<host>/dns-query/<profile>` (and `/<profile>` on DoH host) | Both: `GET`/`POST /dns-query/{id}` on main host, `/{id}` on `DOH_HOSTS` | Complete |
| DoT | Hostname shown when enabled | Optional listener `DOT_LISTEN` + cert/key; hostname `<profile>.<DOT_HOSTNAME_SUFFIX>`; UI shows "Not enabled" otherwise | Complete (off by default) |
| DNS provider | Per-profile upstream choice | `dns_provider` selects the device's own upstream pool (`UPSTREAM_DNS_PRIVACY` / `_SECURITY` / `_PERFORMANCE` / `_FILTERING`, same target syntax as `UPSTREAM_DNS`; reference pools in `.env.example`). Unset, `none`, `automatic`, and unknown providers use `UPSTREAM_DNS`; failed pools fall back for a 30 s cooldown; settings shows pool status and active resolvers (signed-in only) | Complete |
| Apple profile | Download `.mobileconfig` | `GET .../apple-profile` → unsigned DoH profile | Complete |
| Filter catalog | List cards, categories, counts | 16 lists, categories, counts, stale flag; `/filters` page + Advanced lists picker | Complete |
| Presets | Standard / Family / Strict | Derived from list metadata: defaults; defaults + general ads/privacy/malware; all | Complete |
| Modules | Adult content, Gambling, Social apps | Enable category lists (`adult`, `gambling`, `social`), badge switches to Custom | Complete |
| Site exceptions | Allow a domain | Stored as `@@||domain^` rules; applied before lists; most specific wins | Complete |
| Custom rules | Domain / `||domain^` / `@@||domain^` | Validated parser, 1000-rule limit, canonical storage, "Custom rule" match label | Complete |
| Stats | Cards, activity, DNS map, top lists | `/stats` (24 buckets, sources, types, top blocked/allowed) + `/mindmap` + `/domain/{d}/stats` | Complete |
| Recent queries | Live list, filter, search, group, pagination | REST (`limit`, `cursor`, `search`, `action`) + SSE stream with reconnection/polling fallback | Complete |
| Domain detail | Modal with counts, types, sources, latency, devices | Same via domain stats endpoint + modal | Complete |
| Live updates | Streaming | SSE with keepalive every 20 s; EventSource auto-reconnect; 10 s polling fallback | Complete |
| Device setup | Platform tabs + commands | macOS/Linux, Windows, iOS, Android, Chrome, Firefox, Router with OS detection; copy buttons | Complete |
| Installers | Hosted scripts | Embedded templates rendered with `RELEASE_REPO`, `DOH_BASE`, `API_BASE`, `LATEST_VERSION` | Complete |
| Client | Local proxy, service, cache, updates | Reused MIT client, rebranded; rules stream + cache flush; static builds for 9 targets | Complete |
| Rules push | Versioned stream + cache flush | `/rules/version` and `/rules/stream` (Bearer key or session); `rules_version` bumped on policy/list changes; client flushes cache + OS DNS cache | Complete |
| Blocklist automation | Daily refresh | Aggregator + GitHub Action (03:17 UTC) + systemd timer + `scripts/update-lists.sh`; server hot reload + rule bump | Complete |
| Public pages | Landing, filters, privacy, terms | All four; original copy and layout; `/filters` dynamic from `/api/lists` | Complete |
| Themes | Light/dark | Light/dark/system, persisted in `localStorage`, no-flash inline script | Complete |
| Analytics | None | None; CSP blocks everything except same-origin; no external fonts | Complete |

---

## 4. Repository layout

```text
.
├── BLUEPRINT.md              this document
├── README.md                 overview and quick start
├── HOSTING.md                step-by-step free hosting guide
├── LICENSE  NOTICE.md        MIT + attribution
├── .env.example              every server setting
├── Dockerfile                node build → go build → alpine runtime
├── docker-compose.yml        app + optional Caddy profile (automatic HTTPS)
├── Makefile                  build / test / run / lists shortcuts
├── deploy/
│   ├── Caddyfile             {$DOMAIN}, dns.{$DOMAIN} → app:8080
│   ├── Caddyfile.single      {$DOMAIN} only (free subdomains without dns.<domain>)
│   ├── nullroutedns.service  hardened systemd unit (SIGHUP reload)
│   └── lists-update.{service,timer}  daily refresh at 03:17 UTC
├── scripts/update-lists.sh   rebuild + reload helper
├── .github/workflows/
│   ├── ci.yml                server, client, blocklists, web
│   ├── blocklists.yml        daily refresh, validate, commit lists/dist
│   └── client-release.yml    GoReleaser on tags v* (client releases)
├── lists/
│   ├── sources.json          16 list definitions (metadata, urls, defaults)
│   ├── build_lists.py        fetch/parse/normalize/dedupe → manifest + *.domains
│   ├── seed/*.txt            small offline seed inputs (16 files)
│   ├── dist/                 built catalog + manifest.json
│   └── tests/test_build_lists.py
├── server/                   module nullroutedns/server (Go 1.27)
│   ├── cmd/nullroutedns-server/main.go
│   └── internal/
│       ├── config/           env config, key pepper
│       ├── auth/             word keys, HMAC hashing, sessions, rate limiter
│       ├── store/            SQLite schema, devices, queries, stats, cleanup
│       ├── lists/            catalog loader + hot reload + subdomain matching
│       ├── policy/           presets, modules, rule parser, Compiled.Decide
│       ├── dnssrv/           DoH, DoT, filtering engine, async logger
│       ├── dnsup/            upstream pools, provider router (udp/tcp/DoT/DoH)
│       ├── hub/              in-process pub/sub for SSE
│       └── api/              HTTP handlers, middleware, SPA serving, installers
├── web/                      module-less Vite project (React 19, TS, Tailwind v4)
│   ├── src/{App,api,types,lib,format,nav,theme,toast}.ts(x)
│   ├── src/components/       Landing, LandingLower, AuthPages, Dashboard,
│   │                         DashboardWidgets, ProtectionPanel, DeviceModals,
│   │                         SettingsModal, PublicPages, Icon, ui, SiteChrome
│   └── public/               favicon.svg, theme-init.js, fonts/JetBrainsMono-*.woff2
└── client/                   module nullroutedns/client (Go 1.25, MIT-derived)
    ├── main.go, cli.go, version.go
    ├── internal/{core,runtime,service,state,update}
    ├── install.sh, install.ps1, setup.ps1
    ├── .goreleaser.yml, scripts/build-release.sh
    └── packaging/windows/nullroutedns.iss
```

---

## 5. System architecture

```text
                             ┌─────────────────────────────────────────────┐
   Browser (dashboard)       │                GitHub                      │
   landing / dashboard  ◄───►│  Actions: ci, blocklists (daily), release   │
   light + dark, no 3p      │  Releases: client binaries + installers     │
        │                    └───────────────┬───────────────┬─────────────┘
        │ HTTPS (Caddy / TLS)                │ lists/dist    │ client assets
        ▼                                    ▼               │
┌─────────────────────────────────────────────────────────┐  │
│                 Go server (single binary)               │  │
│                                                         │  │
│  HTTP :8080                                             │  │
│  ┌───────────────────────────────────────────────────┐  │  │
│  │ api.Server (ServeMux + middleware)                │  │  │
│  │  • security headers, CSP, HSTS                    │  │  │
│  │  • CSRF Origin check                              │  │  │
│  │  • /api/*  accounts, devices, stats, SSE, rules   │  │  │
│  │  • /install.sh /install.ps1  (embedded templates) │  │  │
│  │  • /  static SPA (web/dist) + SPA fallback        │  │  │
│  └───────┬─────────────────┬───────────────┬─────────┘  │  │
│          │                 │               │            │  │
│  ┌───────▼──────┐  ┌───────▼──────┐  ┌─────▼─────────┐  │  │
│  │ auth         │  │ store        │  │ hub (pub/sub) │  │  │
│  │ 4-word keys  │  │ SQLite (WAL) │  │ query SSE     │  │  │
│  │ HMAC pepper  │  │ accounts     │  │ rules SSE     │  │  │
│  │ sessions     │  │ sessions     │  └─────▲─────────┘  │  │
│  │ rate limiter │  │ devices      │        │            │  │
│  └──────────────┘  │ query_logs   │  ┌─────┴─────────┐  │  │
│                    │ daily_stats  │  │ dnssrv.Logger │  │  │
│                    └──────▲───────┘  │ async batch   │  │  │
│                           │          └─────▲─────────┘  │  │
│  ┌────────────────────────┴───────────────┐│            │  │
│  │ dnssrv.Engine (filtering + forwarding) ││            │  │
│  │  • per-profile compiled policy cache   ││            │  │
│  │  • policy.Compiled.Decide              ││            │  │
│  │  • blocked → A 0.0.0.0 / AAAA :: /     ││            │  │
│  │    NODATA TTL 60                       ││            │  │
│  │  • allowed → dnsup.Router              ││            │  │
│  │  • DoH handler (GET/POST wire)         ││            │  │
│  │  • DoT listener (optional)             ││            │  │
│  └───────┬──────────────────┬─────────────┘│            │  │
│          │                  │              │            │  │
│  ┌───────▼────────┐  ┌──────▼──────────┐   │            │  │
│  │ lists.Store    │  │ dnsup.Router    │   │            │  │
│  │ manifest+files │  │ provider pools  │   │            │  │
│  │ mtime hot      │  │ route + fallback│   │            │  │
│  │ reload 2m/SIGHUP│ └──────┬──────────┘   │            │  │
│  └───────▲────────┘         │              │            │  │
└──────────┼──────────────────┼──────────────┼────────────┼──┘
           │                  │              │            │
   lists/dist (cron/Action/   │        SSE (queries,      │
   systemd timer; manifest)   ▼        rules_version)     │
          Provider pools / default upstream (UPSTREAM_DNS)│
          (Cloudflare, Quad9, AdGuard, Google, DoT/DoH, …)│
                                                          │
   Device client (macOS / Linux / Windows / FreeBSD) ◄────┘
   install.sh / install.ps1 → service on 127.0.0.1:53
     • local DNS proxy + 4096-entry LRU cache
     • DoH to <DOH_BASE>/<profile-id>
     • /api/profile/<id>/rules/stream (Bearer key)
       → rules_version bump → purge cache + flush OS DNS cache
     • plaintext fallback when DoH is unreachable (opt-out)
```

Component boundaries:

- **DNS hot path** never waits on SQLite: compiled policies are cached in
  memory, query records go through an async buffered logger that writes batches
  to SQLite and publishes SSE events.
- **SQLite** runs with `SetMaxOpenConns(1)`, WAL journal, and a 5 s busy
  timeout, which serializes writes cleanly for a single-instance service.
- **Static frontend** is served from `WEB_DIR` by the same binary; in production
  every request is same-origin (no CORS needed). Vite proxies to `:8080` in dev.
- **Reverse proxy** (Caddy) terminates TLS and forwards to `:8080`, including
  long-lived SSE streams. `TRUST_PROXY=1` makes the server honor
  `X-Forwarded-For` / `X-Forwarded-Host` for rate limits and CSRF origin checks.
- **Blocklists** are plain files + manifest on disk; delivery is decoupled from
  releases (cron, systemd timer, or GitHub Actions commit).

---

## 6. Tech stack

| Layer | Technology | Version / notes |
| --- | --- | --- |
| Server language | Go | module `nullroutedns/server`, `go 1.27.5` |
| DNS library | `github.com/miekg/dns` | v1.1.74 — DoH wire handling, DoT, RR construction |
| Database | SQLite via `modernc.org/sqlite` | v1.64.0 — pure Go, no cgo, WAL |
| Upstream transports | `dnsup.Pool` + `dnsup.Router` | `udp://`, `tcp://`, `tls://` (DoT, optional `?servername=`), `https://` (RFC 8484 DoH) built on `net`/`crypto/tls`/`http`; the router maps each device's DNS provider to its own pool and falls back to `UPSTREAM_DNS` when a pool is unset or does not answer (30 s cooldown) |
| Dashboard | React + TypeScript + Vite | react 19.3, vite 8.4, typescript 7.1, `@vitejs/plugin-react` 6.4 |
| Styling | Tailwind CSS v4 (`@tailwindcss/vite`) | CSS-first tokens in `src/index.css`, class-based dark mode |
| Fonts / icons | JetBrains Mono (OFL, self-hosted woff2) + inline SVG icons | no external requests |
| Client | Go, derived from uBlockDNS Client (nextdns) | module `nullroutedns/client`, `go 1.25.0`; `golang-lru`, `golang.org/x/sys`, `golang.org/x/net` |
| Aggregator | Python 3 standard library | `lists/build_lists.py` + `unittest` |
| Edge / TLS | Caddy 2 | automatic HTTPS for `<domain>` and `dns.<domain>` |
| Packaging | Docker multi-stage, Docker Compose, systemd units, GoReleaser | `Dockerfile`, `docker-compose.yml`, `deploy/`, `.github/workflows/` |
| CI | GitHub Actions | `ci.yml`, `blocklists.yml`, `client-release.yml` |

---

## 7. Core design

### 7.1 Accounts and authentication

- **Key format:** four words from an embedded 2,048-word list (44 bits), joined
  by hyphens. `auth.NormalizeKey` accepts upper case, spaces, unicode dashes
  and a legacy 16-digit numeric key; `FormatKey` renders `w1 - w2 - w3 - w4`.
- **Storage:** only `HMAC-SHA256(pepper, "nullroute-key-v1:" + normalized)` in
  `accounts.key_hash`. The pepper comes from `ACCOUNT_KEY_PEPPER` (≥ 32 hex
  chars) or is generated once at `<data dir>/key.pepper` (0600). Losing the
  pepper invalidates all account keys.
- **IDs:** account id `a` + 16 hex chars, profile id `p` + 10 hex chars.
- **Sessions:** 32 random bytes, base64url in cookie `nr_session`, `HttpOnly`,
  `SameSite=Lax`, `Secure` when `PUBLIC_URL` is `https://`, `Max-Age` =
  `SESSION_TTL_DAYS` (30). Only the SHA-256 hash of the token is stored.
- **Rate limits (in-memory, per client IP):** `POST /api/account` 20/hour;
  `POST /api/auth` 30 per 5 minutes. Exceeded → `429` with `Retry-After`.
- **Login** returns `{account_id, primary_id, profile_id, devices}`; unknown
  keys get `404 {"error":"Account not found"}`; malformed keys get
  `400 {"error":"Invalid account key format"}`.
- **Logout** deletes the session row and clears the cookie.
- **Account deletion** removes the account, devices, sessions, and query logs
  (cascade).

### 7.2 Devices (profiles)

- Limit `DEVICE_LIMIT` (default 3). Creating the first device happens with
  account creation: name `My Device`, icon `desktop`, preset `standard`,
  default lists, empty rules, `rules_version = 1`.
- Fields: `name` (1–60 characters after trimming), `icon` (12 choices: desktop, laptop, phone,
  tablet, tv, console, home, kids, browser, router, secure, other), `lists`,
  `custom_rules`, `dns_provider`, `preset_id`, `policy_modules`,
  `rules_version`, `rules_updated_at`.
- Listing is ordered by insertion (`rowid`) so "My Device" stays primary.
- A policy change through `PUT` (or the legacy profile `PUT`) stores the new
  configuration, bumps `rules_version` (monotonic: at least `now`, otherwise
  previous + 1), bumps `rules_updated_at`, invalidates the engine's compiled
  policy cache for that profile, and publishes a rules event:
  `{profile_id, account_id, rules_version, rules_updated_at, lists_changed, custom_rules_changed}`.
- `PATCH` changes only the name and icon; it does not touch `rules_version`
  and does not publish a rules event.
- The last device cannot be deleted (`409`); deleting a device removes its
  query logs.

### 7.3 Policy and the DNS decision engine

Effective lists = explicitly selected lists ∪ lists in categories pulled in by
enabled modules (`adult-content` → `adult`, `gambling` → `gambling`,
`social-apps` → `social`), in catalog order.

Custom rules are canonicalized to `||domain^` (block) or `@@||domain^` (allow);
bare domains are accepted; `#` and `!` comment lines are ignored; duplicates
removed; limit `CUSTOM_RULES_LIMIT` (1000). Rules match the domain itself and
all subdomains; list entries match the domain and all subdomains as well.

```go
// server/internal/policy/policy.go (excerpt)
// Decide evaluates a domain. Precedence: the most specific custom rule wins
// (allow wins ties), then the first enabled filter list that matches.
// matched is the list display name or "Custom rule"; it is empty when allowed.
func (c *Compiled) Decide(domain string) (blocked bool, matched string) {
	d := strings.TrimSuffix(strings.ToLower(domain), ".")
	bestLen, allow, ruleHit := -1, false, false
	for _, r := range c.Rules {
		if d != r.Domain && !strings.HasSuffix(d, "."+r.Domain) {
			continue
		}
		if len(r.Domain) > bestLen || (len(r.Domain) == bestLen && r.Allow && !allow) {
			bestLen, allow, ruleHit = len(r.Domain), r.Allow, true
		}
	}
	if ruleHit {
		if allow {
			return false, ""
		}
		return true, "Custom rule"
	}
	for _, l := range c.Lists {
		if c.catalog.Match(l.ID, d) {
			return true, l.Name
		}
	}
	return false, ""
}
```

Blocked response synthesis (`server/internal/dnssrv/engine.go`):

```go
func blockedResponse(req *dns.Msg) *dns.Msg {
	resp := new(dns.Msg)
	resp.SetReply(req)
	resp.RecursionAvailable = true
	resp.RecursionDesired = req.RecursionDesired
	if opt := req.IsEdns0(); opt != nil {
		resp.SetEdns0(1232, false)
	}
	q := req.Question[0]
	switch q.Qtype {
	case dns.TypeA:
		resp.Answer = append(resp.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
			A:   net.IPv4zero.To4(),
		})
	case dns.TypeAAAA:
		resp.Answer = append(resp.Answer, &dns.AAAA{
			Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 60},
			AAAA: net.IPv6zero,
		})
	}
	resp.Rcode = dns.RcodeSuccess // other types: NOERROR with no answers (NODATA)
	return resp
}
```

Additional engine rules:

- Unknown profile id → `REFUSED` (DoH `404` is returned by the DoH handler for
  malformed/missing profile paths).
- Non-QUERY opcode, zero/multiple questions, or non-INET class → forwarded
  unchanged without filtering.
- Forwarding failures → `SERVFAIL`; the query is logged as allowed with the
  upstream error rcode.
- Allowed queries use the upstream pool of the device's `dns_provider`.
  `dnsup.Router` sends `automatic`, empty, unknown, or unconfigured providers
  to the default pool (`UPSTREAM_DNS`); a configured provider pool is tried
  first and each of its upstreams gets up to 2.5 s to answer. When none does,
  the query falls back to the default pool and that provider pool is skipped
  for 30 s before it is probed again; the next success clears the cooldown.
  The pool state (`default`, `dedicated`, `fallback`) and the active resolver
  labels are reported by `/api/policy` for the settings panel (resolver labels
  only for signed-in accounts).
- Every handled query is recorded: domain, type, action (`blocked`/`allowed`),
  matched list name (or `Custom rule`, empty when allowed), latency (2 decimal
  ms), rcode, timestamps, account id.
- `dnsup.Pool` tries its upstreams in order and fails over on error/timeout;
  endpoints: `udp://host:53`, `tcp://host:53`, `tls://host:853` (optional
  `?servername=dns.example`), `https://host/dns-query`.

### 7.4 Query logging, SSE, and stats

- `dnssrv.Logger` batches records on a buffered channel (dropping under
  extreme backpressure rather than blocking DNS) and inserts them in
  transactions. `InsertLogs` assigns `EventID = "db-<rowid>"` so the live SSE
  event and the REST row share the same identity; the dashboard deduplicates on
  it.
- Query SSE (`GET .../stream`): account scope subscribes to `a:<account>` (all
  devices); device/profile scope subscribes to `p:<profile>`. Each event is
  `data: <QueryEntry JSON>\n\n`; a `: keepalive` comment is sent every 20 s.
- Rules SSE (`GET .../rules/stream`, profile scope only): immediately sends the
  current rules payload, then updates from the hub; 20 s keepalive.
- Stats (`GET .../stats?window=24h`): window clamped to `[1, retentionHours]`;
  24 hourly buckets, totals, block rate, per-source counts, per-type counts,
  top blocked and top allowed domains (with hourly sparkline arrays).
- Mindmap: domains in the window with counts, blocked counts, and an action
  (`blocked` / `allowed` / `mixed`).
- Domain stats (`GET .../domain/{domain}/stats`): totals, action, query types,
  block sources, average latency, first/last seen, per-device counts.
- Queries (`GET .../queries`): `limit` (default 50, max 200), keyset `cursor`,
  optional case-insensitive `search`, optional `action=blocked|allowed`, window
  ≤ retention, or an explicit `since` Unix timestamp that overrides the window.
  Returns `{entries, next_cursor}`.

### 7.5 Rules version and client cache invalidation

1. A device config change or a filter list reload calls
   `store.BumpAllRules(now)` / `UpdateDeviceConfig`, incrementing
   `rules_version` (list reload bumps all devices; config change bumps that
   device).
2. The engine invalidates the compiled policy (profile or all).
3. The API publishes a rules event on the hub for each affected profile.
4. The client keeps an SSE connection to `/api/profile/<id>/rules/stream` with
   `Authorization: Bearer <account key>`; on a higher `rules_version`, it
   purges its 4096-entry LRU answer cache and flushes the OS DNS cache
   (debounced 2 s).
5. The dashboard polls `rules/version` only in Settings display; real-time
   updates arrive via SSE.

### 7.6 HTTP surface, static serving, and security middleware

Middleware order: `securityHeaders` → `csrfGuard` → `accessLog` → handler
(`core` dispatches DoH-host requests first).

- **Security headers:** `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`,
  `Permissions-Policy: camera=(), microphone=(), geolocation=()`,
  `Strict-Transport-Security` when `PUBLIC_URL` is HTTPS, and a strict
  same-origin CSP: `default-src 'self'; script-src 'self'; style-src 'self'
  'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self';
  object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors
  'none'` (CSP is skipped for DoH endpoints).
- **CSRF:** state-changing `/api/*` requests with an `Origin` header must match
  the request `Host`, the first `X-Forwarded-Host` when `TRUST_PROXY=1`, or the
  `PUBLIC_URL` host+scheme. Otherwise `403 Cross-origin request rejected`.
- **Access log:** one line per `/api/*` request except `/api/health` and SSE
  streams. Client IPs are not logged, and domain names in `/domain/<name>/...`
  paths are replaced with `{domain}` before logging.
- **Static SPA:** files from `WEB_DIR`; `/assets/*` immutable one year;
  extension-less unknown paths and `/filters`, `/privacy`, `/terms` fall back
  to `index.html`; dotfile paths blocked; missing build (or server-only deploy)
  shows a short "API is running, build the dashboard" message instead of
  failing.
- **DoH hosts:** requests whose `Host` is in `DOH_HOSTS` are routed before the
  normal mux: `/` returns a plain-text hint, `/<profile>` is DoH, anything
  deeper is 404.
- **Installers:** `/install.sh` (`text/x-shellscript`) and `/install.ps1`
  (`text/plain`) are rendered from embedded templates with
  `__RELEASE_REPO__`, `__DOH_BASE__`, `__API_BASE__`, `__LATEST_VERSION__`
  substituted; repo names are sanitized to `owner/name`.

---

## 8. Data model and API reference

### 8.1 SQLite schema

```sql
accounts(id TEXT PK, key_hash TEXT UNIQUE, created_at INT, last_seen_at INT, last_login_at INT)
sessions(token_hash TEXT PK, account_id TEXT REFERENCES accounts ON DELETE CASCADE, created_at INT, expires_at INT)
devices(id TEXT PK, account_id TEXT REFERENCES accounts ON DELETE CASCADE, name TEXT, icon TEXT,
        created_at INT, lists TEXT /*JSON []*/, custom_rules TEXT, dns_provider TEXT,
        preset_id TEXT, policy_modules TEXT /*JSON map*/, rules_version INT, rules_updated_at INT)
query_logs(id INTEGER PK AUTOINCREMENT, profile_id TEXT, account_id TEXT, domain TEXT, query_type TEXT,
           action TEXT, matched_list TEXT, latency_ms REAL, rcode INT, ts INT)
daily_stats(day TEXT PK, total INT, blocked INT)
meta(key TEXT PK, value INT)
-- indexes: sessions(account_id), devices(account_id),
--          query_logs(profile_id, ts), query_logs(account_id, ts), query_logs(profile_id, domain, ts)
```

- DSN: `file:<path>?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)`.
- `daily_stats` holds aggregate daily proof counters; rows older than 100 days
  are removed.
- Sessions: 30-day TTL, cleaned when expired.
- No IP addresses, user agents, emails, or tokens are stored in clear text.

### 8.2 HTTP API

Auth column: **P** public, **S** session cookie for the owning account, **B**
`Authorization: Bearer <account key>` (profile aliases/rules stream), **S/B**
either.

| Method & path | Auth | Purpose |
| --- | --- | --- |
| `GET /healthz`, `GET /api/health` | P | `{status, time, uptime_seconds}`; `503` if the DB ping fails |
| `GET /api/config` | P | Brand, URLs, limits, DoH hosts, dot enabled, installer URLs |
| `GET /api/lists` | P | Catalog + `updated_at`, `total_domains`, `stale` (> 72 h) |
| `GET /api/policy` | P | Presets, modules, DNS providers, limits |
| `GET /api/public/proof` | P | 90-day blocked queries (formatted label), total accounts, health |
| `GET /client/version` | P | Configured client version (plain text) or `404` |
| `GET /install.sh`, `GET /install.ps1` | P | Rendered installers |
| `POST /api/account` | P | Create account + first device + session → `201 {account_id, device_id, profile_id, token, created_at}` |
| `POST /api/auth` | P | `{token}` → `200 {account_id, primary_id, profile_id, devices}` + session cookie |
| `POST /api/logout` | P | Delete session, clear cookie → `204` |
| `DELETE /api/account/{accountID}` | S | Delete account and all data → `204` |
| `GET /api/account/{accountID}/devices` | S | List devices (insertion order) |
| `POST /api/account/{accountID}/devices` | S | `{name, icon}` → `201` device (409 at limit) |
| `PATCH /api/account/{accountID}/device/{deviceID}` | S | Rename / re-icon |
| `PUT /api/account/{accountID}/device/{deviceID}` | S | Replace policy config (`lists`, `custom_rules`, `preset_id`, `policy_modules`, `dns_provider`) |
| `DELETE /api/account/{accountID}/device/{deviceID}` | S | Delete device + its logs (409 if last) |
| `GET /api/account/{accountID}/device/{deviceID}/apple-profile` | S | `.mobileconfig` DoH profile (device scope) |
| `DELETE /api/account/{accountID}/queries[?device=]` | S | Clear account or one device history |
| `DELETE /api/account/{accountID}/device/{deviceID}/queries` | S | Clear device history |
| `DELETE /api/profile/{profileID}/queries` | S/B | Legacy alias |
| `GET /api/profile/{profileID}`, `PUT /api/profile/{profileID}` | S/B | Legacy single-profile read / config replace |
| `GET .../stats?window=24h` | scope | Stats JSON (see 7.4) |
| `GET .../queries?limit=&cursor=&search=&action=&window=&since=` | scope | Query page `{entries, next_cursor}`; `limit` 1–200 (default 50); `since` (Unix seconds) overrides `window` |
| `GET .../stream` | scope | SSE query events (`data: QueryEntry`) |
| `GET .../mindmap?window=24h` | scope | Domain map for the window |
| `GET .../rules/version` | scope | `{profile_id, rules_version, rules_updated_at}` (device scope) |
| `GET .../rules/stream` | scope (Bearer for profile) | SSE rules events (device scope; immediate snapshot first) |
| `GET .../domain/{domain}/stats?window=` (alias `/map`) | scope | Domain stats |
| `GET\|POST /dns-query/{profileID}` | P (profile id is the capability) | DoH (RFC 8484): `POST` body `application/dns-message`; `GET ?dns=<base64url>` |
| `GET\|POST /{profileID}` on `DOH_HOSTS` | P | DoH on the dedicated DNS hostname |

DoH errors: `400` invalid profile id, missing/malformed query, or a request
marked as a response; `404` unknown profile; `413` body over 65,535 bytes; `415`
wrong POST `Content-Type`; `405` any other method. DoH responses carry
`Content-Type: application/dns-message`, `Cache-Control: no-store`.

`scope` is one of `/api/account/{accountID}` (account-wide), 
`/api/account/{accountID}/device/{deviceID}` (device), or `/api/profile/{profileID}`
(legacy, resolves to one device; requires Bearer key or owning session).

SSE format: standard `text/event-stream`, `Cache-Control: no-cache, no-transform`,
`X-Accel-Buffering: no`, unnamed `data:` messages, `: keepalive` comments every
20 seconds.

---

## 9. Go structs and configuration snippets

### 9.1 Client configuration (real structs from `client/`)

**Build-time defaults** — `client/internal/core/config.go`:

```go
package core

var (
	// DefaultDoHServer and DefaultAPIServer can be overridden at build time:
	//   -ldflags "-X nullroutedns/client/internal/core.DefaultDoHServer=https://dns.example.com"
	DefaultDoHServer = "https://dns.nullroute.example"
	DefaultAPIServer = "https://nullroute.example"
)

const (
	ServiceName = "nullroutedns"

	LocalDNSIP     = "127.0.0.1"
	LocalDNSAddr   = LocalDNSIP + ":53"
	LocalDNSAddrV6 = "[::1]:53"

	// ProbeDomain is resolved to check that a DNS path answers at all. It is
	// IANA-reserved, so no filter list blocks it and no provider branding leaks
	// into the lookup.
	ProbeDomain = "example.com"
)
```

**Persisted install state** — `client/internal/state/install_state_store.go`:

```go
type InstallState struct {
	ProfileID string `json:"profile_id"`
	DoHServer string `json:"doh_server,omitempty"`
	APIServer string `json:"api_server,omitempty"`
}
```

Stored as `install_state.json` in the state directory (`/etc/nullroutedns` on
Unix, `%ProgramData%\nullroutedns` on Windows, owner/admin-only). The account
token is stored separately as `<profile-id>.token` in the same directory
(written atomically via temp file + rename, 0600).

**Install/manifest state passed to the service** (CLI flags map to this shape):

```go
// Logical client configuration assembled by `nullroutedns install` / `run`
// from flags, install_state.json, the persisted token, and environment.
type ClientConfig struct {
	ProfileID   string // validated: [A-Za-z0-9_-]+, no leading '-'
	DoHServer   string // base URL; client calls <DoHServer>/<ProfileID>
	APIServer   string // dashboard/API base; must be HTTPS except loopback
	AccountKey  string // Bearer token for /api/profile/<id>/rules/stream; optional
	LocalAddrV4 string // default "127.0.0.1:53"
	LocalAddrV6 string // default "[::1]:53"
	CacheSize   int    // default 4096 entries
	NoPlaintext bool   // true when NULLROUTE_NO_PLAINTEXT_FALLBACK=1 (fail closed)
	NoAutoUpdate bool // true when NULLROUTE_NO_AUTOUPDATE=1
	QueryLog    bool   // true when NULLROUTE_QUERY_LOG=1 (domains in service log)
}
```

(The first three fields are persisted in `InstallState`; the rest come from
constants and environment variables.)

**CLI surface** (`client/README.md`):

```text
nullroutedns install   -profile <profile-id> [-server <doh-base>] [-api-server <api-base>] [-token-file <path>]
nullroutedns uninstall
nullroutedns start | stop | run | upgrade | status [-json] | wait-ready | version
```

**Environment variables:** `NULLROUTE_DOH_SERVER`, `NULLROUTE_API_SERVER`,
`NULLROUTE_ACCOUNT_TOKEN`, `NULLROUTE_NO_PLAINTEXT_FALLBACK=1`,
`NULLROUTE_NO_AUTOUPDATE=1`, `NULLROUTE_QUERY_LOG=1`.

**Installer template placeholders** (`client/install.sh`, `client/install.ps1`,
copied to `server/internal/api/install/*.tmpl`): `__RELEASE_REPO__`,
`__DOH_BASE__`, `__API_BASE__`, `__LATEST_VERSION__`. The server fills them at
request time.

### 9.2 Server configuration (real struct from `server/internal/config/config.go`)

```go
type Config struct {
	Brand               string        // BRAND_NAME (default "NullRoute DNS")
	ListenAddr          string        // LISTEN_ADDR (":8080")
	DBPath              string        // DATABASE_PATH ("./data/nullroutedns.db")
	ListsDir            string        // LISTS_DIR ("./lists/dist")
	WebDir              string        // WEB_DIR ("./web/dist")
	PublicURL           string        // PUBLIC_URL ("http://localhost:8080")
	DoHBaseURL          string        // DOH_BASE_URL (default PUBLIC_URL + "/dns-query")
	DoTHostnameSuffix   string        // DOT_HOSTNAME_SUFFIX ("dns.nullroute.example")
	DoHHosts            []string      // DOH_HOSTS (comma separated)
	ReleaseRepo         string        // RELEASE_REPO ("your-org/nullroutedns")
	LatestClientVersion string        // CLIENT_LATEST_VERSION ("")
	DotListen           string        // DOT_LISTEN ("" = disabled, e.g. ":853")
	DotCertFile         string        // DOT_CERT_FILE
	DotKeyFile          string        // DOT_KEY_FILE
	Upstreams           []string      // UPSTREAM_DNS (default udp://9.9.9.9:53,udp://1.1.1.1:53)
	ProviderUpstreams   map[string][]string // UPSTREAM_DNS_{PRIVACY,SECURITY,PERFORMANCE,FILTERING}; absent = fall back to Upstreams
	KeyPepper           []byte        // ACCOUNT_KEY_PEPPER or <data dir>/key.pepper
	QueryRetentionHours int           // QUERY_RETENTION_HOURS (24, clamped 1..2160)
	SessionTTLDays      int           // SESSION_TTL_DAYS (30)
	DeviceLimit         int           // DEVICE_LIMIT (3)
	CustomRulesLimit    int           // CUSTOM_RULES_LIMIT (1000)
	TrustProxy          bool          // TRUST_PROXY=1
	SecureCookies       bool          // derived: PUBLIC_URL starts with https://
	ReloadInterval      time.Duration // LISTS_RELOAD_INTERVAL (2m)
}
```

`config.Load()` applies defaults and validation: upstreams must be non-empty,
`PUBLIC_URL`/`DOH_BASE_URL` must be absolute http(s), `LISTS_DIR` non-empty,
the database directory is created (0700), and the key pepper is loaded or
generated. `ProviderUpstreams` gets one entry per provider whose
`UPSTREAM_DNS_<PROVIDER>` variable holds a target list (the four ids live in
`internal/providers`); an unset/empty variable or `none` leaves the provider
out so it falls back to `Upstreams`. `dnsup.NewRouter` parses every pool at
startup and fails on an invalid target.

### 9.3 Policy compiled snapshot

```go
type Compiled struct {
	ProfileID string
	AccountID string
	Version   int64
	Lists     []ListRef // ordered IDs + display names actually applied
	Rules     []Rule    // {Domain string; Allow bool}
	catalog   *lists.Catalog
}

type Rule struct {
	Domain string `json:"domain"`
	Allow  bool   `json:"allow"`
}
```

Rule text accepted: `example.com`, `||example.com^`, `@@||example.com^`;
`*.` prefix and trailing dot are tolerated; comments start with `#` or `!`.

---

## 10. Login and signup: HTML and CSS structure

### 10.1 Flow

- `/` renders the landing page. "Create Account" (or `?signup=1`) calls
  `POST /api/account`. The response is held in `sessionStorage`
  (`nullroute_pending_create`) and the app shows **Your Account Key**.
- The user must re-enter the four words (or four digit groups) and tick
  **I saved my account key somewhere safe** before **Continue to Dashboard**
  becomes enabled. That confirms the key was saved and clears the pending
  creation.
- `/?login=1` (or "Sign in") shows **Enter Your Account Key**. Four boxes accept
  words or digits; pasting `word1-word2-word3-word4` or `1234 5678 ...` fills all
  boxes. A wrong key shows `role="alert"` ("Account not found").
- Authenticated state in `localStorage`: `nullroute_account`,
  `nullroute_profile`, `nullroute_primary_device`,
  `nullroute_display_token`, `nullroute_setup_seen`, `nullroute_device_count`;
  theme in `nullroute-theme`. The session itself lives only in the HttpOnly
  cookie.

### 10.2 HTML skeleton

`AuthShell` wraps every auth page. Equivalent static HTML for the key page:

```html
<div class="relative flex min-h-dvh flex-col bg-background">
  <!-- decorative grid background -->
  <div aria-hidden="true" class="bg-grid mask-fade-center pointer-events-none absolute inset-0 opacity-60"></div>

  <header class="relative z-10 flex items-center justify-between px-4 py-4 sm:px-8">
    <a href="/" aria-label="NullRoute DNS home"><!-- logo mark + wordmark --></a>
    <button type="button" aria-label="Switch to dark theme"><!-- sun/moon icon --></button>
  </header>

  <main class="relative z-10 flex flex-1 items-start justify-center px-4 pb-12 pt-4 sm:items-center sm:pt-0">
    <div class="w-full max-w-xl">
      <section class="rounded-xs border border-border bg-card p-6 shadow-sm sm:p-8">

        <!-- ── Your Account Key (signup confirmation) ─────────────────── -->
        <div class="flex flex-wrap items-center gap-2">
          <span class="inline-flex h-9 w-9 items-center justify-center rounded-xs border border-border bg-surface text-primary">
            <!-- key icon -->
          </span>
          <span class="inline-flex items-center rounded-xs border px-2 py-0.5 text-[10px] font-bold uppercase tracking-widest">Account created</span>
        </div>

        <h1 class="mt-4 text-2xl font-extrabold tracking-tight">Your Account Key</h1>
        <p class="mt-2 text-[12.5px] leading-relaxed text-muted-foreground">
          This key is the only way to sign in to your account. There is no email or password, and
          we cannot recover it for you.
        </p>

        <!-- word tiles: 2 columns on mobile, 4 on ≥640px -->
        <div class="mt-5 grid grid-cols-2 gap-2 sm:grid-cols-4" aria-label="Your account key">
          <div class="rounded-xs border border-border bg-surface px-2 py-2.5 text-center">
            <span class="block text-[9px] font-bold uppercase tracking-widest text-muted-foreground">Word 1</span>
            <span class="mt-0.5 block break-all text-[14px] font-bold leading-snug sm:text-[15px]">mouse</span>
          </div>
          <!-- Word 2 … Word 4 -->
        </div>

        <div class="mt-3 flex flex-col gap-2 sm:flex-row">
          <button type="button" aria-label="Copy account key" class="inline-flex h-10 w-full items-center justify-center gap-2 rounded-xs bg-primary px-4 text-sm font-semibold text-primary-foreground sm:flex-1">Copy key</button>
          <button type="button" class="inline-flex h-10 w-full items-center justify-center gap-2 rounded-xs border border-border bg-card px-4 text-sm font-semibold sm:flex-1">Save as file</button>
        </div>

        <p class="mt-3 flex items-start gap-2 rounded-xs border border-border bg-surface px-3 py-2.5 text-[11.5px] leading-relaxed text-muted-foreground">
          <!-- warning icon -->
          Treat it like a password. Store it in a password manager or print the file. We only keep
          a one-way hash of the key.
        </p>

        <div class="my-6 h-px bg-border"></div>

        <!-- confirmation form -->
        <form>
          <h2 class="text-sm font-bold">Confirm you saved it</h2>
          <p class="mt-1 text-[12px] leading-relaxed text-muted-foreground">Enter the four words in order to continue.</p>

          <div class="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4" role="group" aria-label="Confirm account key, four parts">
            <input class="h-11 rounded-xs border border-border bg-card px-3 text-center text-sm font-semibold uppercase" aria-label="Confirm account key part 1 of 4" placeholder="Word 1" autocomplete="off" autocapitalize="none" spellcheck="false">
            <!-- parts 2–4; first invalid box gets a destructive border -->
          </div>

          <div class="mt-2 min-h-[22px]">
            <!-- shown only on mismatch -->
            <p role="alert" class="flex items-start gap-1.5 text-[11.5px] text-destructive">That doesn't match your key. Check each word and try again.</p>
          </div>

          <label class="mt-2 flex cursor-pointer items-start gap-2.5 text-[12.5px]" for="confirm-saved">
            <input id="confirm-saved" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0 cursor-pointer rounded-xs">
            <span>I saved my account key somewhere safe.</span>
          </label>

          <button type="submit" disabled class="mt-5 inline-flex h-10 w-full items-center justify-center gap-2 rounded-xs bg-primary px-4 text-sm font-semibold text-primary-foreground disabled:opacity-50">
            Continue to Dashboard
          </button>
        </form>

        <div class="mt-4 text-center">
          <button type="button" class="text-[11.5px] text-muted-foreground underline decoration-border underline-offset-4">Start over with a different account</button>
        </div>
      </section>
    </div>
  </main>

  <footer class="relative z-10 px-4 py-5 text-center text-[11px] text-muted-foreground">
    No email. No password. No third-party tracking.
  </footer>
</div>
```

The login page uses the same shell and a single `<form>` containing the
four-box group (`aria-label="Account key part N of 4"`, placeholders `Word 1` …
`Word 4`), an error line with `role="alert"`, a primary **Continue** button
(with loading spinner state), an "or" divider, a secondary **Create a New
Account** button, the lost-key note ("Lost your key? Without it an account
cannot be recovered — create a new account instead."), and a **Back to home**
link. First empty box is auto-focused.

### 10.3 CSS design tokens

Tailwind v4 with CSS variables in `web/src/index.css`; class-based dark mode
(`@custom-variant dark (&:where(.dark, .dark *))`). Theme is applied by
`public/theme-init.js` before first paint from `localStorage["nullroute-theme"]`.

| Token | Light | Dark | Used for |
| --- | --- | --- | --- |
| `--background` | `oklch(98.5% 0 0)` | `oklch(14.5% 0 0)` | page background |
| `--surface-alt` (`bg-surface`) | `oklch(96.8% 0 0)` | `oklch(17.5% 0 0)` | inset panels, key tiles |
| `--card` | `oklch(100% 0 0)` | `oklch(17.5% 0 0)` | cards, dialogs, inputs |
| `--foreground` | `oklch(14.5% 0 0)` | `oklch(92.5% 0 0)` | primary text |
| `--primary` | `oklch(45% 0.18 25)` (crimson) | `oklch(66% 0.17 25)` | brand, primary buttons, focus ring |
| `--primary-foreground` | `oklch(98.5% 0 0)` | `oklch(14.5% 0 0)` | text on primary |
| `--border` | `oklch(88% 0 0)` | `oklch(28% 0 0)` | 1px borders, dividers |
| `--muted` / `--muted-foreground` | `oklch(94.2% 0 0)` / `oklch(45% 0 0)` | `oklch(22.5% 0 0)` / `oklch(62% 0 0)` | secondary text |
| `--destructive` | `oklch(57.7% 0.245 27.325)` | `oklch(66% 0.2 25)` | errors, blocked accents |
| `--success` / `--warning` | `oklch(48% 0.16 150)` / `oklch(65% 0.17 75)` | `oklch(68% 0.15 150)` / `oklch(76% 0.15 75)` | allowed / warnings |
| `--ring` | `oklch(45% 0.18 25)` | `oklch(66% 0.17 25)` | 2px focus-visible outline |
| `--grid-line` | `oklch(90.5% 0 0)` | `oklch(23.5% 0 0)` | `.bg-grid` decorative grid |
| `--radius` | `0.125rem` | — | sharp, technical corners (`rounded-xs`) |

Typography: JetBrains Mono for everything (400/500/600/700/800 woff2,
`font-display: swap`), body 14px / 1.55, headings tight tracking, labels 9–10px
bold uppercase with wide tracking. `::selection` uses primary colors;
`input[type=checkbox|radio] { accent-color: var(--primary) }`.

### 10.4 Accessibility and interaction details

- Each key box has `aria-label="… part N of 4"`, `autocomplete="off"`,
  `autocapitalize="none"`, `spellcheck="false"`; input is sanitized to lowercase
  letters/digits per box and limited to 20 chars.
- Space, `-`, or `Tab` moves to the next box; Backspace on an empty box moves
  back; four digits auto-advance; paste distributes words or 16 digits.
- Invalid boxes get `aria-invalid="true"` and a destructive border; error text
  uses `role="alert"`; the submit button is disabled until all four boxes are
  filled and (on signup) the checkbox is ticked.
- Focus-visible outline is a 2px ring with 2px offset; all interactive targets
  are real `<button>`/`<a>`/`<input>` elements with labels.
- Copy buttons announce "Copied" briefly; theme toggle exposes its action via
  `aria-label`.

---

## 11. Data flows

### 11.1 Signup and login

```text
Signup
  Browser ──POST /api/account──► api.handleCreateAccount
                                   rate limit 20/h/IP
                                   generate 4-word key, account id, profile id
                                   store HMAC(pepper, key) + device (defaults)
                                   create session → Set-Cookie nr_session
  Browser ◄──201 {account_id, profile_id, token}──┘
  key shown in sessionStorage; user re-enters + ticks confirm
  → localStorage account/profile/primary_device/display_token; pending cleared

Login
  Browser ──POST /api/auth {token}──► normalize → HMAC lookup → 404/400/429
                                      create session → Set-Cookie
  Browser ◄──200 {account_id, primary_id, profile_id, devices}──┘

Logout: POST /api/logout → delete session hash → clear cookie (204)
```

### 11.2 DoH query lifecycle

```text
client/browser ──DoH (POST wire / GET ?dns=)──► api core
  host ∈ DOH_HOSTS → /<profile>; else /dns-query/<profile>
  → dnssrv.Engine.Handle(ctx, profile, msg)
      ResolveProfile (policy cache; compile from device + catalog on miss)
      invalid profile → REFUSED
      Decide(domain):
        custom rules (most specific; allow wins ties) → "Custom rule"
        else first matching enabled list → list name
      blocked → A 0.0.0.0 | AAAA :: | otherwise NOERROR/NODATA, TTL 60
      allowed → dnsup.Pool.Exchange (UDP/TCP/DoT/DoH failover) → SERVFAIL on error
      record → async Logger → batch insert query_logs → hub.PublishQueries
                                                       ├─ SSE .../stream → dashboard
                                                       └─ stats/mindmap refetch (1.2s debounce)
```

### 11.3 Live dashboard updates

- On mount, the dashboard loads config/lists/policy once, then devices, stats,
  mindmap, queries, and opens `EventSource(/api/account/{id}/stream)`.
- Each SSE query event is filtered client-side by the active search/action,
  deduplicated by `event_id`, and prepended. A 1.2 s debounced refresh reloads
  stats and mindmap.
- If SSE errors, the UI marks live=false and polls stats/mindmap/queries every
  10 s until EventSource reconnects.
- Relative timestamps refresh every 5 s; chart tooltips show total/blocked per
  hour; clicking a domain pill or query row opens the domain modal.

### 11.4 Policy change → client cache flush

```text
Dashboard PUT/PATCH device config
  → store.UpdateDeviceConfig: recompute preset/list rules, rules_version++ (if changed)
  → engine.InvalidateProfile(id)
  → hub.PublishRules(id, {rules_version, lists_changed, custom_rules_changed, …})

Client (service mode)
  GET /api/profile/<id>/rules/stream   Authorization: Bearer <account key>
  receives event with higher rules_version
  → purge LRU answer cache (4096)
  → flush OS DNS cache (debounced 2 s; e.g. resolvectl flush-caches / dscacheutil /
    ipconfig /flushdns)
  → next query compiles against new rules
```

### 11.5 Daily blocklist refresh → hot reload

```text
GitHub Action (03:17 UTC)  or  systemd timer → scripts/update-lists.sh  or  cron
  → lists/build_lists.py: fetch sources → parse → normalize → dedupe → sort
  → atomic write of *.domains + manifest.json (keeps old data if a write fails)
  → commit lists/dist (Action) / SIGHUP nullroutedns (timer, when systemd exists)

Server
  every LISTS_RELOAD_INTERVAL (2m): ReloadIfChanged() (manifest/files mtime/size)
  or SIGHUP: Reload() (forced)
  → engine.InvalidateAll()
  → store.BumpAllRules(now) → rules_version++ for every device
  → hub.PublishRules for each device (lists_changed=true)
  → clients purge caches; dashboards show updated list counts on next load
```

### 11.6 Housekeeping

Runs once at startup and every 10 minutes:

- delete `query_logs` older than `QUERY_RETENTION_HOURS` (default 24);
- delete expired sessions;
- delete `daily_stats` older than 100 days;
- delete accounts that were created but never used: created more than 30 days
  ago, never signed in (`last_login_at = 0`), no activity since creation
  (`last_seen_at = created_at`), no query logs, and exactly one unchanged
  device (`rules_version = 1`, same creation time).

All deletions cascade by foreign keys; the logger flushes pending records on
shutdown.

---

## 12. Blocklist aggregation

### 12.1 Sources

`lists/sources.json` defines 16 lists; each entry carries `id`, `name`,
`description`, `category`, `audience`, `source_type` (`domains`, `hosts`,
`adblock`), `url`, `project_url`, `license`, optional `warning`, `default`, and
the seed file name.

| ID | Name | Category | Source type | Default |
| --- | --- | --- | --- | --- |
| `oisd-big` | OISD Big | ads | domains | **yes** |
| `oisd-small` | OISD Lite | ads | domains | |
| `hagezi-tif` | HaGeZi TIF Mini | malware | domains | **yes** |
| `hagezi-pro` | HaGeZi Multi PRO | ads | domains | |
| `stevenblack-unified` | StevenBlack Unified | ads | hosts | |
| `firebog-adguard` | AdGuard DNS filter | ads | domains | |
| `firebog-easyprivacy` | EasyPrivacy | privacy | domains | |
| `firebog-prigent-ads` | Prigent Ads | ads | domains | |
| `firebog-prigent-malware` | Prigent Malware | malware | domains | |
| `firebog-admiral` | Admiral | ads | domains | |
| `anti-ad` | Anti-AD | ads | domains | |
| `hagezi-nsfw` | HaGeZi NSFW | adult | domains | |
| `hagezi-gambling` | HaGeZi Gambling | gambling | domains | |
| `hagezi-social` | HaGeZi Social Networks | social | domains | |
| `stevenblack-fakenews` | StevenBlack Fake News | fakenews | hosts | |
| `easylist` | EasyList (domain rules) | ads | adblock | |

Presets are derived from this metadata, so list updates propagate without a
server release:

- **Standard** = lists flagged `default: true`.
- **Family** = Standard + general-audience lists in `ads`, `privacy`, `malware`.
- **Strict** = every list.
- **Modules**: `adult-content` → category `adult`; `gambling` → `gambling`;
  `social-apps` → `social`.

### 12.2 Parsing and normalization

- **hosts**: `0.0.0.0 domain` / `127.0.0.1 domain` lines; ignore localhost
  names and bare IPs.
- **domains**: plain domain or wildcard `*.domain` / `||domain^` forms.
- **adblock**: only whole-domain rules `||domain^` (and `@@||domain^` skipped);
  options, paths, element-hiding, and regex rules are ignored.
- Output: lowercase ASCII (punycode) domains, validated labels, sorted, unique;
  one domain per line in `<id>.domains`.
- `manifest.json`: `{version: 1, updated_at: RFC3339 UTC, lists: [{…metadata,
  file, domains, sha256}]}`.

`lists/build_lists.py` flags: `--dist DIR` (default `lists/dist`), `--seed`
(use `lists/seed/*.txt` instead of network), `--only id,id` (subset),
`--allow-partial` (skip failed downloads instead of aborting), `--timeout`,
`--workers`. Without `--allow-partial`, any download failure exits non-zero and
leaves the existing `dist` untouched; manifest and files are written atomically
(temp + rename).

### 12.3 Local commands

```sh
# Full refresh from the network (keeps going if individual sources fail)
python3 lists/build_lists.py --dist lists/dist --allow-partial --timeout 60 --workers 8

# Offline seed catalog (small; used for tests and first boot)
python3 lists/build_lists.py --dist lists/dist --seed

# Subset
python3 lists/build_lists.py --dist lists/dist --only oisd-big,hagezi-tif,stevenblack-unified,anti-ad,firebog-adguard,easylist

# Unit tests
python3 -m unittest discover -s lists/tests -v
```

Observed full-subset build (six major lists, network fetch): ~810,000 unique
entries in about 8 seconds (OISD Big 219k, HaGeZi TIF 130k, StevenBlack 86k,
Firebog AdGuard 209k, Anti-AD 113k, EasyList 52k whole-domain rules).

### 12.4 Daily automation

**GitHub Action** (`.github/workflows/blocklists.yml`): cron `17 3 * * *` UTC +
manual `workflow_dispatch`; runs unit tests, rebuilds with `--allow-partial`,
validates manifest and files (sorted, unique, count match, defaults non-empty),
commits `lists/dist` if changed, pushes. Deployments that pull the repo (or
bind-mount `lists/dist`) receive the update automatically.

**systemd timer** (`deploy/lists-update.timer` + `.service`): runs
`scripts/update-lists.sh /opt/nullroutedns/lists/dist` daily at 03:17 UTC with
a 5-minute random delay. The script rebuilds lists and runs
`systemctl reload nullroutedns` when systemd is available. The server unit maps
reload to `SIGHUP`; reload fails are harmless because the periodic
`ReloadIfChanged` check picks up changes anyway.

**cron** equivalent:

```cron
17 3 * * * nullroute /opt/nullroutedns/scripts/update-lists.sh /opt/nullroutedns/lists/dist >/dev/null 2>&1
```

**Docker Compose:** `./lists/dist` is bind-mounted read-only at
`/app/lists/dist`, so running `scripts/update-lists.sh` on the host (or pulling
the repo) refreshes the running server within 2 minutes without rebuilding the
image.

### 12.5 Serving and reload semantics

- `lists.Store` loads `manifest.json` and each `*.domains` file into memory sets
  with subdomain matching (`Match(id, domain)` walks parent labels).
- A snapshot is swapped atomically for readers; the DNS hot path always sees a
  consistent catalog.
- `ReloadIfChanged` compares manifest modification time/size and skips
  unchanged catalogs; a forced reload (SIGHUP) reloads regardless.
- After a successful reload: invalidate all compiled policies, bump all
  `rules_version`, publish rules events, log counts.
- `/api/lists` marks `stale: true` when `updated_at` is older than 72 hours.

---

## 13. Deployment guide (step by step)

### 13.1 Prerequisites and DNS

1. A host with a public IPv4 (and optionally IPv6) address and ports 80/443
   open; a small VPS, free-tier VM, or home server is enough.
2. A domain you control; create DNS records:
   - `A`/`AAAA` for `example.com` (dashboard + API) → host
   - `A`/`AAAA` for `dns.example.com` (dedicated DoH host) → host
   - For DoT (`DOT_LISTEN=:853`): `A`/`AAAA` for `*.dns.example.com` → host
3. Software: Docker + Docker Compose plugin (Option A), or Go 1.27+, Node 24+,
   Python 3 + Caddy 2 (Option B). Local build needs internet access to fetch
   Go modules and npm packages.

### 13.2 Option A — Docker Compose + Caddy (recommended)

```sh
git clone https://github.com/your-org/nullroutedns.git
cd nullroutedns
cp .env.example .env
```

Edit `.env` (example values):

```ini
BRAND_NAME=NullRoute DNS
DOMAIN=example.com
PUBLIC_URL=https://example.com
DOH_BASE_URL=https://dns.example.com/dns-query
DOH_HOSTS=dns.example.com
TRUST_PROXY=1
RELEASE_REPO=your-org/nullroutedns
CLIENT_LATEST_VERSION=v0.1.0
# Optional, recommended: openssl rand -hex 32
ACCOUNT_KEY_PEPPER=<64 hex chars>
UPSTREAM_DNS=udp://9.9.9.9:53,udp://1.1.1.1:53
# Provider pools (unset/none = fall back to UPSTREAM_DNS); reference pools as in .env.example:
UPSTREAM_DNS_PRIVACY=udp://1.1.1.1:53,udp://9.9.9.9:53
UPSTREAM_DNS_SECURITY=udp://9.9.9.9:53,udp://94.140.14.14:53
UPSTREAM_DNS_PERFORMANCE=udp://1.1.1.1:53,udp://8.8.8.8:53
UPSTREAM_DNS_FILTERING=udp://94.140.14.14:53,udp://1.1.1.3:53
```

Notes:

- With `DOH_HOSTS=dns.example.com`, that host serves DoH at both
  `/dns-query/<profile>` and `/<profile>`, so the `DOH_BASE_URL` above works for
  every client, installer, and Apple profile.
- Optional DNS-over-TLS with Compose: obtain a certificate for `dns.example.com`
  (and `*.dns.example.com`), place `dot.crt` and `dot.key` in `./certs`,
  uncomment the `853:853/tcp` port and `./certs:/certs:ro` volume in
  `docker-compose.yml`, and set `DOT_LISTEN=:853`, `DOT_CERT_FILE=/certs/dot.crt`,
  `DOT_KEY_FILE=/certs/dot.key`, `DOT_HOSTNAME_SUFFIX=dns.example.com`.
- If you serve everything on one hostname and skip the `dns.` subdomain, leave
  `DOH_HOSTS` empty and set `DOH_BASE_URL=https://example.com/dns-query`.
  `deploy/Caddyfile` proxies both `{$DOMAIN}` and `dns.{$DOMAIN}` (for example
  `example.com` and `dns.example.com`); create both DNS records. When only the
  main name resolves (for example some free DuckDNS names), set
  `CADDYFILE=./deploy/Caddyfile.single` in `.env` to proxy `{$DOMAIN}` only.
- `ACCOUNT_KEY_PEPPER` is written into the environment; if omitted, a random
  secret is generated in the `nullroute-data` volume at `/data/key.pepper`.
  Back it up either way.

Start:

```sh
docker compose --profile caddy up -d --build
docker compose ps
docker compose logs -f app
```

Caddy obtains and renews Let's Encrypt certificates automatically for `DOMAIN`
and `dns.DOMAIN`.

Load real blocklists (the image ships the small seed catalog). Either bind-mount
is already active, so run on the host and wait ≤ 2 minutes:

```sh
python3 lists/build_lists.py --dist lists/dist --allow-partial
```

or run inside a one-off container if Python is not on the host:

```sh
docker run --rm -v "$PWD/lists:/lists" -w /lists python:3.12-slim \
  python build_lists.py --dist dist --allow-partial
```

(Without the `caddy` profile, the app is published only on
`127.0.0.1:8080`; put your own reverse proxy in front, or change the port
mapping for local testing and set `PUBLIC_URL=http://localhost:8080`,
`TRUST_PROXY=0`.)

Verify:

```sh
curl -fsS https://example.com/healthz
curl -fsS https://example.com/api/config
curl -fsS https://example.com/api/public/proof
curl -fsS https://example.com/api/lists | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["total_domains"], d["stale"])'
```

### 13.3 Option B — bare metal with systemd + Caddy

1. **Build artifacts** (on the host or in CI):

   ```sh
   # Dashboard
   cd web && npm ci && npm run build && cd ..
   # Server binary
   cd server && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
     -o bin/nullroutedns-server ./cmd/nullroutedns-server && cd ..
   # Full blocklists (optional now; the catalog can also start from seeds)
   python3 lists/build_lists.py --dist lists/dist --allow-partial
   ```

2. **Create the service user and directories:**

   ```sh
   sudo useradd --system --home-dir /opt/nullroutedns --shell /usr/sbin/nologin nullroute
   sudo mkdir -p /opt/nullroutedns /etc/nullroutedns /var/lib/nullroutedns
   ```

3. **Install files:**

   ```sh
   sudo install -m 0755 server/bin/nullroutedns-server /opt/nullroutedns/nullroutedns-server
   sudo mkdir -p /opt/nullroutedns/web /opt/nullroutedns/lists /opt/nullroutedns/scripts
   sudo cp -r web/dist /opt/nullroutedns/web/dist
   sudo cp -r lists/dist /opt/nullroutedns/lists/dist
   sudo cp lists/sources.json lists/build_lists.py /opt/nullroutedns/lists/
   sudo cp -r lists/seed /opt/nullroutedns/lists/seed
   sudo install -m 0755 scripts/update-lists.sh /opt/nullroutedns/scripts/update-lists.sh
   sudo chown -R nullroute:nullroute /var/lib/nullroutedns /opt/nullroutedns/lists/dist
   ```

4. **Environment file** `/etc/nullroutedns/nullroutedns.env`:

   ```ini
   BRAND_NAME=NullRoute DNS
   LISTEN_ADDR=127.0.0.1:8080
   PUBLIC_URL=https://example.com
   DOH_BASE_URL=https://dns.example.com/dns-query
   DOH_HOSTS=dns.example.com
   TRUST_PROXY=1
   DATABASE_PATH=/var/lib/nullroutedns/nullroutedns.db
   LISTS_DIR=/opt/nullroutedns/lists/dist
   WEB_DIR=/opt/nullroutedns/web/dist
   UPSTREAM_DNS=udp://9.9.9.9:53,udp://1.1.1.1:53
   # Provider pools (unset = fall back to UPSTREAM_DNS); reference values:
   # UPSTREAM_DNS_PRIVACY=udp://1.1.1.1:53,udp://9.9.9.9:53
   # UPSTREAM_DNS_SECURITY=udp://9.9.9.9:53,udp://94.140.14.14:53
   # UPSTREAM_DNS_PERFORMANCE=udp://1.1.1.1:53,udp://8.8.8.8:53
   # UPSTREAM_DNS_FILTERING=udp://94.140.14.14:53,udp://1.1.1.3:53
   RELEASE_REPO=your-org/nullroutedns
   CLIENT_LATEST_VERSION=v0.1.0
   # ACCOUNT_KEY_PEPPER=<openssl rand -hex 32>
   ```

5. **Install systemd units:**

   ```sh
   sudo install -m 0644 deploy/nullroutedns.service /etc/systemd/system/nullroutedns.service
   sudo install -m 0644 deploy/lists-update.service deploy/lists-update.timer /etc/systemd/system/
   sudo systemctl daemon-reload
   sudo systemctl enable --now nullroutedns.service
   sudo systemctl enable --now lists-update.timer
   systemctl status nullroutedns.service
   ```

   The unit runs as `nullroute`, uses `ProtectSystem=strict` with
   `ReadWritePaths=/var/lib/nullroutedns`, keeps `CAP_NET_BIND_SERVICE` for an
   optional DoT listener on 853, and maps `systemctl reload nullroutedns` to
   `SIGHUP` (forced list reload).

6. **Caddy** (package from caddyserver.com or your distro). `/etc/caddy/Caddyfile`:

   ```caddyfile
   example.com, dns.example.com {
       encode zstd gzip
       reverse_proxy 127.0.0.1:8080
   }
   ```

   ```sh
   sudo systemctl reload caddy
   ```

7. **Blocklist refresh cron (optional if the timer is enabled):**

   ```cron
   17 3 * * * nullroute /opt/nullroutedns/scripts/update-lists.sh /opt/nullroutedns/lists/dist >/dev/null 2>&1
   ```

   The script tests nothing itself; run the Python tests in CI. If `python3` is
   not at `/usr/bin/python3`, set `PYTHON=` in the timer unit or cron line.

8. **DoT (optional).** Obtain a certificate covering `*.dns.example.com` and
   `dns.example.com` (Caddy can issue one; or use certbot), copy it to a
   readable path for `nullroute`, and add to the env file:

   ```ini
   DOT_LISTEN=:853
   DOT_CERT_FILE=/etc/nullroutedns/tls/dot.crt
   DOT_KEY_FILE=/etc/nullroutedns/tls/dot.key
   DOT_HOSTNAME_SUFFIX=dns.example.com
   ```

   Restart the service. Android Private DNS and DoT-capable routers then use
   `<profile-id>.dns.example.com`. DoH continues to work on both hostnames.

### 13.4 Environment variables

| Variable | Default | Notes |
| --- | --- | --- |
| `BRAND_NAME` | `NullRoute DNS` | Shown in `/api/config`, Apple profile, logs |
| `LISTEN_ADDR` | `:8080` | HTTP listen address (Docker sets `0.0.0.0:8080`) |
| `PUBLIC_URL` | `http://localhost:8080` | Dashboard/API origin; HTTPS sets Secure cookies + HSTS; installer `__API_BASE__` |
| `DOH_BASE_URL` | `PUBLIC_URL + /dns-query` | Printed in dashboard, Apple profile, installers |
| `DOH_HOSTS` | empty | Comma-separated hostnames serving DoH at `/<profile>` |
| `DOT_LISTEN` / `DOT_CERT_FILE` / `DOT_KEY_FILE` | empty | Enables DoT when all three are set |
| `DOT_HOSTNAME_SUFFIX` | `dns.nullroute.example` | Client-facing DoT hostname suffix |
| `UPSTREAM_DNS` | `udp://9.9.9.9:53,udp://1.1.1.1:53` | Default ordered failover pool; `udp`, `tcp`, `tls` (DoT), `https` (DoH). Used for `automatic` devices and whenever a provider pool is unset or unavailable |
| `UPSTREAM_DNS_PRIVACY` / `_SECURITY` / `_PERFORMANCE` / `_FILTERING` | empty (see below) | Ordered pool for each DNS provider; same target syntax as `UPSTREAM_DNS`; unset/empty or `none` = no pool (provider falls back to `UPSTREAM_DNS`) |
| `DATABASE_PATH` | `./data/nullroutedns.db` | SQLite file; its directory holds `key.pepper` unless the pepper is set |
| `ACCOUNT_KEY_PEPPER` | generated | ≥ 32 hex chars; keep stable |
| `LISTS_DIR` | `./lists/dist` | Catalog directory |
| `LISTS_RELOAD_INTERVAL` | `2m` | Change-detection interval (Go duration) |
| `WEB_DIR` | `./web/dist` | Built dashboard + landing |
| `QUERY_RETENTION_HOURS` | `24` | Clamped 1–2160; also caps stats windows |
| `SESSION_TTL_DAYS` | `30` | Session/cookie lifetime |
| `DEVICE_LIMIT` | `3` | Max profiles per account |
| `CUSTOM_RULES_LIMIT` | `1000` | Max canonical rules per profile |
| `TRUST_PROXY` | `0` (`1` in docker-compose.yml) | `1` behind Caddy/nginx; trusts `X-Forwarded-For`/`Host` |
| `RELEASE_REPO` | `your-org/nullroutedns` | GitHub `owner/name` for client releases |
| `CLIENT_LATEST_VERSION` | empty | Exact release tag (e.g. `v0.1.0`) baked into the installers; empty = GitHub latest. `/client/version` returns the numeric version (`0.1.0`) for the client updater |

DNS provider pools: every device profile selects a provider (`automatic`, `privacy`, `security`, `performance`, or `filtering`). `automatic` always uses `UPSTREAM_DNS`. The other four use their own ordered pool when the matching environment variable is set; an unset/empty variable or `none` leaves the provider on `UPSTREAM_DNS`. The reference pools shipped in `.env.example` match the provider themes:

| Provider | Env var | Reference pool | Resolvers |
| --- | --- | --- | --- |
| `privacy` | `UPSTREAM_DNS_PRIVACY` | `udp://1.1.1.1:53,udp://9.9.9.9:53` | Cloudflare + Quad9 |
| `security` | `UPSTREAM_DNS_SECURITY` | `udp://9.9.9.9:53,udp://94.140.14.14:53` | Quad9 + AdGuard DNS |
| `performance` | `UPSTREAM_DNS_PERFORMANCE` | `udp://1.1.1.1:53,udp://8.8.8.8:53` | Cloudflare + Google Public DNS |
| `filtering` | `UPSTREAM_DNS_FILTERING` | `udp://94.140.14.14:53,udp://1.1.1.3:53` | AdGuard DNS + Cloudflare for Families |

A provider pool tries its upstreams in order and gives each up to 2.5 s; when none answers, the query falls back to `UPSTREAM_DNS` and the pool is skipped for 30 s before it is probed again. The startup log lists every active provider pool (or notes that none are configured), and `/api/policy` reports each provider's `pool` state (`default`, `dedicated`, or `fallback`) and, for signed-in accounts, the active resolver labels for the settings panel.

### 13.5 Client release and distribution

1. Push this repository to GitHub (public or private).
2. Set `RELEASE_REPO=owner/repo` in the server environment.
3. Build and test the client locally once: `cd client && go test ./... && go vet ./...`.
4. Tag a release and push the tag. Use plain SemVer tags `vX.Y.Z`: GoReleaser
   and the client's signed updater both expect that form.

   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```

   `.github/workflows/client-release.yml` (triggered by `v*` tags) runs
   GoReleaser in `client/` and publishes binaries for linux (amd64, arm64,
   armv7), darwin (amd64, arm64), windows (amd64, arm64), freebsd (amd64,
   arm64), plus `SHA256SUMS`, `install.sh`, and `install.ps1`.
5. Set `CLIENT_LATEST_VERSION=v0.1.0` on the server and restart/reload it. The
   installer templates receive this exact tag (`/releases/download/v0.1.0/...`),
   while `/client/version` returns `0.1.0` for the client updater. The dashboard
   setup dialog and `/install.sh` / `/install.ps1` now point at that tag.
   (If you later add server releases, give them a distinct tag pattern or a
   separate workflow so they do not collide with client `v*` releases.)
6. Local cross-build without GitHub: `cd client && VERSION=0.1.0 ./scripts/build-release.sh`
   (outputs into `client/dist/`).
7. **Auto-update signing (optional):** replace the placeholder Ed25519 public
   key in `client/internal/update/signature.go`, rebuild, and publish signed
   `SHA256SUMS.sig` and `SHA256SUMS.vsig` with each release (payload format in
   `client/internal/update/update_test.go`). Until then the client never
   auto-updates; users reinstall via the hosted script.
8. **Windows GUI setup (optional):** compile `client/packaging/windows/nullroutedns.iss`
   with Inno Setup after GoReleaser produces `nullroutedns-windows-amd64.exe`.

Installer template sync: whenever `client/install.sh` or `client/install.ps1`
changes, copy it to `server/internal/api/install/install.sh.tmpl` /
`install.ps1.tmpl` and rebuild the server.

### 13.6 Install the client from the dashboard

After signing in, open **Connect Device**, choose a platform, and copy the
command (it includes your profile id and account key):

- **macOS / Linux:** `curl -sSfL https://example.com/install.sh | sh -s -- <profile-id> <account-key>`
- **Windows 10+ (Administrator PowerShell):**
  `& ([scriptblock]::Create((irm https://example.com/install.ps1))) -ProfileId <profile-id> -AccountToken <account-key>`
- **iOS / iPadOS:** download the Apple profile from the dashboard and install it
  under Settings → General → VPN & Device Management.
- **Android:** Private DNS with `<profile-id>.dns.example.com` when DoT is
  enabled, or use the DoH URL in a DoH-capable browser/client app.
- **Chrome / Firefox:** secure DNS → custom → paste the DoH URL.
- **Router:** use the DoH URL (or DoT hostname) if the router supports it.

The client service listens on `127.0.0.1:53`/`[::1]:53`, so nothing else on the
device may already use port 53 (disable `systemd-resolved`'s stub listener or
other local DNS proxies if asked by the installer).

### 13.7 Post-deploy verification checklist

1. `GET https://example.com/healthz` returns `{"status":"ok",...}`.
2. `GET https://example.com/api/config` shows the right `public_url`,
   `doh_url_base`, and `doh_hosts`.
3. `GET https://example.com/api/lists` shows the real total (hundreds of
   thousands after a full build) and `stale: false`.
4. Create an account in the browser, save the key, confirm it, reach the
   dashboard; reload the page (session persists); log out and back in with the
   key at `/?login=1`.
5. Send two DoH queries with your profile id (blocked ad domain, allowed
   domain) and watch Recent Queries update live with the blocked domain counted.
   A small dependency-free probe:

   ```sh
   python3 - <<'PY'
   import base64, json, struct, urllib.request, urllib.parse
   DOH = "https://example.com/dns-query/<profile-id>"
   def q(name, qtype=1):
       wire = struct.pack(">HHHHHH", 0, 0x0100, 1, 0, 0, 0)
       for label in name.split("."):
           wire += bytes([len(label)]) + label.encode()
       wire += b"\x00" + struct.pack(">HH", qtype, 1)
       return wire
   def skip_name(b, i):
       while True:
           n = b[i]
           if n == 0:
               return i + 1
           if (n & 0xC0) == 0xC0:             # compression pointer
               return i + 2
           i += n + 1
   def ask(name):
       req = urllib.request.Request(DOH, data=q(name),
           headers={"Content-Type": "application/dns-message"})
       b = urllib.request.urlopen(req, timeout=10).read()
       rcode, ancount = b[3] & 15, struct.unpack(">H", b[6:8])[0]
       i = skip_name(b, 12) + 4               # skip qtype + qclass
       ips = []
       for _ in range(ancount):
           i = skip_name(b, i)
           rtype, _, _, rdlen = struct.unpack(">HHIH", b[i:i+10]); i += 10
           rd = b[i:i+rdlen]; i += rdlen
           if rtype == 1 and rdlen == 4: ips.append(".".join(map(str, rd)))
       print(name, "rcode", rcode, "answers", ancount, ips)
   ask("ad.doubleclick.net")   # expect 0.0.0.0
   ask("example.org")          # expect real upstream IPs
   PY
   ```

6. Change a preset or add a site exception; confirm the dashboard updates the
   badge ("Family" / "Custom") and the allowed domain resolves normally.
7. Install the client on a test machine; verify `nullroutedns status` is active,
   resolve a blocked domain locally (`nslookup ad.doubleclick.net 127.0.0.1`
   returns `0.0.0.0`), change a rule in the dashboard, and confirm the next
   lookup reflects it immediately (rules stream + cache flush).

### 13.8 Running for free

- **Hosting:** any free-tier VM or home server with a public IP (for example
  Oracle Cloud Always Free, a free-tier VPS, or a Raspberry Pi). The server idles
  at a few dozen MB of RAM plus list memory; SQLite is a single file.
- **TLS:** Caddy + Let's Encrypt costs nothing.
- **Lists:** GitHub Actions is free for public repositories; the daily job uses
  a few minutes of runner time. Alternatively run the systemd timer on the host.
- **Client releases:** GitHub Releases + Actions free for public repositories.
- **DNS records:** most registrars include free DNS hosting.
- No email, SMS, analytics, or managed database bills exist in this design.

---

## 14. Operations runbook

| Task | Command / behavior |
| --- | --- |
| Logs (bare metal) | `journalctl -u nullroutedns -f` |
| Logs (Docker) | `docker compose logs -f app` |
| Reload lists now | `sudo systemctl reload nullroutedns` (SIGHUP) or wait ≤ `LISTS_RELOAD_INTERVAL` |
| Rebuild lists | `scripts/update-lists.sh` / `python3 lists/build_lists.py --dist lists/dist --allow-partial` |
| Health | `curl -fsS https://example.com/healthz` |
| Restart | `sudo systemctl restart nullroutedns` / `docker compose restart app` |
| Backup | Stop service, copy `DATABASE_PATH` (plus `-wal`/`-shm` if present) **and** `key.pepper` or `ACCOUNT_KEY_PEPPER` |
| Restore | Stop, restore DB + same pepper, start |
| Rotate pepper | Replaces all `key_hash` values → every account key stops working (no recovery); only acceptable on a fresh start |
| Change domain | Update `PUBLIC_URL`, `DOH_BASE_URL`, `DOH_HOSTS`, proxy/Caddy, DNS; restart; re-issue client installs/DoH URLs |
| Change limits | `DEVICE_LIMIT`, `CUSTOM_RULES_LIMIT`, `QUERY_RETENTION_HOURS`; restart |
| Upgrade server | Rebuild binary/image, restart; schema uses `CREATE TABLE IF NOT EXISTS` |
| Clean client state | `sudo nullroutedns uninstall`; removes service, DNS settings, `/etc/nullroutedns` |

Backup examples:

```sh
# Bare metal (service stopped)
sudo systemctl stop nullroutedns
sudo tar -C /var/lib/nullroutedns -czf ~/nullroute-backup-$(date +%F).tar.gz .
sudo systemctl start nullroutedns

# Docker volume
docker compose stop app
docker run --rm -v nullroutedns_nullroute-data:/data -v "$PWD:/backup" alpine \
  tar -czf /backup/nullroute-data-$(date +%F).tar.gz -C /data .
docker compose start app
```

Troubleshooting:

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| `403 Cross-origin request rejected` on login/save | Proxy rewrote `Host`, or `PUBLIC_URL` scheme/host differs from the browser origin | Set `TRUST_PROXY=1` and correct `PUBLIC_URL`; both must match the public URL incl. scheme |
| Login succeeds but session is not kept | Cookie `Secure` with plain HTTP, or cookies blocked | Serve over HTTPS via Caddy and set `PUBLIC_URL=https://…` |
| DoH `404` on `/dns-query/<id>` | Wrong profile id or deleted device | Copy the URL from the dashboard |
| DoH `404` on `https://dns.example.com/<id>` | Host not in `DOH_HOSTS` (request went to the normal mux) | Add host to `DOH_HOSTS` and restart; check proxy forwards Host |
| Dashboard shows old list counts | Catalog not refreshed or mounted elsewhere | Run the aggregator into `LISTS_DIR`; wait 2 min or send SIGHUP; in Docker keep `./lists/dist` bind mount |
| `stale: true` | `manifest.updated_at` older than 72 h | Check the list job/cron/Action logs |
| Allowed domains return `SERVFAIL` | Upstreams unreachable from the server | Check `UPSTREAM_DNS` and the device's provider pool (`UPSTREAM_DNS_*`), outbound UDP/TCP 53 or 853/443, firewall; server logs name provider pools that fall back to the default pool |
| Custom rule rejected | Bad syntax or limit exceeded | Use `example.com`, `||example.com^`, `@@||example.com^`; comments start `#`/`!`; max 1000 |
| `device limit reached` (409) | `DEVICE_LIMIT` hit | Delete a device or raise the limit (restart) |
| Client install fails binding port 53 | Another resolver owns `127.0.0.1:53` | Disable the stub listener (`systemd-resolved`) or stop the other DNS proxy, retry |
| Client shows unfiltered results | Plaintext fallback active or profile mismatch | Check `nullroutedns status`; set `NULLROUTE_NO_PLAINTEXT_FALLBACK=1` to fail closed; confirm profile id |
| Client does not pick up new rules | API token missing/invalid on the client, or server not publishing | Reinstall with the account key; check `/api/profile/<id>/rules/version` and SSE logs |
| Client auto-update never applies | Placeholder signing key | Configure your own key and sign releases (13.5) |
| Preview/browser console mentions an external beacon | A hosting proxy injected its own script; our CSP blocks it | Not part of this app; keep CSP strict |

---

## 15. Privacy and security

**Stored**

| Data | Where | Retention |
| --- | --- | --- |
| Account id, HMAC-SHA256(pepper, key), timestamps | `accounts` | Until account deleted; never-used accounts (never signed in, no queries, unchanged) removed after 30 days |
| Session token hash, expiry | `sessions` | `SESSION_TTL_DAYS` (30) or logout |
| Device name, icon, policy (lists, rules, modules, preset, DNS provider choice), `rules_version` | `devices` | Until device/account deleted |
| Query log: profile/account id, domain, type, action, matched list, latency, rcode, timestamp | `query_logs` | `QUERY_RETENTION_HOURS` (24 by default), purged every 10 min |
| Daily aggregate totals (no domains) | `daily_stats` | 100 days |

**Not stored or collected:** email, password, phone, name, billing data, client
IP addresses (only used transiently for in-memory rate limiting), user agents,
cookies beyond the session id, analytics events, advertising identifiers, or
external telemetry. The web app makes no third-party requests: fonts, icons,
scripts, and styles are all same-origin.

**Controls**

- Account keys are never stored in clear text; the pepper lives only in the
  environment or an owner-only file. The dashboard masks the key by default.
- Sessions are opaque 256-bit tokens in an `HttpOnly`, `SameSite=Lax`, `Secure`
  (HTTPS) cookie; server stores only SHA-256 hashes.
- CSRF: strict `Origin` allowlist on all state-changing `/api/*` requests, in
  addition to `SameSite=Lax`.
- CSP, `X-Content-Type-Options`, `X-Frame-Options: DENY`, Referrer-Policy,
  Permissions-Policy, HSTS on HTTPS.
- Auth rate limits (20 account creations/hour/IP; 30 login attempts/5 min/IP);
  device limit 3; custom rule limit 1000; JSON body limit 1 MiB; device names
  and rules validated and length-limited.
- Client stores tokens in owner/admin-only files; API URL must be HTTPS except
  loopback; service logs omit queried domains unless `NULLROUTE_QUERY_LOG=1`;
  auto-update requires your signature key.

**Trust boundaries to disclose to users**

- The DoH URL (containing the profile id) is a bearer capability: anyone with it
  can send queries through that profile and see nothing else; account login and
  configuration need the account key.
- The server operator can see domains passing through if they inspect memory or
  logs, and upstream resolvers see forwarded allowed queries (the device's
  provider pool or the default pool). Choose pools you trust (`UPSTREAM_DNS`
  and `UPSTREAM_DNS_*` overrides).
- The generated Apple profile and installers are unsigned by default; sign or
  pin them if you distribute widely.

---

## 16. Verification and test coverage

Automated:

- **Server** (`cd server && go test ./... && go vet ./...`): unit tests for
  `auth` (key generation/normalization/hashing, sessions, rate limiter),
  `lists` (catalog parse, matching, reload), `policy` (presets/modules, rule
  parsing, precedence), `store` (devices ordering/limits, queries, stats,
  proof, cleanup, rules bump), `config` (provider pool env parsing, unset
  fallback, overrides, `none`), `providers` (shared provider ids/env names),
  `dnsup` (endpoint parsing/forwarding, host labels, provider routing,
  per-upstream timeouts, fallback, cooldown, recovery), `dnssrv` (blocking
  synthesis, provider pool routing and fallback, forwarding, logging/SSE
  IDs), `api` (routes, headers, CSRF origins incl. `PUBLIC_URL`, `/api/policy`
  pool states and signed-in resolver labels), plus end-to-end flow tests
  (signup → devices → config → queries → stats → SSE → rules stream → logout).
- **Client** (`cd client && go test ./...`): the inherited test suite passes
  after rebranding.
- **Blocklists** (`python3 -m unittest discover -s lists/tests -v`): 12 tests
  covering hosts/domains/adblock parsing, normalization, dedupe, manifest,
  seed/only/partial modes, atomic updates.
- **Dashboard** (`cd web && npm run build`): TypeScript type-check
  (`tsc --noEmit`) + Vite production build.
- **CI** runs all four jobs on pushes and pull requests; the daily blocklist
  workflow validates the built catalog before committing.

Manual/browser checks performed on a live preview deployment (Go server +
built React app + real upstream DNS):

- Landing page render, light theme, proof counters; signup → key page → word
  confirmation enabled only after re-entry + checkbox → dashboard.
- DoH wire requests: blocked domains (`ad.doubleclick.net`,
  `ads.twitter.com`, `bet365.com` after enabling Gambling) answered `0.0.0.0`;
  allowed domains (`example.org`, `wikipedia.org`) returned real upstream IPs.
- DNS provider pools (preview started with the reference `UPSTREAM_DNS_*`
  values from `.env.example`): switching the device provider changed live DoH
  answers (Filtering returned `0.0.0.0` for `doubleclick.net` from AdGuard DNS
  while Automatic/Security returned real addresses; Privacy/Performance
  answered through Cloudflare). On temporary instances, an unset
  `UPSTREAM_DNS_PRIVACY` used the default pool, and a dead
  `UPSTREAM_DNS_SECURITY` pool fell back to `UPSTREAM_DNS` immediately and
  reported `fallback` for the 30 s cooldown. Settings → Connection showed
  `DEFAULT POOL` / `DEDICATED POOL` badges, the active resolvers per card, and
  saved a provider change through the UI.
- Live SSE: stats, activity chart, DNS map, top lists, and Recent Queries
  updated within ~2 s of queries; total/blocked/allowed counts and block rate
  matched (4/2/2/50%).
- Presets (Standard → Family → Custom via Gambling module), list counter
  (9/16 → 10/16), site exception `ads.twitter.com` allowing the domain
  (upstream IP returned), domain modal with counts/sources/latency, search
  (`twitter` → 2 shown), filter, group-by-domain (mixed group).
- Device manager: create device (201, icon laptop, 2/3), switch device, switch
  back; setup dialog with platform tabs and commands; settings tabs incl. dark
  theme persistence and backup export (`nullroute-profile-backup.json`).
- Login page `?login=1`: wrong key shows "Account not found"; correct key signs
  in and restores the dashboard; `/filters`, `/privacy`, `/terms` render and
  link back to the dashboard.
- Mobile viewport 390×844: no horizontal overflow; bottom nav (Dashboard /
  Blocking / Settings) opens the blocking sheet and settings dialog.

Not verified end to end in this environment: Docker image build (Docker is not
available here), the systemd units on a real host, OS-level client install on
macOS/Windows/Linux (client tests and cross-build only), iOS/Android profile
installation on real devices, and full-list production load.

---

## 17. Known limits and future work

- **Seed catalog vs. full lists:** `lists/dist` committed here is a 125-entry
  seed so builds and tests run offline. Production deployments must run
  `lists/build_lists.py` with network access (or let the daily workflow
  populate it) before expecting real blocking coverage.
- **Single instance:** SQLite with one write connection and in-memory rate
  limits/hub; run one server process per database. Horizontal scaling would
  need an external database and shared pub/sub.
- **Upstream filters in provider pools:** resolvers such as Quad9, AdGuard
  DNS, or Cloudflare for Families apply their own blocklists after this
  server's allow list, so an allow rule cannot override an upstream block.
  The query log and stats record this server's own decision, so a domain
  allowed by your rules but blocked upstream appears as allowed. Leave the
  pool unset or set `UPSTREAM_DNS_<PROVIDER>=none` (or point it at a resolver
  without filters) to avoid that.
- **Windows/macOS time windows:** 48 h / 72 h buttons are intentionally disabled
  ("NOT YET") to match the reference UI; the API supports any window up to the
  retention setting.
- **Client auto-update:** disabled until you supply an Ed25519 signing key and
  publish signatures.
- **DoT:** off by default; needs certificates and port 853.
- **Apple profile:** unsigned; iOS requires manual installation and shows an
  "unverified" warning.
- **Mobile apps:** none; mobile devices use system DoH/DoT, a DoH-capable
  browser/app, or the desktop client on laptops.
- **Rate limiting:** in-memory per IP; resets on restart and depends on
  `TRUST_PROXY` being correct behind proxies.
- **Full-list stress testing:** the engine uses per-list hash sets and parent
  domain matching; multi-million-entry catalogs were not load-tested here.

Natural next steps: a 48 h/72 h retention window option in the UI when
retention allows it, scheduled encrypted backups, and optional client-side
key rotation.
