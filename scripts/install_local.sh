#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN_DIR="${GOURI_BIN_DIR:-$HOME/.local/bin}"

# Fall back to a writable user cache if the default GOMODCACHE is a dangling symlink.
DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi

mkdir -p "$BIN_DIR"

echo "==> Building gouri CLI (CGO_ENABLED=0) -> ${BIN_DIR}/gouri"
(
  cd "$REPO_ROOT"
  CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.defaultGouriRepo=${REPO_ROOT}" \
    -o "${BIN_DIR}/gouri" \
    ./cmd/gouri
)

link_skill() {
  local skill_name="$1"
  local dest_dir="$2"
  local src="${REPO_ROOT}/skills/${skill_name}"
  local dst="${dest_dir}/${skill_name}"

  if [ ! -d "$src" ]; then
    echo "FAIL: missing source skill directory ${src}" >&2
    exit 1
  fi

  if [ -L "$dst" ]; then
    rm -f "$dst"
  elif [ -d "$dst" ]; then
    echo "WARN: existing non-symlink skill directory ${dst} moved to ${dst}.bak" >&2
    rm -rf "${dst}.bak"
    mv "$dst" "${dst}.bak"
  fi

  ln -s "$src" "$dst"
}

CLAUDE_SKILLS_DIR="${HOME}/.claude/skills"
mkdir -p "$CLAUDE_SKILLS_DIR"
link_skill "tauri-to-gouri" "$CLAUDE_SKILLS_DIR"
link_skill "gouri-maintainer" "$CLAUDE_SKILLS_DIR"

AGENTS_SKILLS_DIR="${HOME}/.agents/skills"
LINKED_AGENTS=0
if [ -d "$AGENTS_SKILLS_DIR" ]; then
  link_skill "tauri-to-gouri" "$AGENTS_SKILLS_DIR"
  link_skill "gouri-maintainer" "$AGENTS_SKILLS_DIR"
  LINKED_AGENTS=1
fi

echo "==> Running smoke check from /tmp..."
SMOKE_VERSION="$(cd /tmp && "${BIN_DIR}/gouri" version)"

echo ""
echo "Gouri local installation complete:"
echo "  Binary:       ${BIN_DIR}/gouri"
echo "  Version:      $(printf '%s' "$SMOKE_VERSION" | tr '\n' ' ' | sed 's/  */ /g; s/ $//')"
echo "  Claude skills:"
echo "    - ${CLAUDE_SKILLS_DIR}/tauri-to-gouri -> ${REPO_ROOT}/skills/tauri-to-gouri"
echo "    - ${CLAUDE_SKILLS_DIR}/gouri-maintainer -> ${REPO_ROOT}/skills/gouri-maintainer"
if [ "$LINKED_AGENTS" -eq 1 ]; then
  echo "  Agent skills:"
  echo "    - ${AGENTS_SKILLS_DIR}/tauri-to-gouri -> ${REPO_ROOT}/skills/tauri-to-gouri"
  echo "    - ${AGENTS_SKILLS_DIR}/gouri-maintainer -> ${REPO_ROOT}/skills/gouri-maintainer"
fi
case ":${PATH}:" in
  *":${BIN_DIR}:"*) ;;
  *)
    echo "  Note: Add ${BIN_DIR} to your PATH (e.g., export PATH=\"${BIN_DIR}:\$PATH\")."
    ;;
esac
