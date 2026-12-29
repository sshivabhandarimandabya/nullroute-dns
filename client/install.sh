#!/bin/sh
# ─────────────────────────────────────────────────────────────
# NullRoute DNS installer for Linux and macOS
#
# Usage (served by your NullRoute DNS server):
#   curl -sSfL https://your-domain/install.sh | sh -s -- <profile-id> [account-token]
#
# Options:
#   --server <url>       DoH base URL (default: the server that served this script)
#   --api-server <url>   Dashboard/API base URL (default: same server)
#   --version <tag>      Install a specific release tag (default: latest)
#   --no-dns-check       Skip the post-install DNS probe
#
# Environment:
#   NULLROUTE_REPO         GitHub repo that hosts releases (owner/name)
#   NULLROUTE_DOH_SERVER   Overrides --server
#   NULLROUTE_API_SERVER   Overrides --api-server
# ─────────────────────────────────────────────────────────────
set -eu

REPO="${NULLROUTE_REPO:-__RELEASE_REPO__}"
DEFAULT_DOH_BASE="${NULLROUTE_DOH_SERVER:-__DOH_BASE__}"
DEFAULT_API_BASE="${NULLROUTE_API_SERVER:-__API_BASE__}"
LATEST_VERSION="__LATEST_VERSION__"
BINARY="nullroutedns"
INSTALL_DIR="/usr/local/bin"
SERVICE_DIR="/opt/nullroutedns"

PROFILE_ID=""
ACCOUNT_TOKEN=""
DOH_BASE="$DEFAULT_DOH_BASE"
API_BASE="$DEFAULT_API_BASE"
VERSION=""
DNS_CHECK=1

RED=''; GREEN=''; YELLOW=''; BLUE=''; BOLD=''; DIM=''; RESET=''
if [ -t 1 ]; then
    RED='\033[31m'; GREEN='\033[32m'; YELLOW='\033[33m'; BLUE='\033[34m'
    BOLD='\033[1m'; DIM='\033[2m'; RESET='\033[0m'
fi

info()    { printf "${BLUE}${BOLD}==>${RESET} %s\n" "$*"; }
success() { printf "${GREEN}${BOLD}==>${RESET}${GREEN} %s${RESET}\n" "$*"; }
warn()    { printf "${YELLOW}${BOLD}==>${RESET}${YELLOW} %s${RESET}\n" "$*"; }
error()   { printf "${RED}${BOLD}==>${RESET}${RED} %s${RESET}\n" "$*" >&2; }

has() { command -v "$1" >/dev/null 2>&1; }
as_root() { if [ "$(id -u)" -eq 0 ]; then "$@"; else sudo "$@"; fi; }
cleanup() { [ -n "${TMP_DIR:-}" ] && [ -d "$TMP_DIR" ] && rm -rf "$TMP_DIR"; return 0; }
trap cleanup EXIT

usage() {
    cat <<EOF
NullRoute DNS installer

Usage:
  curl -sSfL <server>/install.sh | sh -s -- <profile-id> [account-token] [options]

Options:
  --server <url>       DoH base URL
  --api-server <url>   Dashboard/API base URL
  --version <tag>      Release tag to install (default: latest)
  --no-dns-check       Do not wait for the local DNS proxy to answer
  -h, --help           Show this help
EOF
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --server) [ "$#" -ge 2 ] || { error "--server requires a value"; exit 1; }; DOH_BASE="$2"; shift 2 ;;
        --server=*) DOH_BASE="${1#*=}"; shift ;;
        --api-server) [ "$#" -ge 2 ] || { error "--api-server requires a value"; exit 1; }; API_BASE="$2"; shift 2 ;;
        --api-server=*) API_BASE="${1#*=}"; shift ;;
        --version) [ "$#" -ge 2 ] || { error "--version requires a tag"; exit 1; }; VERSION="$2"; shift 2 ;;
        --version=*) VERSION="${1#*=}"; shift ;;
        --no-dns-check) DNS_CHECK=0; shift ;;
        -h|--help) usage; exit 0 ;;
        -*) error "Unknown option: $1"; usage; exit 1 ;;
        *)
            if [ -z "$PROFILE_ID" ]; then PROFILE_ID="$1"
            elif [ -z "$ACCOUNT_TOKEN" ]; then ACCOUNT_TOKEN="$1"
            else error "Unexpected argument: $1"; exit 1
            fi
            shift ;;
    esac
done

if [ -z "$PROFILE_ID" ]; then
    usage
    exit 1
fi

case "$PROFILE_ID" in
    -*|*[!A-Za-z0-9_-]*) error "Invalid profile id: $PROFILE_ID"; exit 1 ;;
esac

OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$OS" in
    linux|darwin) ;;
    *) error "Unsupported OS: $OS (supported: Linux, macOS)"; exit 1 ;;
esac

ARCH=$(uname -m)
case "$ARCH" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    armv7*|armhf) ARCH="armv7" ;;
    *) error "Unsupported architecture: $ARCH"; exit 1 ;;
esac

if [ -z "$DOH_BASE" ] || [ -z "$API_BASE" ] || [ "$REPO" = "__RELEASE_REPO__" ]; then
    error "Installer is not configured. Use the install command from your NullRoute DNS dashboard."
    exit 1
fi

TMP_DIR=$(mktemp -d "${TMPDIR:-/tmp}/nullroutedns.XXXXXX")
TMP_BIN="$TMP_DIR/$BINARY"
TMP_SUMS="$TMP_DIR/SHA256SUMS"
ASSET="${BINARY}-${OS}-${ARCH}"

download() {
    url="$1"; dest="$2"; label="$3"; attempt=1
    while [ "$attempt" -le 3 ]; do
        if has curl; then
            curl -fsSL --connect-timeout 10 --max-time 300 "$url" -o "$dest" && return 0
        elif has wget; then
            wget -qO "$dest" "$url" && return 0
        else
            error "curl or wget is required"; return 1
        fi
        [ "$attempt" -lt 3 ] && warn "Retrying ${label} ($attempt/3)..." && sleep 2
        attempt=$((attempt + 1))
    done
    return 1
}

sha256_of() {
    if has sha256sum; then sha256sum "$1" | awk '{print $1}'
    elif has shasum; then shasum -a 256 "$1" | awk '{print $1}'
    elif has openssl; then openssl dgst -sha256 "$1" | awk '{print $NF}'
    else error "No SHA-256 tool found"; return 1
    fi
}

if [ -z "$VERSION" ] && [ -n "$LATEST_VERSION" ] && [ "$LATEST_VERSION" != "latest" ]; then
    VERSION="$LATEST_VERSION"
fi
if [ -z "$VERSION" ]; then
    VERSION=$(curl -sSI "https://github.com/${REPO}/releases/latest" 2>/dev/null | tr -d '\r' | awk 'tolower($1)=="location:"{print $2}' | sed 's#.*/tag/##' | head -1 || true)
fi
if [ -n "$VERSION" ]; then
    BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
else
    VERSION="latest"
    BASE_URL="https://github.com/${REPO}/releases/latest/download"
fi

printf "\n${BOLD}NullRoute DNS Installer${RESET}\n"
printf "  Version  %s\n  Platform %s/%s\n  Profile  %s\n  DoH      %s\n  API      %s\n\n" "$VERSION" "$OS" "$ARCH" "$PROFILE_ID" "$DOH_BASE" "$API_BASE"

info "Downloading ${ASSET}..."
if ! download "${BASE_URL}/${ASSET}" "$TMP_BIN" "$ASSET"; then
    error "Download failed: ${BASE_URL}/${ASSET}"
    error "Check that release assets exist in https://github.com/${REPO}/releases"
    exit 1
fi
if ! download "${BASE_URL}/SHA256SUMS" "$TMP_SUMS" "SHA256SUMS"; then
    error "Download failed: ${BASE_URL}/SHA256SUMS"
    exit 1
fi

EXPECTED=$(awk -v a="$ASSET" '$2==a || $2=="*"a {print $1; exit}' "$TMP_SUMS")
if [ -z "$EXPECTED" ]; then error "No checksum for ${ASSET} in SHA256SUMS"; exit 1; fi
ACTUAL=$(sha256_of "$TMP_BIN")
if [ "$ACTUAL" != "$EXPECTED" ]; then
    error "Checksum mismatch for ${ASSET}"
    error "expected $EXPECTED"
    error "got      $ACTUAL"
    exit 1
fi
success "Checksum verified for ${ASSET}."

dir_is_root_only() {
    [ -n "$(find "$1" -prune -user 0 ! -perm -0020 ! -perm -0002 2>/dev/null)" ]
}

as_root mkdir -p "$INSTALL_DIR"
BIN_PATH="${INSTALL_DIR}/${BINARY}"
if ! dir_is_root_only "$INSTALL_DIR"; then
    if as_root mkdir -p "$SERVICE_DIR" && as_root chown 0:0 "$SERVICE_DIR" && as_root chmod 0755 "$SERVICE_DIR" && dir_is_root_only "$SERVICE_DIR"; then
        BIN_PATH="${SERVICE_DIR}/${BINARY}"
        info "Installing to ${BIN_PATH} (linked from ${INSTALL_DIR})..."
        as_root install -m 0755 -o 0 -g 0 "$TMP_BIN" "$BIN_PATH"
        as_root ln -sf "$BIN_PATH" "${INSTALL_DIR}/${BINARY}"
    else
        warn "${INSTALL_DIR} is writable by non-root accounts; installing there anyway."
        as_root install -m 0755 "$TMP_BIN" "$BIN_PATH"
    fi
else
    info "Installing to ${BIN_PATH}..."
    as_root install -m 0755 -o 0 -g 0 "$TMP_BIN" "$BIN_PATH"
fi

if [ -x "$BIN_PATH" ] && "$BIN_PATH" version >/dev/null 2>&1; then
    info "Stopping existing service (if any)..."
    as_root "$BIN_PATH" stop >/dev/null 2>&1 || true
fi

set -- install -profile "$PROFILE_ID" -server "$DOH_BASE" -api-server "$API_BASE"
if [ -n "$ACCOUNT_TOKEN" ]; then
    TMP_TOKEN="$TMP_DIR/token"
    (umask 077 && : > "$TMP_TOKEN")
    printf '%s' "$ACCOUNT_TOKEN" > "$TMP_TOKEN"
    set -- "$@" -token-file "$TMP_TOKEN"
fi

info "Installing system service..."
if ! as_root "$BIN_PATH" "$@"; then
    error "Service installation failed."
    exit 1
fi

if [ "$DNS_CHECK" -eq 1 ]; then
    info "Waiting for local DNS proxy..."
    ok=0
    i=1
    while [ "$i" -le 30 ]; do
        if has dig && dig @127.0.0.1 example.com +short +time=2 +tries=1 >/dev/null 2>&1; then ok=1; break; fi
        if has nslookup && nslookup -timeout=2 example.com 127.0.0.1 >/dev/null 2>&1; then ok=1; break; fi
        if has host && host -W 2 example.com 127.0.0.1 >/dev/null 2>&1; then ok=1; break; fi
        if ! has dig && ! has nslookup && ! has host; then
            if as_root "$BIN_PATH" wait-ready -timeout 3s -json >/dev/null 2>&1; then ok=1; break; fi
        fi
        sleep 1
        i=$((i + 1))
    done
    if [ "$ok" -ne 1 ]; then
        if as_root "$BIN_PATH" wait-ready -timeout 20s -json >/dev/null 2>&1; then ok=1; fi
    fi
    if [ "$ok" -eq 1 ]; then
        success "Local DNS is responding."
    else
        warn "The service is installed but local DNS did not answer in time."
        warn "Check: sudo ${BINARY} status"
    fi
fi

printf "\n"
success "NullRoute DNS is active on this device."
printf "  Status     sudo %s status\n  Uninstall  sudo %s uninstall\n\n" "$BINARY" "$BINARY"
