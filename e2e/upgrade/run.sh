#!/usr/bin/env bash
# The page of an application goes on with what it stored when the application is built with this tree instead of
# v0.5.0. It opens windows, and leaves the profiles of dev.gouri.upgrade and upgrade.exe in the home directory.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
mkdir "$work/old"
cp -R "$root/e2e/upgrade/main.go" "$root/e2e/upgrade/page" "$work/old/"
(
  cd "$work/old"
  go mod init upgrade >/dev/null 2>&1
  go get github.com/choism4/gouri@v0.5.0 >/dev/null 2>&1
  GOFLAGS=-mod=mod CGO_ENABLED=0 go build -o upgrade.exe .
)
mkdir "$work/new"
(cd "$root" && CGO_ENABLED=0 go build -o "$work/new/upgrade.exe" ./e2e/upgrade)

# Both programs have the same name: WebKit on macOS keeps the data of a program without a bundle by it.
visits() { UPGRADE_IDENTIFIER=$identifier "$work/$1/upgrade.exe" 2>"$work/$1.log" | tr -d '\r' | sed -n 's/^SEEN //p' || true; }
number() { sed -n "s/.*\"$1\":\([0-9]*\).*/\1/p" <<<"$2"; }
status=0
# An application that is configured in Go can do without an identifier.
for identifier in dev.gouri.upgrade ''; do
  old=$(visits old)
  again=$(visits old)
  new=$(visits new)
  printf 'identifier "%s"\nv0.5.0: %s\nv0.5.0: %s\nnow:    %s\n' "$identifier" "$old" "$again" "$new"
  for store in localStorage indexedDB; do
    before=$(number "$store" "$again")
    if [ -z "$before" ] || [ "$before" -le "$(number "$store" "$old" | grep . || echo 0)" ]; then
      echo "$store: v0.5.0 itself did not keep it, so this run says nothing"
      status=1
    elif [ "$(number "$store" "$new")" != "$((before + 1))" ]; then
      echo "$store: lost by the update"
      status=1
    fi
  done
  if [ -z "$new" ]; then
    cat "$work/new.log"
    status=1
  fi
done
exit "$status"
