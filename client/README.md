# NullRoute DNS Client

System-wide DNS filtering for macOS, Linux, Windows 10+, and FreeBSD. The client runs a local DNS proxy on `127.0.0.1:53` and `[::1]:53`, forwards every query to the NullRoute DNS service over encrypted DNS-over-HTTPS, and flushes the local cache when your dashboard rules change.

The client is derived from the open-source [uBlockDNS Client](https://github.com/ugzv/ublockdnsclient) (MIT) and is rebranded for NullRoute DNS. See `NOTICE.md` and `LICENSE`.

## Build

Requires Go 1.25 or newer.

```sh
go build -o nullroutedns .
```

Point the binary at your own deployment at build time (optional; the install script passes the URLs explicitly):

```sh
go build -o nullroutedns \
  -ldflags "-X nullroutedns/client/internal/core.DefaultDoHServer=https://dns.example.com \
            -X nullroutedns/client/internal/core.DefaultAPIServer=https://example.com" .
```

## CLI

```text
nullroutedns install   -profile <profile-id> [-server <doh-base>] [-api-server <api-base>] [-token-file <path>]
nullroutedns uninstall
nullroutedns start
nullroutedns stop
nullroutedns run       -profile <profile-id> [-server <url>] [-api-server <url>] [-token-file <path>]
nullroutedns upgrade   [-api-server <url>]
nullroutedns status    [-json]
nullroutedns wait-ready [-timeout 45s] [-json]
nullroutedns version
```

`-server` is the DoH base URL. The client appends `/<profile-id>` to it, matching the server's `/<profile-id>` and `/dns-query/<profile-id>` DoH routes.

## How it works

1. The client listens on `127.0.0.1:53` and, when IPv6 is available, `[::1]:53`.
2. Queries go to `https://<doh-base>/<profile-id>` as RFC 8484 DNS-over-HTTPS messages. The DoH hostname is bootstrapped through public resolvers so the proxy never depends on system DNS.
3. The server applies your enabled filter lists and custom rules and returns the DNS answer.
4. An LRU answer cache (4096 entries) avoids extra round trips. When the dashboard changes lists or rules, the server publishes a `rules_version` bump over Server-Sent Events. The client verifies the version, purges its cache, flushes the OS DNS cache (debounced by 2 seconds), and the next query uses the new policy.
5. If the encrypted endpoint is unreachable, the client falls back to the network's resolvers and public plaintext resolvers so the device stays online. Filtering is bypassed while on fallback. Set `NULLROUTE_NO_PLAINTEXT_FALLBACK=1` to fail closed instead.
6. Network interface changes trigger endpoint re-probing and DoH bootstrap refresh.
7. In service mode the client checks for signed releases roughly daily. Auto-update stays off until you build with your own Ed25519 public key and publish signed manifests (see `internal/update/signature.go`).

## Environment variables

| Variable | Purpose |
| --- | --- |
| `NULLROUTE_DOH_SERVER` | Default DoH base URL override |
| `NULLROUTE_API_SERVER` | Default dashboard/API base URL override |
| `NULLROUTE_ACCOUNT_TOKEN` | Account key used for the rules update stream (also `-token` / `-token-file`) |
| `NULLROUTE_NO_PLAINTEXT_FALLBACK=1` | Fail closed instead of falling back to plaintext DNS |
| `NULLROUTE_NO_AUTOUPDATE=1` | Disable the daily update check |
| `NULLROUTE_QUERY_LOG=1` | Log queried domain names to the daemon log (off by default in service mode) |

The account token is only used as `Authorization: Bearer <key>` against the API server. The API URL must be HTTPS, except loopback for local development.

## Install scripts

`install.sh` and `install.ps1` are templates served by the NullRoute DNS server (`/install.sh`, `/install.ps1`). The server replaces `__RELEASE_REPO__`, `__DOH_BASE__`, `__API_BASE__`, and `__LATEST_VERSION__`. When run standalone, set `NULLROUTE_REPO` (and pass `--server` / `--api-server`) or use the commands from your dashboard.

## Release

```sh
VERSION=0.1.0 ./scripts/build-release.sh
# or: goreleaser release --clean   (requires a GitHub repo and token)
```

Set the repository's default branch, add your GitHub repo as `your-org/nullroutedns` in the root workflows, and build the client with your release signing key if you want auto-update.

## License

MIT. Portions copyright (c) 2026 uBlock DNS; see `LICENSE` and `NOTICE.md`.
