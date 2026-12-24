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
	echo "$status" > "$work/$2/$3.status"
	exit 0
fi

scenarios="version eval scheme shared download navigation window permission release mouse drag bounds cookie order flight x11
close-started close-finished close-title close-ipc close-navigation close-window close-permission close-scheme"

# ending prints how a scenario ends that has done all of its work: its last step, and on a second line how a line of
# that step begins.
ending() {
	case $1 in
	version) printf '%s\n' '' 'version: 3 parts' ;;
	eval) printf '%s\n' '# html' 'url: about:blank' ;;
	scheme) printf '%s\n' '# answered after the web view has gone' ;;
	shared) printf '%s\n' '# the context has gone' 'title: second "four"' ;;
	download) printf '%s\n' '# refused' 'download: c completed ' ;;
	navigation) printf '%s\n' '# history' 'url: app://localhost/two' ;;
	window) printf '%s\n' '# the opener' 'eval: "one"' ;;
	permission) printf '%s\n' '# default' 'ipc: app://localhost/one "position ' ;;
	release) printf '%s\n' '# released' 'references: context at the end ' ;;
	mouse) printf '%s\n' '# forward' 'url: app://localhost/two' ;;
	drag) printf '%s\n' '# drop' 'drag: drop [' ;;
	bounds) printf '%s\n' '# devtools' 'devtools: true' ;;
	cookie) printf '%s\n' '# cookies' 'cookies: cleared: 0' ;;
	order) printf '%s\n' '# frame' 'frame,' ;;
	flight) printf '%s\n' '# other' 'flight: from another page ' ;;
	x11) printf '%s\n' '# closed' 'window: true' ;;
	close-*) printf '%s\n' '# another web view' 'load: again finished app://localhost/two' ;;
	*) return 1 ;;
	esac
}

# ended says what is wrong with the run of one side: compare.sh compares only runs that came to their end. Two
# programs that both hang, or both fail at once, print the same.
ended() { # <rust|go> <scenario>
	out=$work/$1/$2.txt
	good=0
	status=$(cat "$work/$1/$2.status" 2> /dev/null || echo missing)
	[ "$status" = 0 ] || { echo "$1 $2: exit status $status"; good=1; }
	[ -s "$out" ] || { echo "$1 $2: no output"; return 1; }
	if grep '^timeout: ' "$out"; then
		echo "$1 $2: a step did not end"
		good=1
	fi
	step=$(ending "$2" | sed -n 1p)
	text=$(ending "$2" | sed -n 2p)
	STEP=$step TEXT=$text awk '
		/^# / { last = $0; found = 0 }
		index($0, ENVIRON["TEXT"]) == 1 { found = 1 }
		END { exit !(last == ENVIRON["STEP"] && (found || ENVIRON["TEXT"] == "")) }
	' "$out" || { echo "$1 $2: does not end with '$step' and '$text'"; good=1; }
	case $2 in
	close-*) grep -qx "close: in ${2#close-} true" "$out" || { echo "$1 $2: the web view was not closed in the handler"; good=1; } ;;
	esac
	return $good
}

# compare.sh check compares what an earlier run has left in work/.
if [ "${1:-}" != check ]; then
	mkdir -p "$work/cargo" "$work/target" "$work/tmp"
	export CARGO_HOME="$work/cargo" CARGO_TARGET_DIR="$work/target" TMPDIR="$work/tmp" CGO_ENABLED=0
	echo "target: $CARGO_TARGET_DIR"
	cargo build --locked --release
	cp "$CARGO_TARGET_DIR/release/webkitgtk-reference" "$work/rust-webview"
	# The caches and the settings of Go are below work/ too.
	env GOCACHE="$work/go-cache" GOPATH="$work/go-path" GOMODCACHE="$work/go-path/pkg/mod" GOFLAGS=-modcacherw \
		XDG_CONFIG_HOME="$work/config" go build -o "$work/go-webview" ./go

	rm -rf "$work/rust" "$work/go"
	n=100
	for s in $scenarios; do
		for side in rust go; do
			n=$((n + 1))
			echo "$side $s $n"
		done
	done | xargs -P 3 -L 1 sh ./compare.sh one
fi

bad=0
for s in $scenarios; do
	complete=yes
	ended rust "$s" || complete=no
	if [ "${1:-}" = record ] && [ $complete = yes ]; then
		mkdir -p recordings
		cp "$work/rust/$s.txt" recordings/
	fi
	ended go "$s" || complete=no
	if [ $complete = no ]; then
		bad=$((bad + 1))
		echo "not compared: $s"
		diff -u "$work/rust/$s.txt" "$work/go/$s.txt" || true
	elif diff -u "$work/rust/$s.txt" "$work/go/$s.txt"; then
		echo "equal: $s ($(wc -l < "$work/go/$s.txt") lines)"
	else
		bad=$((bad + 1))
	fi
done
# Another default of WebKitGTK would change both programs alike.
grep -qx 'process swap: false' "$work/go/flight.txt" || { echo "the process swap is on"; bad=$((bad + 1)); }
echo "$bad scenarios differ or did not end"
[ $bad = 0 ]
