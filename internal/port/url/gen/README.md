# Unicode Table Generator

`gen_tables.rs` regenerates the Unicode 18.0.0 / CLDR 49.0.0 lookup tables used by:

- `internal/port/url/idna_table_gen.go` (UTS-46 mapping, ignored/disallowed sets, NFC decompositions/compositions, CCC, bidi, joining, mark, virama)
- `internal/port/urlpattern/id_table_gen.go` (`ID_Start` and `ID_Continue` ranges)

## Pinned Crate Versions

These match a fresh lockfile resolving `tauri = "=2.12.7"`:

- `icu_normalizer = "=2.4.0"`
- `icu_properties = "=2.4.0"`

Note: the published `tauri-cli 2.12.6` and packaged `tauri 2.12.7` lockfiles pin `url 2.5.8`, `icu_normalizer 2.1.1`, and `icu_properties 2.1.2`. A fresh `tauri = "=2.12.7"` resolution produces `url 2.5.9` and ICU `2.4.0`, which this repository targets.

## Regeneration Steps

1. Create a scratch Cargo binary crate outside this repository with:

```toml
[package]
name = "gen_tables"
version = "0.1.0"
edition = "2021"

[dependencies]
icu_normalizer = "=2.4.0"
icu_properties = "=2.4.0"
```

2. Copy `gen_tables.rs` to `src/main.rs` in that crate.
3. Run it with output paths pointing to the two generated Go files:

```sh
cargo run --release -- \
  /path/to/repo/internal/port/url/idna_table_gen.go \
  /path/to/repo/internal/port/urlpattern/id_table_gen.go
```

4. Run the package tests with `CGO_ENABLED=0 go test ./internal/port/url/... ./internal/port/urlpattern/...`.
