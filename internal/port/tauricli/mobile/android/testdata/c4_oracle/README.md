# Slice C4 Rust Oracle

The JSON fixture uses the versions in this directory’s lock file. Only the fuzzy matcher has the exact version from the tauri-cli 2.12.6 lock file.
- `sublime_fuzzy 0.7` (`best_match`)
- `url 2.5.9` (`Url::parse`, `host`, `port_or_known_default`, `set_ip_host`)
- `serde_json 1.0.157`

## Regenerating

Run from this directory (writes only below this directory):

```sh
CARGO_HOME=./.cargo-home CARGO_TARGET_DIR=./.target cargo run --offline > recordings.json
```

(On first run without cached crates, omit `--offline`.)

Delete `./.cargo-home` and `./.target` afterwards when cleaning up caches.

## Scope / Limitations

`tauri-cli 2.12.6` exposes `dev`, `run`, `android_studio_script`, `device_prompt`, and
`write_options`/`fetch_options` as private functions inside a CLI crate coupled to
`adb`, emulators, Android Studio, and interactive terminals. Those orchestration flows
are covered by headless Go unit tests, real loopback WebSocket JSON-RPC tests, and
real subprocess interruption tests on macOS and Windows.

## Additional score table

From this directory, use a fresh scratch folder for the published source and compiler output.
The checksum comes from the tauri-cli 2.12.6 lock file. These 357 pairs include ties, spaces,
Unicode and matches with negative scores. A dash records no match.

```sh
set -eu
work=$(mktemp -d ./scores.XXXXXXXX)
curl -fsSL https://static.crates.io/crates/sublime_fuzzy/sublime_fuzzy-0.7.0.crate -o "$work/source.crate"
echo "fa7986063f7c0ab374407e586d7048a3d5aac94f103f751088bf398e07cd5400  $work/source.crate" | shasum -a 256 -c -
tar xf "$work/source.crate" -C "$work"
rustc --edition=2015 --crate-type=rlib --crate-name sublime_fuzzy "$work/sublime_fuzzy-0.7.0/src/lib.rs" -o "$work/libsublime_fuzzy.rlib"
rustc --edition=2021 scores.rs --extern sublime_fuzzy="$work/libsublime_fuzzy.rlib" -o "$work/scorer"
"$work/scorer" > "$work/scores.tsv"
cmp "$work/scores.tsv" scores.tsv
```
