# Models recorder (`tauri-plugin-notification 2.8.1`)

This program includes the unmodified `src/models.rs` of the crate and records how it reads and writes
the values in `../models_cases.jsonl`. `TestModelsOracle` compares the translation with the recording.

To record again, set `NOTIFICATION_SRC` to the `src` directory of the crate and `CARGO_TARGET_DIR` to a
scratch directory, and run:

```sh
cargo run --locked < ../models_cases.jsonl > ../models_oracle.jsonl
```
