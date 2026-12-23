# Slice C6: tauri-cli 2.12.6 `android build`

Translates `tauri-cli 2.12.6` `src/mobile/android/build.rs` (plus the build-setup checks
from `src/build.rs:150-275` and `open_and_wait` / `configure_cargo` adaptations from
`src/mobile/android/mod.rs`) into `internal/port/tauricli/mobile/android/build.go`.
Branched from `choism4/port-c2-android-init` (PR #184) and not yet wired to `cmd/gouri`.

## What was translated

- `BuildOptions`, `RootBuildOptions`, `ToRootBuildOptions`, `ParseBuildArgs` (`-d`/`--debug`, repeatable multi-value `-t`/`--target`, comma-delimited `-f`/`--features`, repeatable `-c`/`--config`, `--split-per-abi`, `--apk`, `--aab`, `SkipBundle`, `-o`/`--open`, `--ci` with `CI` env default, `--ignore-version-mismatches`, and `-- <args>`).
- `ResolveBuildTargets`: defaults to `SupportedGoTargets` (`aarch64`/`arm64-v8a`, `x86_64`); unknown targets return the exact upstream error text; Rust-only ABIs (`armv7`, `i686`) return an explicit Go-support error.
- `MergeAndroidConfig`: RFC 7396-style deep merge in overlay order (base → `tauri.android.conf.json` → `-c` overlays); inline JSON strings and `.json` files work directly; `.json5`/`.toml` files delegate to an optional `parseExtra` callback.
- `SetupAndroidBuild`: optional package-version mismatch check (`--ignore-version-mismatches`), default `com.tauri.dev` refusal (exact upstream message), ASCII identifier character check, `.app` and `tauri-app` warnings, `beforeBuildCommand` hook run in `dirs.Frontend`, and `frontendDist` validation.
- `NDKClangPath` and `GoBuildCommand`: builds `go build -buildmode=c-shared` for each Go ABI target with `GOOS=android`, `GOARCH`, `CGO_ENABLED=1`, `CGO_LDFLAGS` containing `-Wl,-z,max-page-size=16384`, and `CC=<ndk>/toolchains/llvm/prebuilt/<host>/bin/<triple><minSdk>-clang(.cmd)` scoped strictly to the Go build subprocess.
- Signing secret hygiene: `IsSigningSecretKey`, `SanitizeEnvForLog`, `RedactSecrets`, `ValidateNoSigningSecretsInArgs`, `ValidateNoSigningSecretsInFile`. Signing keys and passwords are never written to `tauri.properties` or `tauri.conf.json`, never passed on command lines, and redacted from logs.
- `RunBuild`: exact sequence from `src/mobile/android/build.rs` using `util.Runner` and injectable hooks (`AcquireLock`, `WriteOptions`, `Resources`, `OpenAndroidStudio`, `LogFinished`), reusing `cmandroid.BuildAPK` and `cmandroid.BuildAAB` with `FormatFinished`.
- Ledger rows recorded in `port/ledger/tauri-cli/src/mobile/android/build.tsv`.

## Differences from upstream

- `rustup target add` and `configure_cargo` are retired; `first_target.build` is replaced by `GoBuildCommand` (`go build -buildmode=c-shared`) per Go ABI target (`aarch64`, `x86_64`).
- `GOOS`, `GOARCH`, `CGO_ENABLED`, `CGO_LDFLAGS`, and `CC` are stripped from the Gradle environment so host tools and Gradle never inherit cross-compile variables.
- `open_and_wait` invokes the injectable `OpenAndroidStudio` callback and returns instead of sleeping for 24 hours.
- `command` (CLI entry) is intentionally left unwired to `cmd/gouri` for a later integration slice.

## Not proven (requires real Gradle or a 16 KiB device)

- Real signed APK/AAB assembly, keystore decryption, and R8/ProGuard shrinking with Gradle.
- Play Store bundle validation and split-per-ABI installation across devices.
- Runtime execution and ELF `PT_LOAD` 16 KiB page-size loading on a 16 KiB Android kernel/device.
- Public `cmd/gouri` CLI wiring and real `.json5`/`.toml` overlay parser wiring.
- Launching Android Studio interactively (`-o`/`--open`).
