# Upstream Mobile Templates Attribution

The `android/` (40 files) and `ios/` (28 files) directories are copied verbatim
from `tauri-cli 2.12.6` (`templates/mobile/`), sha256 of the published crate
archive: `f3d46d3a7c79ed2dd199dc691eed0f7d1ae7d8d7516ea2ba74fe7d9ede286a7b`.

- Copyright 2019-2024 Tauri Programme within The Commons Conservancy
- SPDX-License-Identifier: Apache-2.0 OR MIT
- License texts: [`../../LICENSE-APACHE-2.0`](../../LICENSE-APACHE-2.0), [`../../LICENSE-MIT`](../../LICENSE-MIT)

In slice C1 these templates are rendered verbatim (including upstream's Rust
build hooks) for byte-for-byte parity verification against the real `tauri-cli`
rendering code. Later slices C2 and C3 replace the Rust build hooks:

- `android/buildSrc/src/main/kotlin/BuildTask.kt` (invokes `tauri android android-studio-script` / Cargo)
- `android/buildSrc/src/main/kotlin/RustPlugin.kt` (registers `rustBuild*` Gradle tasks and Cargo targets)
- `android/app/build.gradle.kts` (`rust { rootDirRel = ... }` block and `id("rust")` plugin)
- `ios/project.yml` (`Build Rust Code` pre-build script invoking `tauri ios xcode-script`, `libapp.a` static lib linking, and `RUST_BACKTRACE`/`RUST_LOG` env vars)
- `ios/Sources/{{app.name}}/main.mm` and `bindings/bindings.h` (native bootstrap calling `start_app`; reused with Go export in slice I1/C3)
