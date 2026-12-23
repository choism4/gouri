# Slice C2: tauri-cli 2.12.6 `android init`

Translates `tauri-cli 2.12.6` `src/mobile/android/{mod,project,check_java_gradle_versions}.rs`
into `internal/port/tauricli/mobile/android/` (one Rust file to one Go file), reusing
the 40 verbatim embedded templates under `internal/port/tauricli/templates/mobile/android/`
(from PR #147). Not yet wired to `cmd/gouri`.

Branched from `choism4/port-cargomobile2-m2-android` (PR #172) with
`choism4/port-c1-build-hooks` (PR #169) merged in.

## Upstream checksums

- `tauri-cli-2.12.6.crate` SHA-256: `f3d46d3a7c79ed2dd199dc691eed0f7d1ae7d8d7516ea2ba74fe7d9ede286a7b` (verified against crates.io API and sparse index)
- All 40 files under `internal/port/tauricli/templates/mobile/android/` match `tauri-cli-2.12.6/templates/mobile/android/` byte-for-byte.

## What was translated

- `check_java_gradle_versions.go`: `CheckJavaGradleVersions`, `projectGradleVersion`, `gradleMaxSupportedJava` (Gradle 7.3–9.x; `>= 10` unmapped), `javaMajorVersion`, `javaHomeDir` (with symlink resolution and macOS `/usr/libexec/java_home` fallback), `parseJavaMajor`.
- `mod.go`: `NDKVersion` (`29.0.13846066`), `SDKVersion` (`37`), `CmdlineToolsURLForOS`, `SupportedGoTargets`, `GoArchForTarget`, `GoBuildEnvForTarget`, `GetConfig`, `EnsureEnv`, `ValidateEnv`, `DeleteCodegenVars`, `GenerateTauriProperties`, `InjectResources`, `SyncDebugApplicationIDSuffix`, `SetDebugApplicationIDSuffix`, `FindMatchingBrace`, `WriteIfChanged`.
- `project.go`: `Generate` (all 40 template files, Kotlin `.kt` relocation into `java/<identifier>/`, `gradlew` `0o755`, `app/src/main/assets` creation, `app_sources` copying, asset-pack report, idempotent rerun skipping existing files and updating `BuildTask.kt` only when bytes differ).

## Differences in `RustPlugin.kt` and `BuildTask.kt` (Go ABI build hooks)

Only these two files differ from the unmodified `tauri-cli 2.12.6` output tree
(`GenerateOptions{UseUpstreamGradleHooks: true}` renders both verbatim for differential
testing):

| File | What stays the same | What changed for Go |
|---|---|---|
| `buildSrc/src/main/java/<pkg>/kotlin/RustPlugin.kt` | Plugin ID `"rust"`, `TASK_GROUP = "rust"`, `Config.rootDirRel`, `abi` flavor dimension, `universal` + per-ABI flavors, task names `rustBuildUniversal{Debug,Release}` and `rustBuild<Arch>{Debug,Release}` wired to `merge*JniLibFolders` | Default ABI/arch/target lists narrowed to the two 16 KiB-supported Go ABIs: `arm64-v8a` (`arm64`, `aarch64`) and `x86_64` (`x86_64`, `x86_64`). Descriptions say "Go native library". |
| `buildSrc/src/main/java/<pkg>/kotlin/BuildTask.kt` | `@get:Inject execOperations`, `@Input` fields (`rootDirRel`, `projectDir`, `target`, `release`), Windows `.exe`/`.cmd`/`.bat` fallbacks, `-vv`/`-v`/`--release`/`--target` CLI flags | `runTauriCli` renamed to `runGoBuild`; validates target is `aarch64`/`aarch64-linux-android` (`GOARCH=arm64`, `ABI=arm64-v8a`) or `x86_64`/`x86_64-linux-android` (`GOARCH=amd64`, `ABI=x86_64`); sets `GOOS=android`, `GOARCH`, `CGO_ENABLED=1`, `CGO_LDFLAGS` containing `-Wl,-z,max-page-size=16384`, `GOURI_ANDROID_TARGET`, `GOURI_ANDROID_ABI`, and `GOURI_ANDROID_RELEASE`. |

`AndroidManifest.xml`, `MainActivity.kt`, `app/build.gradle.kts`, `settings.gradle`,
`gradle.properties`, `gradlew`, `gradlew.bat`, `gradle-wrapper.*`, all resources, and
all dotfiles are rendered verbatim from the upstream templates.

## Version checks and exclusions

- **Java/Gradle**: identical accept/refuse boundaries and exact warning text as upstream.
- **Java/SDK/NDK discovery**: identical lookup order, OS default paths, and refusal messages as upstream; `ValidateEnv` delegates SDK/NDK version validation (including `NDK >= r19`) to `cargomobile2/android.FromEnvWith`.
- **`tauri.properties`**: identical format (no trailing newline), `auto_increment_version_code` (with `uint32` saturation), explicit `version_code`, strict SemVer parsing, dev clamp `[1, 2100000000]`, and exact refusal errors for `0.0.0` and `> 2100000000`.
- **Retired / excluded**: `rustup target add`, `download_cmdline_tools`, interactive `sdkmanager` prompts, `configure_cargo`, `Commands::{Dev,Build,Run,AndroidStudioScript}` (slices C4/C6), interactive device/emulator prompts (C4), and `cmd/gouri` wiring (later integration).

## Idempotency on repeat runs

- Existing files (edited `AndroidManifest.xml`, extra user files, changed `MainActivity.kt`, changed `RustPlugin.kt`, read-only files) are never opened for writing or overwritten (`os.Lstat` check returns `(nil, nil)`).
- `BuildTask.kt` uses `WriteIfChanged`: unchanged bytes preserve mtime even when read-only; changed `tauri-binary`/args update it (matching `project.rs:202`).
- Interrupted first runs resume cleanly, creating only missing files while leaving partial existing files untouched.

## Not proven

- Real-device or emulator launch and runtime JNI behavior (owned by A3/A4/P1/R1a).
- Windows host execution (`gradlew.bat`, `.exe`/`.cmd`/`.bat` fallbacks, backslash path separators) is not run on Linux CI.
- Public `cmd/gouri` CLI wiring is intentionally omitted for a later integration slice.
- Release APK/AAB signing, R8 shrinking, and split APKs belong to slice C6.
