# Tauri global scripts

Each gzip file contains an unmodified `crates/tauri/scripts/bundle.global.js`
from the matching [Tauri release tag](https://github.com/tauri-apps/tauri/tags).
These scripts are licensed under Apache-2.0 OR MIT. The file name uses the
first release with those bytes. For example, 2.9.4 through 2.10.3 share
the [2.9.4 script](https://github.com/tauri-apps/tauri/blob/tauri-v2.9.4/crates/tauri/scripts/bundle.global.js).
The 2.12.6 and 2.13.0 groups use the two plain files in the parent directory.

To compare a file to a local Tauri checkout, run from this directory with
`TAURI_SRC` set to the checkout path.

```sh
set -eu
for f in *.js.gz; do
  version=${f%.js.gz}
  test "$(gzip -dc "$f" | git hash-object --stdin)" = \
    "$(git -C "$TAURI_SRC" rev-parse "tauri-v$version:crates/tauri/scripts/bundle.global.js")"
done
```

For a new distinct script, save the output of `git show` for the tagged path
using `gzip -n -9`. Update the descending version boundaries in
[the selector](../../bundle_global.go) and record the SHA-256 of the original
JavaScript in [the release tests](../../bundle_global_test.go). Run
`go test ./internal/port/tauri -run GlobalTauri` from the module root.
