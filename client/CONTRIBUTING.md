# Contributing to the NullRoute DNS client

## Development setup

Go 1.25 or newer is required.

```sh
go test ./...
go vet ./...
go build -o nullroutedns .
```

## Pull request checklist

- Keep changes scoped and documented.
- Run `go test ./...` and `go vet ./...` locally.
- Keep `install.sh` and `install.ps1` aligned with the asset names in `.goreleaser.yml`.
- After changing an installer or anything it embeds, copy it to the server templates:
  `server/internal/api/install/install.sh.tmpl` and `install.ps1.tmpl`.
- Do not commit local binaries or `dist/` artifacts.
- Review security-sensitive paths (token storage, update signatures, DNS activation) with care.

## Versioning

Releases use SemVer tags of the form `vX.Y.Z`. The workflow
`.github/workflows/client-release.yml` runs GoReleaser in this directory and
publishes the client artifacts for that tag.
