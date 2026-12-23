#!/bin/sh
set -eu
cd "$(dirname "$0")"
mkdir -p work
export TMPDIR="$PWD/work"
echo "adf07efb82783be5815a88c30d3dfb4f1d7a731612444bddf72f30bdf3628365  upstream_mnemonic.rs" | shasum -a 256 -c -
rustc --edition 2021 mnemonic.rs -o work/mnemonic
work/mnemonic > mnemonic.tsv
