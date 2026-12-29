# Notice

NullRoute DNS is an independent, rebranded implementation of a self-hosted
DNS filtering service. It is not affiliated with or endorsed by the authors of
any project it draws ideas or code from.

## Client

The device client in `client/` is a modified version of the open-source
uBlockDNS Client:

- Project: https://github.com/ugzv/ublockdnsclient
- License: MIT
- Original copyright: Copyright (c) 2026 uBlock DNS

Modifications include rebranding, configurable server defaults, a new installer
flow, placeholder release signing key configuration, and updated documentation.
The original license text is kept in `client/LICENSE`; see also
`client/NOTICE.md`.

## Filter lists

The files under `lists/seed/` and `lists/dist/` are derived from publicly
available community blocklists. Each list keeps its upstream name, project URL,
and license note in `lists/sources.json` and `lists/dist/manifest.json`. The
lists remain subject to their upstream licenses and terms. The seed files are
small install-time subsets used for tests and offline builds; run
`lists/build_lists.py` to download the full lists from their projects.

## Third-party libraries

- Server: `github.com/miekg/dns` (BSD-3-Clause), `modernc.org/sqlite` (BSD-3-Clause)
  and their transitive dependencies (see `server/go.mod`).
- Client: `github.com/nextdns/nextdns`, `github.com/hashicorp/golang-lru`,
  `golang.org/x/sys`, `golang.org/x/net` (see `client/go.mod`).
- Web: React, Vite, Tailwind CSS, TypeScript (see `web/package.json`), and
  JetBrains Mono (SIL Open Font License 1.1).
