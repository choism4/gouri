# Tauri plugin scripts

When an imported app enables `app.withGlobalTauri`, `Cargo.lock` selects
the JavaScript distributed with the Rust plugin. This is independent of
the version of the app's npm package. Plugin registration, app permissions
and the implementation of each command are separate.

[The index](testdata/releases.tsv) lists 346 releases of 21 plugins.
It includes older releases still used in lockfiles. Each row identifies
a crates.io archive and its unmodified `api-iife.js` by SHA-256. For example,
the [fs 2.4.5 crate](https://crates.io/crates/tauri-plugin-fs/2.4.5)
provides an earlier filesystem API.

Each compressed file under [scripts](scripts) groups releases with identical
scripts. We omit scripts already in the corresponding `internal/port`
package. Unlocked and unrecognized versions use that package's script.
A version cannot supply a URL, path or arbitrary JavaScript at runtime.

## Updating the archive

1. Check the new release's crate checksum against the Cargo registry index.
   Extract `api-iife.js` from that exact package, verify that `build.rs`
   registers it and append the crate and script digests to the index.
2. Run `python3 internal/tauriguest/pack.py /path/to/registry/src/index`
   from the module root with the extracted packages for all listed
   releases. The script verifies the source digest before packing each file.
3. Run `go test ./internal/tauriguest ./internal/desktopadapter`.
   The tests compare the uncompressed scripts with the index offline.
   Repeat the packaged app comparison for any changed commands.

Upstream source is available in [Tauri's plugin workspace](https://github.com/tauri-apps/plugins-workspace).
The scripts are distributed under the [MIT license](LICENSE-MIT).
