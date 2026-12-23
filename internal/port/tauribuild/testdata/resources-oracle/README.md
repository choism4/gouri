# Resources Oracle Recorder (`tauri-utils 2.10.4`)

This program records the 1,043 resource-resolution cases using the unmodified
`tauri-utils = 2.10.4` crate (`ResourcePaths::new` and `ResourcePaths::from_map`).

The fixture creates `assets/A.TXT` beside `assets/a.txt` in the same way on
every operating system:

- On a **case-insensitive** filesystem (e.g. default macOS APFS), writing
  `assets/A.TXT` overwrites `assets/a.txt`, and `Assets/a.txt` / `ASSETS/*.txt`
  resolve to `assets/`. Recorded in `../resources_oracle.jsonl`.
- On a **case-sensitive** filesystem (e.g. Linux ext4), `assets/a.txt` and
  `assets/A.TXT` coexist as separate files, and `Assets/a.txt` / `ASSETS/*.txt`
  fail as missing. Recorded in `../resources_oracle_linux.jsonl`.

`TestResourcesOracle1043` probes the temporary fixture directory directly
(creating `a.txt` and checking whether `A.TXT` exists) to pick the matching
recording, rather than branching on `runtime.GOOS`.

## Re-recording

Set `CARGO_TARGET_DIR` to a scratch directory you own and run:

```sh
cargo run --locked --release -- ../resources_oracle.jsonl /path/to/out.jsonl
```

On GitHub Actions, `.github/workflows/resources-oracle-linux.yml` runs this on
`ubuntu-latest`, diffs the output against `../resources_oracle_linux.jsonl`,
and uploads the generated file as an artifact.
