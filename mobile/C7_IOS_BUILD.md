# iOS build and Xcode script

This is an internal translation of tauri-cli 2.12.6. Public command routing
is still pending. The headless suite uses fake tools and a loopback server.
It does not establish that Xcode or a real identity works.

## Caller contract

* Supply the project directory, initialized Apple config or config loader,
  the Apple environment and runner, and an output directory if different
  projects share build outputs. The project and that directory are locked.
  Supply the effective beforeBuildCommand as BeforeBuild, with the frontend
  directory or an explicit working directory and host platform version.
  SetupBuild may adjust features, arguments and resolved config values.
  The hook runs through the shell after the project update.
* Supply signing values through EnvLookup or an explicit Environ. An
  optional SigningDeps.EnvLookup overrides certificate and profile selection.
  The process environment contributes to filtering even when it is not
  selected for signing. API key ID and issuer are public xcodebuild
  arguments. Only a staged path is passed for the private key.
* Xcode reads resolved overlays, features and arguments from the session.
  With overlays, supply ReloadConfig, GetConfig, EnsureInit and MergeConfig
  in that order. BuildGoLib receives the resulting config metadata and
  options alongside the SDK-specific Go command. The adapter is responsible
  for applying application-specific build options. Rust features are not
  automatically Go build tags. API export needs GenerateSelfSignedP12.
* Use the host runner or a runner implementing RunContext for interruptible
  tools. Plain injected runners and callbacks must return on their own.
  Normal builds close before returning. For --open keep the context alive
  and call Close when the IDE session ends. Cancellation also closes it.
  Read the Close error to detect cleanup failures.

## Intentional differences

The build uses Go adapters, reports missing adapters and invalid targets,
and rejects binary plists before saving. Use XML plists for this slice.
The options server rejects invalid JSON before publication and shuts down
upgraded connections as well as the listener.

Unlike the upstream signing helper, this path keeps passwords out of argv.
It sends one quoted command on standard input to security -i and captures
the responses. NUL, line breaks and inputs beyond the tool's command limits
are refused. Children lose only named signing variables. Hooks and Go builds retain
unrelated variables such as NPM_TOKEN even when their values overlap a
password. The options server applies its own upstream allowlist and
secret-name exclusions. A refusal identifies the signing variable and
the destination without printing the private value. Only passwords and
key material trigger content checks. Public identifiers, profile names
and key paths can match ordinary build text. Do not log command input or captured
output in a runner. Keep the adapter and build scripts trusted.

Signed builds share a per-user lock. The private session directory holds
the staged API key, decoded certificates, a temporary keychain and a
journal of the original ordered search list and default. Temporary files
use mode 0600 inside a directory with mode 0700. Installing the profile
requires a hard link into the provisioning directory on the same volume.
A collision fails without overwriting the existing profile. Cleanup
removes only the matching profile and restores the saved keychain state.
Avoid editing the user's keychain settings during a signed build.

A killed process cannot run its cleanup. The next build using signing
inputs under the same home obtains the OS lock and recovers the journal
before installing anything. Until then private files and temporary
keychain settings may remain. If restoration fails, the build reports
the error and leaves the journal available for retry. This is recovery
on the next signed build, with no background daemon or guarantee against
disk failure. Real keychain, Xcode archive and export behavior still need
verification on a disposable macOS runner.
