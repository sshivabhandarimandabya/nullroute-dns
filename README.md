# NullRoute DNS

A complete, self-hosted, privacy-first DNS filtering service: a Go server with
DNS-over-HTTPS, a React dashboard and landing page, a Go device client for
macOS / Linux / Windows / FreeBSD, a blocklist aggregator, and deployment files
that run for free (Docker Compose + Caddy, or a systemd host).

It is an independent, rebranded implementation inspired by the feature set of
uBlockDNS. No brand assets, copy, or site code from the original are used.

## What you get

- **Account without email or password.** A new account gets a four-word key
  (44 bits). The server stores only an HMAC-SHA256 hash keyed with a server
  secret, and the key cannot be recovered.
- **Devices (profiles).** Up to 3 per account by default, each with its own DoH
  URL, filter lists, presets, protection modules, site exceptions, custom rules,
  and 24-hour query history.
- **Filtering engine.** Custom-rule precedence (most specific wins, allow wins
  ties), then enabled lists including subdomains. Blocked `A` returns `0.0.0.0`,
  `AAAA` returns `::`, all other types get `NOERROR` with no answers, TTL 60.
- **Per-device DNS provider pools.** Allowed queries go to the resolver pool of
  the device's DNS provider. Give a provider its own pool with
  `UPSTREAM_DNS_PRIVACY`, `UPSTREAM_DNS_SECURITY`, `UPSTREAM_DNS_PERFORMANCE`,
  or `UPSTREAM_DNS_FILTERING`; `.env.example` ships reference pools (Privacy =
  Cloudflare + Quad9, Security = Quad9 + AdGuard DNS, Performance = Cloudflare
  + Google Public DNS, Filtering = AdGuard DNS + Cloudflare for Families). A
  provider with no pool configured, or whose pool stops answering, falls back
  to `UPSTREAM_DNS`. The settings panel shows each pool's status and active
  resolvers.
- **DoH everywhere.** `POST`/`GET /dns-query/<profile>` on the dashboard host,
  and `/<profile>` on a dedicated DoH hostname. Optional DNS-over-TLS on `:853`.
- **Live dashboard.** Stats, hourly activity, DNS map, top blocked / most
  visited domains, recent queries over Server-Sent Events (SSE), domain detail
  view, device manager, settings, backup export/import, Apple configuration
  profile generation, and an install-command setup dialog.
- **Landing, filter catalog, privacy and terms pages** with light/dark themes,
  self-hosted JetBrains Mono, no analytics, and no third-party requests.
- **Blocklists.** 16 community lists (OISD, HaGeZi, StevenBlack, Firebog,
  Anti-AD, EasyList) aggregated into a normalized catalog with a manifest.
  Refresh daily with GitHub Actions or a systemd timer; the server hot-reloads
  and bumps `rules_version` so clients flush their caches.
- **Client.** A static Go binary derived from the MIT-licensed uBlockDNS Client
  (see `NOTICE.md`), a local DNS proxy on `127.0.0.1:53` / `[::1]:53` that
  forwards over DoH, follows the rules stream, flushes its cache and OS DNS
  cache on policy changes, and installs as a system service.

## Repository layout

| Path | What it is |
| --- | --- |
| `server/` | Go server: HTTP API + SPA host, DoH/DoT, filtering engine, policy, SQLite store, SSE hub, embedded installers |
| `web/` | React 19 + Vite + TypeScript + Tailwind v4 dashboard and landing page |
| `client/` | Go client module (`nullroutedns/client`), installers, GoReleaser config |
| `lists/` | Blocklist sources, aggregator (`build_lists.py`), seeds, built `dist/` catalog, unit tests |
| `scripts/` | `update-lists.sh` helper for cron/systemd |
| `deploy/` | Caddyfile (plus a single-host variant), hardened `nullroutedns.service`, `lists-update.{service,timer}` |
| `.github/workflows/` | `ci.yml`, `blocklists.yml` (daily refresh), `client-release.yml` (tags `v*`) |
| `BLUEPRINT.md` | Full design, parity analysis, architecture diagram, snippets, and step-by-step deployment guide |
| `HOSTING.md` | Step-by-step free hosting guide (local computer, free cloud VM with DuckDNS + Caddy, free app platforms) |
| `Dockerfile`, `docker-compose.yml`, `.env.example`, `Makefile` | Build and run locally or in production |

## Quick start (local)

Requirements: Go 1.27+ for the server, Go 1.25+ for the client, Node 24+ and npm
for the dashboard, Python 3.10+ for the list aggregator.

```sh
# 1. Build the dashboard
cd web && npm ci && npm run build && cd ..

# 2. (Optional) Fetch real blocklists. The committed lists/dist is a small
#    seed catalog for offline/test use.
python3 lists/build_lists.py --dist lists/dist --allow-partial

# 3. Build and run the server from the repository root (serves web/dist, API, DoH on :8080)
cd server && go build -o bin/nullroutedns-server ./cmd/nullroutedns-server && cd ..
./server/bin/nullroutedns-server
```

The binary reads `./web/dist`, `./lists/dist`, and `./data` relative to the working
directory, so start it from the repository root (`make run` does the same, and
`make build-web` builds the dashboard first). Provider pools are opt-in: until
you export `UPSTREAM_DNS_PRIVACY`, `UPSTREAM_DNS_SECURITY`,
`UPSTREAM_DNS_PERFORMANCE`, and `UPSTREAM_DNS_FILTERING` (reference values are
in `.env.example`), every provider uses `UPSTREAM_DNS`.

Open `http://localhost:8080`, click **Create Account**, save the four-word key,
confirm it, and you are on the dashboard. `Makefile` has shortcuts
(`make build`, `make test`, `make lists`).

For dashboard development with hot reload, run the server on `:8080` and
`cd web && npm run dev` (Vite on `:3000`, proxying `/api`, `/dns-query`, and the
installer routes to the server).

## Run with Docker Compose

```sh
cp .env.example .env       # set PUBLIC_URL, DOH_BASE_URL and the rest
docker compose up -d --build
```

The copied `.env.example` also enables the four reference provider pools; clear
those variables (or set them to `none`) to keep every provider on `UPSTREAM_DNS`.

With automatic HTTPS through Caddy (point DNS for `<domain>` and
`dns.<domain>` at the host first, and set `DOMAIN`, `PUBLIC_URL`,
`DOH_BASE_URL`, `DOH_HOSTS`, `RELEASE_REPO` in `.env`):

```sh
docker compose --profile caddy up -d --build
```

See [BLUEPRINT.md](BLUEPRINT.md) for the full deployment guide (bare metal +
systemd, Caddy, client releases, blocklist scheduling, backups, and operations).

## Host it for free

[HOSTING.md](HOSTING.md) gives a step-by-step free setup: run it on your own
computer with Docker or Go, or put it on a free always-on cloud server (Oracle
Cloud Always Free or the Google Cloud e2-micro free tier) with a free DuckDNS
name and automatic HTTPS through Caddy. It also notes other free options that
need a card.

## Blocklists

`lists/sources.json` defines 16 lists; defaults are **OISD Big** and
**HaGeZi TIF Mini**. The aggregator accepts hosts files, domain lists, wildcard
lists, and EasyList-style files (only whole-domain `||domain^` rules can work in
DNS).

```sh
python3 lists/build_lists.py --dist lists/dist --allow-partial
```

- **GitHub Action:** `.github/workflows/blocklists.yml` runs daily at 03:17 UTC,
  tests, rebuilds, validates, and commits `lists/dist`.
- **Cron/systemd:** `scripts/update-lists.sh` plus
  `deploy/lists-update.{service,timer}`; it sends `SIGHUP` to the service when
  systemd is present.
- The server watches the catalog and hot-reloads changed files within
  `LISTS_RELOAD_INTERVAL` (default 2 minutes) or immediately on `SIGHUP`,
  invalidates policy caches, increments `rules_version` for every device, and
  notifies connected clients over SSE.

`lists/seed/` holds small subsets for tests and offline builds; `lists/dist/`
is the built catalog loaded by the server. Run the aggregator with network
access for real coverage (roughly 0.8M entries for a six-list subset).

## Client

```sh
cd client && go test ./... && go build -o nullroutedns .
VERSION=0.1.0 ./scripts/build-release.sh   # cross-builds static binaries + SHA256SUMS
```

Client releases are cut by pushing a SemVer tag `vX.Y.Z` (GitHub Actions +
GoReleaser). Set `RELEASE_REPO` and `CLIENT_LATEST_VERSION` on the server so
`/install.sh`, `/install.ps1`, and the dashboard setup commands install the
right release. Auto-update requires your own Ed25519 signing key (see
`client/MAINTAINING.md`); the placeholder key rejects everything, so nothing
updates silently.

## Checks

```sh
# Server (Go 1.27+)
cd server && go test ./... && go vet ./...

# Client (Go 1.25+)
cd client && go test ./... && go vet ./...

# Blocklist aggregator
python3 -m unittest discover -s lists/tests -v

# Dashboard
cd web && npm run build
```

## Privacy and security

- No email, password, analytics, ad scripts, third-party fonts, or external
  dashboards. The Content-Security-Policy allows only same-origin resources.
- Query history is kept for 24 hours by default and purged continuously;
  accounts that are created but never used (never signed in, no queries, no
  settings changed) are removed after 30 days.
- Session cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` on HTTPS; API
  mutations reject cross-origin `Origin` headers; auth endpoints are rate
  limited; account keys are stored only as HMAC-SHA256 hashes.
- The server does not log client IP addresses; it forwards allowed lookups to
  the upstream resolver pool of the device's DNS provider choice (configured
  with `UPSTREAM_DNS_*`), falling back to `UPSTREAM_DNS` when a pool is not
  configured or does not answer.

## License

MIT (see `LICENSE`). The client in `client/` is a modified version of the
MIT-licensed uBlockOrigin Client; see `NOTICE.md` and `client/NOTICE.md`. Filter
lists remain under their upstream licenses.
