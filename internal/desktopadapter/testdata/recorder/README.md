# Recorder for the configuration

Writes down what the published `tauri-utils` 2.10.4 answers, for `config_test.go`:

- `tauri`: how it reads each case of `../cases.json` with its platform files, for macOS, Windows and Linux
- `accepted`: whether it reads the configurations in `../converted.json`, which the Go conversion made, and
  writes the same ones again

Values that are the default are left out, except labels. The program opens no window and makes no web view.

Run it in this directory with Rust 1.98.1 and a network connection:

```sh
export CARGO_HOME="$PWD/out/cargo-home" CARGO_TARGET_DIR="$PWD/out/target"
cargo run --locked
```

It writes below `out` only, the downloaded crates and the build included. `out/recording.json` is
`../recording.json`. Copy it to update that file, and delete `out` afterwards.

After a change of `../cases.json` or of the conversion, write `../converted.json` first, in
`internal/desktopadapter`:

```sh
go test -run TestConvertedConfigs -update .
```
