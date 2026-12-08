#!/usr/bin/env bash
# Checks Gouri's updater signing against the upstream Tauri implementation:
#   1. keys made by `tauri signer generate` sign with `gouri signer`, and the reverse;
#   2. both signatures pass tauri-plugin-updater's verify_signature (tools/updater-reference);
#   3. `gouri build` with bundle.createUpdaterArtifacts writes an archive, .sig and latest.json
#      that tauri-plugin-updater's manifest parsing, target lookup and verification accept.
# Needs go, cargo and npm. It builds an app but never launches it.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
cd "$REPO_ROOT"

echo "==> Building gouri and the tauri-plugin-updater reference checker"
CGO_ENABLED=0 go build -o "$WORK/gouri" ./cmd/gouri
cargo build --quiet --release --manifest-path tools/updater-reference/Cargo.toml --target-dir "$WORK/ref-target"
REF="$WORK/ref-target/release/updater-reference"

echo "==> Installing the Tauri CLI from npm"
(cd "$WORK" && npm init -y >/dev/null && npm install --silent --no-audit --no-fund @tauri-apps/cli@2 >/dev/null)
TAURI="$WORK/node_modules/.bin/tauri"
"$TAURI" --version

unset TAURI_SIGNING_PRIVATE_KEY TAURI_SIGNING_PRIVATE_KEY_PASSWORD TAURI_SIGNING_PRIVATE_KEY_PATH \
  GOURI_SIGNING_PRIVATE_KEY GOURI_SIGNING_PRIVATE_KEY_PASSWORD

echo "==> Cross-signing with keys from both CLIs"
"$TAURI" signer generate --ci -p tauri-pw -w "$WORK/tauri.key" >/dev/null
"$WORK/gouri" signer generate -p gouri-pw -w "$WORK/gouri.key" >/dev/null
head -c 262144 /dev/urandom > "$WORK/by-gouri.bin"
head -c 262144 /dev/urandom > "$WORK/by-tauri.bin"
"$WORK/gouri" signer sign -f "$WORK/tauri.key" -p tauri-pw --app-version 1.2.3 "$WORK/by-gouri.bin" >/dev/null
"$TAURI" signer sign -f "$WORK/gouri.key" -p gouri-pw --app-version 1.2.3 "$WORK/by-tauri.bin" >/dev/null
"$REF" verify "$WORK/by-gouri.bin" "$WORK/by-gouri.bin.sig" "$(cat "$WORK/tauri.key.pub")" 1.2.3
"$REF" verify "$WORK/by-tauri.bin" "$WORK/by-tauri.bin.sig" "$(cat "$WORK/gouri.key.pub")" 1.2.3
if "$REF" verify "$WORK/by-tauri.bin" "$WORK/by-gouri.bin.sig" "$(cat "$WORK/tauri.key.pub")" 1.2.3 2>/dev/null; then
  echo "FAIL: a signature verified for the wrong file" >&2
  exit 1
fi
if "$REF" verify "$WORK/by-gouri.bin" "$WORK/by-gouri.bin.sig" "$(cat "$WORK/tauri.key.pub")" 1.2.4 2>/dev/null; then
  echo "FAIL: a signature verified for the wrong version" >&2
  exit 1
fi

case "$(go env GOOS)" in
  darwin) OS=darwin INSTALLER=app ;;
  *) echo "PASS: cross-signing (updater build artifacts are checked on macOS)"; exit 0 ;;
esac
case "$(go env GOARCH)" in
  arm64) ARCH=aarch64 ;;
  amd64) ARCH=x86_64 ;;
esac

echo "==> gouri build with bundle.createUpdaterArtifacts"
"$WORK/gouri" init updemo --dir "$WORK/app" --identifier com.example.updemo --gouri-replace "$REPO_ROOT" >/dev/null
python3 - "$WORK/app/gouri.conf.json" "$(cat "$WORK/tauri.key.pub")" <<'EOF'
import json, sys
path, pubkey = sys.argv[1], sys.argv[2]
cfg = json.load(open(path))
cfg.setdefault("bundle", {})["createUpdaterArtifacts"] = True
cfg.setdefault("plugins", {})["updater"] = {"pubkey": pubkey, "endpoints": ["https://releases.example.com/latest.json"]}
json.dump(cfg, open(path, "w"), indent=2)
EOF
(cd "$WORK/app" && TAURI_SIGNING_PRIVATE_KEY="$WORK/tauri.key" TAURI_SIGNING_PRIVATE_KEY_PASSWORD=tauri-pw \
  "$WORK/gouri" build --updater-base-url https://releases.example.com/v0.1.0 --updater-notes "interop" >/dev/null)
ARCHIVE="$WORK/app/build/updemo.app.tar.gz"
"$REF" "$WORK/app/build/latest.json" "$OS" "$ARCH" "$INSTALLER" "$ARCHIVE" "$(cat "$WORK/tauri.key.pub")"

mkdir "$WORK/extract"
tar -xzf "$ARCHIVE" -C "$WORK/extract"
codesign --verify --strict --deep "$WORK/extract/updemo.app"
echo "PASS: Gouri updater artifacts verify with tauri-plugin-updater's code"
