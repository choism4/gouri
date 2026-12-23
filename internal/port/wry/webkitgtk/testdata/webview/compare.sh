#!/bin/sh
# SPDX-License-Identifier: Apache-2.0 OR MIT
# Runs every scenario with the published wry and with the port, each on an X server of its own, and compares
# what they print. Writes only below work/. See README.md.
set -eu
cd "$(dirname "$0")"
work=$PWD/work

if [ "${1:-}" = one ]; then
	# compare.sh one <rust|go> <scenario> <number of the X server>
	home=$work/home/$2-$3
	rm -rf "$home"
	mkdir -p "$home/config" "$home/downloads" "$home/run" "$work/$2"
	chmod 700 "$home/run"
	echo "XDG_DOWNLOAD_DIR=\"$home/downloads\"" > "$home/config/user-dirs.dirs"
	status=0
	env HOME="$home" TMPDIR="$home" XDG_CONFIG_HOME="$home/config" XDG_DATA_HOME="$home/data" \
		XDG_CACHE_HOME="$home/cache" XDG_RUNTIME_DIR="$home/run" REFERENCE_DOWNLOADS="$home/downloads" \
		GDK_BACKEND=x11 LC_ALL=C.UTF-8 NO_AT_BRIDGE=1 LIBGL_ALWAYS_SOFTWARE=1 \
		timeout 90 dbus-run-session -- xvfb-run -n "$4" -s '-screen 0 1280x800x24' "$work/$2-webview" "$3" \
		> "$work/$2/$3.txt" 2> "$work/$2/$3.err" || status=$?
	# xvfb-run puts both outputs into one. The number of the process and the time are not compared, and
	# neither is what JavaScriptCore says because Go has a handler for every signal.
	sed -E 's/^\((rust|go)-webview:[0-9]+\): ([^ ]+) \*\*: [0-9:.]+: /\2: /; /^$/d; /^Overriding existing handler for signal/d' \
		"$work/$2/$3.txt" > "$work/$2/$3.tmp"
	mv "$work/$2/$3.tmp" "$work/$2/$3.txt"
	[ $status = 0 ] || echo "exit $status" >> "$work/$2/$3.txt"
	exit 0
fi

mkdir -p "$work/cargo" "$work/target" "$work/tmp"
export CARGO_HOME="$work/cargo" CARGO_TARGET_DIR="$work/target" TMPDIR="$work/tmp" CGO_ENABLED=0
echo "target: $CARGO_TARGET_DIR"
cargo build --locked --release
cp "$CARGO_TARGET_DIR/release/webkitgtk-reference" "$work/rust-webview"
# The caches and the settings of Go are below work/ too.
env GOCACHE="$work/go-cache" GOPATH="$work/go-path" GOMODCACHE="$work/go-path/pkg/mod" GOFLAGS=-modcacherw \
	XDG_CONFIG_HOME="$work/config" go build -o "$work/go-webview" ./go

scenarios="version eval scheme shared download navigation window permission release mouse drag bounds cookie order flight x11
close-started close-finished close-title close-ipc close-navigation close-window close-permission close-scheme"
rm -rf "$work/rust" "$work/go"
n=100
for s in $scenarios; do
	for side in rust go; do
		n=$((n + 1))
		echo "$side $s $n"
	done
done | xargs -P 3 -L 1 sh ./compare.sh one

if [ "${1:-}" = record ]; then
	mkdir -p recordings
	cp "$work"/rust/*.txt recordings/
fi
different=0
for s in $scenarios; do
	if diff -u "$work/rust/$s.txt" "$work/go/$s.txt"; then
		echo "equal: $s ($(wc -l < "$work/go/$s.txt") lines)"
	else
		different=$((different + 1))
	fi
done
# Another default of WebKitGTK would change both programs alike.
grep -qx 'process swap: false' "$work/go/flight.txt" || { echo "the process swap is on"; different=$((different + 1)); }
echo "$different scenarios differ"
[ $different = 0 ]
