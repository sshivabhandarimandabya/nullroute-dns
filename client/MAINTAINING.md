# Maintaining the client

The client is the Go module `nullroutedns/client` in `client/`. It is based on the
open-source uBlockDNS Client (MIT); see `NOTICE.md` and `LICENSE`.

## Release checklist

1. Ensure CI passes on `main`.
2. Sync the installer templates used by the server:
   ```sh
   cp client/install.sh  server/internal/api/install/install.sh.tmpl
   cp client/install.ps1 server/internal/api/install/install.ps1.tmpl
   ```
   The server replaces the `__RELEASE_REPO__`, `__DOH_BASE__`, `__API_BASE__`,
   and `__LATEST_VERSION__` placeholders when it serves `/install.sh` and
   `/install.ps1`.
3. Tag a release commit with plain SemVer and push the tag (GoReleaser and
   the client's signed updater both expect `vX.Y.Z`):
   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```
   The `v*` tag starts `.github/workflows/client-release.yml`, which runs
   GoReleaser from `client/.goreleaser.yml`.
4. Verify the GitHub release assets:
   - `nullroutedns-linux-amd64`
   - `nullroutedns-linux-arm64`
   - `nullroutedns-linux-armv7`
   - `nullroutedns-darwin-amd64`
   - `nullroutedns-darwin-arm64`
   - `nullroutedns-windows-amd64.exe`
   - `nullroutedns-windows-arm64.exe`
   - `nullroutedns-freebsd-amd64`
   - `nullroutedns-freebsd-arm64`
   - `SHA256SUMS`
   - `install.sh`
   - `install.ps1`
5. Set `CLIENT_LATEST_VERSION` on the server to the exact release tag (for
   example `v0.1.0`) and set `RELEASE_REPO` to `owner/name`. The server bakes
   that exact tag into the installers' `__LATEST_VERSION__`
   (`https://github.com/<repo>/releases/download/v0.1.0/...`), while
   `/client/version` strips the leading `v` and returns `0.1.0` for the client
   updater.
6. Smoke test an install against the tagged release assets:
   - Unix:
     `curl -sSfL https://<your-domain>/install.sh | sh -s -- <profile-id> --version v0.1.0`
   - Windows 10+ (Administrator PowerShell):
     `& ([scriptblock]::Create((irm https://<your-domain>/install.ps1))) -ProfileId <profile-id> -AccountToken '<account-key>' -Version v0.1.0`
   - Without `--version` / `-Version`, the installers use
     `CLIENT_LATEST_VERSION` when the server sets one, then fall back to GitHub's
     latest non-prerelease release.
7. Validate the installed client:
   - `nullroutedns version`
   - `nullroutedns status` and `nullroutedns status -json`
   - `nullroutedns uninstall`
8. On Linux, validate the DNS round trip. After install, the client runs on
   `127.0.0.1:53` / `[::1]:53` and `nullroutedns status` reports the service as
   active. After `sudo nullroutedns uninstall`, the service files and DNS
   settings created by the client are removed.

The server mirrors the embedded installers from `client/install.sh` and
`client/install.ps1`. Do not edit the copies in `server/internal/api/install/`
by hand.

## Release signing (auto-update)

Auto-update checks `SHA256SUMS` against an Ed25519 signature over the checksum
manifest and the release version. The public key in
`client/internal/update/signature.go` is a placeholder, so no remote update is
accepted until you replace it with your own key:

1. Generate an Ed25519 key pair and keep the private key outside the repository.
2. Replace the placeholder key in `client/internal/update/signature.go` and
   rebuild/release the client.
3. For each release, publish `SHA256SUMS`, `SHA256SUMS.sig`, and
   `SHA256SUMS.vsig` next to the binaries (see `internal/update/update_test.go`
   for the exact payload format).

Until signing is configured, distribute new client builds through the install
scripts; existing installs do not auto-update.

## Windows installer

`packaging/windows/nullroutedns.iss` is an optional Inno Setup script. Build it
with Inno Setup (`iscc`) after GoReleaser has produced
`nullroutedns-windows-amd64.exe` if you want a GUI setup executable. The
dashboard command and `install.ps1` do not need it.

## Notes

- Internal package layout:
  - `internal/core`: config defaults, profile validation, DNS probe/cache
    helpers, and Linux DNS activation/restore
  - `internal/runtime`: local proxy, upstream handling, rules stream/watcher
  - `internal/service`: install/uninstall, service control, status/readiness
  - `internal/state`: persisted token and install state
  - `internal/update`: signed auto-update
- State paths (token + `install_state.json`): `/etc/nullroutedns` on Unix,
  `%ProgramData%\nullroutedns` on Windows. Files are owner-only.
- Build-time overrides:
  `-X nullroutedns/client/internal/core.DefaultDoHServer=https://dns.example.com`
  and `-X nullroutedns/client/internal/core.DefaultAPIServer=https://example.com`.
- Local cross-build of all release targets: `VERSION=0.1.0 ./scripts/build-release.sh`.
