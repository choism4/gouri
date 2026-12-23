# Slice C6 · Android build

This is an internal translation of tauri-cli 2.12.6 `src/mobile/android/build.rs`
and the Android part of `src/build.rs::setup`. Public CLI wiring is pending.
The ledger entries are in `port/ledger/tauri-cli/src/{mobile/android/build,build}.tsv`.

## Build inputs

- `ParseBuildArgs` accepts stacked short flags, attached values, repeated targets,
  features and overlays, and preserves arguments after `--`. The CI environment
  default accepts `true` and `false`. Errors and help differ from clap.
- Give `RunBuild` the platform-adjusted base in `RawConfigJSON` and the original
  CLI overlays. It composes patches before applying merge-patch deletion to the
  base. Inline JSON is strict. A .json file can also contain JSON5. Explicit
  .json5 and .toml files require the parser callback. Each parsed overlay goes
  to the options server in order for the build Gradle starts. The Android
  metadata reader handles the fields needed here, without full schema validation.
  CLI features precede build.features in both Go tags and IDE options.
- The hook runs as one script through `sh -c` or `cmd /S /C`. Its default directory
  is the frontend. Relative hook directories resolve from the Tauri directory.
  The first selected target supplies TAURI_ENV_TARGET_TRIPLE, TAURI_ENV_ARCH,
  TAURI_ENV_PLATFORM and TAURI_ENV_FAMILY. TAURI_ENV_DEBUG is present only in
  debug. TAURI_ENV_PLATFORM_VERSION accepts a host override or uses the macOS
  product version, Windows GetVersion (manifest dependent), or VERSION_ID from
  os-release. These probes can differ from os_info and fall back to Unknown.
- Setup checks Unicode alphanumerics. The earlier cargo-mobile2 app constructor
  separately requires ASCII. The frontend check follows links, checks node_modules
  and src-tauri, and checks the target directory from --target-dir, OutDir or
  the project default. It does not run Cargo metadata.
- Go builds one c-shared library per supported ABI (aarch64 / arm64-v8a and
  x86_64) with NDK clang for minSdkVersion. The link flags preserve existing
  CGO_LDFLAGS and add `-Wl,-z,max-page-size=16384`. Gradle builds both formats
  by default. Lock and options lifetimes cover packaging. Opening the Android IDE
  is an injected callback that returns without the upstream wait loop.

## Signing boundary

One policy per RunBuild snapshots nonempty signing values from the process
and supplied environments including EnvOpts.LookupEnv and SigningEnv.
IsSigningSecretKey enumerates password and key material names. The policy
keeps overridden credentials too. Aliases and keystore paths are signing
metadata only. Hooks and Go receive independent tokens such as NPM_TOKEN,
SENTRY_AUTH_TOKEN and VITE_MAPS_API_KEY and retain PATH even on a value match.
Only Gradle receives signing variables. Commands replace the parent environment
so GOOS, GOARCH, CGO_ENABLED, CGO_LDFLAGS and CC stay scoped to Go compilation.
The policy checks caller arguments and IDE options before delivery, then
checks the version, configuration values, suffix and copied asset bytes
before writing. It excludes generated command paths, template text, JSON
field names and preexisting Gradle text so a password like android does
not reject the Android build itself. Refusals identify the variable and sink.
Refusing a later file does not roll back earlier safe writes.

Diagnostics and returned errors are filtered. Hook and compiler stdout and
stderr become visible after each subprocess exits, through callbacks or the
standard streams. Matching includes literal values and their Go JSON spellings,
longest first. JSON configuration and options also get decoded string checks.
Even one-character values count and may block unrelated builds or suppress
diagnostics. Empty values, unknown keys, arbitrary transformations, fragments
split across outputs and independent writes by tools or callbacks are outside
this guarantee. Keep credentials out of scripts and configuration.

## Evidence limits

Tests use fake tools and synthetic values. They do not establish signing,
Gradle assembly, device page-size compatibility, Play Store validation,
interactive IDE startup or the public CLI.
