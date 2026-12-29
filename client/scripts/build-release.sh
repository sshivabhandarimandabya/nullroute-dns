#!/usr/bin/env bash
# Build NullRoute DNS client release binaries locally (static, CGO disabled).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${OUT_DIR:-${ROOT_DIR}/dist}"
VERSION="${VERSION:-dev}"
mkdir -p "${OUT_DIR}"
rm -f "${OUT_DIR}"/nullroutedns-* "${OUT_DIR}/SHA256SUMS"

build() {
  local goos="$1" goarch="$2" goarm="${3:-}" suffix="" output=""
  [ -n "${goarm}" ] && suffix="v${goarm}"
  output="${OUT_DIR}/nullroutedns-${goos}-${goarch}${suffix}"
  [ "${goos}" = "windows" ] && output="${output}.exe"
  echo "Building ${goos}/${goarch}${suffix} -> ${output}"
  GOOS="${goos}" GOARCH="${goarch}" GOARM="${goarm}" CGO_ENABLED=0 \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o "${output}" "${ROOT_DIR}"
}

for arch in amd64 arm64; do
  for os in linux darwin windows freebsd; do
    build "${os}" "${arch}"
  done
done
build linux arm 7

(cd "${OUT_DIR}" && sha256sum nullroutedns-* > SHA256SUMS)
echo "Wrote ${OUT_DIR}/SHA256SUMS"
