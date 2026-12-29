# Security

Report security issues privately to the maintainer of your NullRoute DNS deployment. Do not open a public issue for vulnerabilities.

## Design notes

- The local proxy listens on loopback only (`127.0.0.1:53`, `[::1]:53`).
- Account keys are sent only to the configured API server as a Bearer token. `NullRouteDNS` refuses plain HTTP API URLs except loopback.
- API tokens are stored in a root/SYSTEM-only file (`/etc/nullroutedns/<profile>.token` on Unix, `%ProgramData%\nullroutedns` on Windows) when installed as a service.
- Service-mode logs do not include queried domain names unless `NULLROUTE_QUERY_LOG=1` is set.
- Plaintext DNS fallback is a availability feature, not an encrypted path. It bypasses filtering; disable it with `NULLROUTE_NO_PLAINTEXT_FALLBACK=1` if you prefer lookups to fail instead.
- Auto-updates require an Ed25519 signature over the release version and checksum manifest. With the placeholder public key, every signature fails, so no remote update is applied until you configure your own signing key.
