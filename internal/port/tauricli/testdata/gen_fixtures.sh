#!/usr/bin/env bash
# Regenerates internal/port/tauricli/testdata/fixtures using the real pinned
# cargo-mobile2 0.22.5, handlebars 6.3.0, and heck 0.5.0 crates.
#
# Usage:
#   CARGO_HOME=/path/to/cargo-home CARGO_TARGET_DIR=/path/to/target \
#     ./internal/port/tauricli/testdata/gen_fixtures.sh
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PKG_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
TEMPLATES_DIR="$PKG_DIR/templates/mobile"
OUT_DIR="$SCRIPT_DIR/fixtures"

cargo run --manifest-path "$SCRIPT_DIR/fixturegen/Cargo.toml" -- "$TEMPLATES_DIR" "$OUT_DIR"
