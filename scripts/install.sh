#!/bin/sh
set -eu

# Gouri CLI installer (POSIX sh).
# Downloads the latest prebuilt release binary from GitHub (choism4/gouri)
# for supported POSIX platforms (darwin/arm64, linux/amd64, linux/arm64), or
# falls back cleanly to `CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@latest`.
#
# Environment variables:
#   GOURI_BIN_DIR  Destination directory (default: /usr/local/bin if writable, else ~/.local/bin)
#   GOURI_VERSION  Release tag to install (default: latest, e.g. v0.13.2)

REPO="choism4/gouri"
VERSION="${GOURI_VERSION:-latest}"

log() {
  printf '%s\n' "$*"
}

err() {
  printf 'gouri install: %s\n' "$*" >&2
}

detect_os() {
  os="$(uname -s | tr '[:upper:]' '[:lower:]')"
  case "$os" in
    darwin) printf 'darwin' ;;
    linux)  printf 'linux' ;;
    *)      printf '%s' "$os" ;;
  esac
}

detect_arch() {
  arch="$(uname -m)"
  case "$arch" in
    arm64|aarch64) printf 'arm64' ;;
    x86_64|amd64)  printf 'amd64' ;;
    *)             printf '%s' "$arch" ;;
  esac
}

choose_bin_dir() {
  if [ -n "${GOURI_BIN_DIR:-}" ]; then
    printf '%s' "$GOURI_BIN_DIR"
    return
  fi
  if [ -d "/usr/local/bin" ] && [ -w "/usr/local/bin" ]; then
    printf '/usr/local/bin'
    return
  fi
  printf '%s/.local/bin' "$HOME"
}

download_file() {
  url="$1"
  dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$url" -o "$dest"
    return $?
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
    return $?
  else
    return 127
  fi
}

fallback_go_install() {
  if ! command -v go >/dev/null 2>&1; then
    err "No prebuilt binary available for ${OS}/${ARCH} and 'go' was not found in PATH."
    err "Install Go 1.25+ from https://go.dev/dl/ and re-run:"
    err "  CGO_ENABLED=0 go install github.com/${REPO}/cmd/gouri@latest"
    exit 1
  fi

  mod_ref="latest"
  if [ "$VERSION" != "latest" ]; then
    mod_ref="$VERSION"
  fi

  log "==> Falling back to CGO_ENABLED=0 go install github.com/${REPO}/cmd/gouri@${mod_ref}"
  mkdir -p "$BIN_DIR"
  CGO_ENABLED=0 GOBIN="$BIN_DIR" go install "github.com/${REPO}/cmd/gouri@${mod_ref}"
}

OS="$(detect_os)"
ARCH="$(detect_arch)"
BIN_DIR="$(choose_bin_dir)"

TMP_DIR="$(mktemp -d 2>/dev/null || mktemp -d -t gouri-install)"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT INT TERM

INSTALLED=0
ASSET="gouri-${OS}-${ARCH}"
if [ "$VERSION" = "latest" ]; then
  URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
else
  URL="https://github.com/${REPO}/releases/download/${VERSION}/${ASSET}"
fi

SUPPORTED_PREBUILT=0
case "${OS}/${ARCH}" in
  darwin/arm64|linux/amd64|linux/arm64)
    SUPPORTED_PREBUILT=1
    ;;
esac

if [ "$SUPPORTED_PREBUILT" -eq 1 ]; then
  log "==> Downloading ${ASSET} (${VERSION}) from ${URL}"
  STAGE_BIN="${TMP_DIR}/gouri"
  if download_file "$URL" "$STAGE_BIN" && [ -s "$STAGE_BIN" ]; then
    mkdir -p "$BIN_DIR"
    chmod 0755 "$STAGE_BIN"
    mv "$STAGE_BIN" "${BIN_DIR}/gouri"
    INSTALLED=1
  else
    log "==> Prebuilt release asset unavailable; switching to go install fallback..."
  fi
fi

if [ "$INSTALLED" -ne 1 ]; then
  fallback_go_install
fi

DEST="${BIN_DIR}/gouri"
if [ ! -x "$DEST" ]; then
  err "Installation finished but ${DEST} is not executable."
  exit 1
fi

log ""
log "Installed gouri to: ${DEST}"
"$DEST" version || true

case ":${PATH}:" in
  *":${BIN_DIR}:"*) ;;
  *)
    log ""
    log "Add ${BIN_DIR} to your PATH to run 'gouri' directly:"
    log "  export PATH=\"${BIN_DIR}:\$PATH\""
    ;;
esac
