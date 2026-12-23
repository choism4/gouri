# Mobile tool calls

Audited the published cargo-mobile2 0.22.5 src tree (including lib.rs, which
defines the duct extensions) and tauri-cli 2.12.6 src/mobile against duct
1.1.2. Locations below are Rust source lines. Repeated invocations and
builders are grouped with their consumers.

* Environment P inherits, V adds explicit variables, F replaces everything.
  For cargo, V includes explicit_cargo_env. Each env, vars or full_env
  applies from the outside in, so the first setter wins. At apple/target:567
  full_env erases the subsequent FORCE_COLOR setter. A value already in
  full_env survives. Duct resolves hooks in the same order, after the env.
* Streams are stdin, stdout, stderr. I inherits, D explicitly duplicates
  the corresponding parent stream, O duplicates parent stdout, C captures,
  N opens the null device. D matters when an outer expression redirects.
* Run and read wait in the calling function. SW starts and waits there,
  T starts and waits there up to three seconds, dropping on timeout.
  Live returns a handle. Detached starts and drops it (lib:47–90).
  No caller kills any of these children except the DevChild owner below.
  All exits are checked unless marked U. A dash means no before_spawn
  hook apart from detach. Other hooks append arguments only.

| cargo-mobile2 source and command | Env | IO | Operation | Hook arguments |
|---|---|---|---|---|
| android/adb/device_list:61 adb devices (std output) | V | NCC | run U | - |
| android/adb/device_name:55,96 emu name, dumpsys and get_prop:51 | V | ICC, DCC for get_prop | T | - |
| android/device:219 adb | V | ICC | T | boot animation property |
| android/device:267,451 adb | V | DDD | SW | install APK, start activity |
| android/device:319,347 bundletool or java -jar (bundletool:40,56) | P | DDD | run | build/install apks, then jar path for java |
| android/device:362 adb | V | DDD | T | wake key |
| android/device:484,511 adb pidof, logcat | V | ICC, DDD | SW, live | -, optional pid and filters |
| android/device:545 adb pipe ndk-stack | V, V plus PATH | DDD, DDD | SW | logcat -d -sym path, - |
| android/emulator/avd_list:22 emulator | V | ICC | read | - |
| android/emulator/mod:43,47,60 emulator | V | DDD | live, detached twice | - |
| android/ndk:301 readelf | P | ICC | read | - |
| android/aab:86, apk:113 via util/mod:659,671,675 gradlew or gradle | V | DDD | SW | task and verbosity |
| util/mod:665 gradlew -v | P | DDD | run | - |
| android/target:271 cargo via util/cargo:117 | V plus API, AR, CC, CXX | DDD | run | color |
| apple/cli:397 pod | P | III | run | - |
| apple/deps/mod:74, update:122 gem list, outdated | P | ICC | read | - |
| apple/deps/mod:109,118,129 install, brew list, reinstall | P | DDD | run | - |
| apple/deps/update:106 brew outdated | P | ICC | run | - |
| apple/deps/xcode_plugin:82,220 xcode-select, defaults | P | ICC | read | -, plist and key |
| apple/deps/xcode_plugin:258,270,283,295 cp, sudo cp, cp, sudo cp | P | DDD | run | plugin paths, spec paths, -, metadata paths |
| apple/device/mod:195 unzip | V | DDD | run | quiet flag, archive and destination |
| apple/device/{devicectl,ios_deploy,simctl}/device_list:294,69,78 xcrun, ios-deploy, xcrun | V | ICC | run | JSON path for devicectl only |
| apple/device/devicectl/run:93,125 pair, install | V | DDD | run | -, app and JSON path |
| apple/device/devicectl/run:161,168,199 launch or launch then idevicesyslog | V | DDD | live or SW then live | -, -, optional match |
| apple/device/ios_deploy/run:64,71,102 deploy or deploy then idevicesyslog | V | DDD | live or SW then live | bundle and mode, optional match for log |
| apple/device/simctl/mod:78 open -Ra | V | INN | run U | - |
| apple/device/simctl/mod:89 bootstatus | V | DDD | run | - |
| apple/device/simctl/mod:118,121,126,129 open Simulator or Device Hub | V | DDD | live or detached | - |
| apple/device/simctl/run:51 install | V | DDD | SW | app path |
| apple/device/simctl/run:74,81,112 launch or launch then log stream | V | DDD | live or SW then live | optional console for launch |
| apple/project:213,225 xcodegen, pod | P | DDD | run | spec path, - |
| apple/project:252 xcodebuild destinations | P | ICI | run | workspace |
| apple/system_profile:37 system_profiler | P | ICC | read | - |
| apple/target:430,461 cargo via util/cargo:117 | V, V plus cc_env | DDD | run | -, color |
| apple/target:488 xcrun runtimes | P | ICC | run | - |
| apple/target:595,687,729 xcodebuild build, archive, export | F | DDD | SW | build settings, paths, signing and action arguments |
| apple/target:626 xcrun agvtool | P | DDD | run | - |
| apple/teams:124,133 security find-certificate | P | ICC | run | - |
| util/mod:58, ln:204, git/lfs:42 rustup, ln, git lfs | P | DDD | run | - |
| util/mod:79,406, os/macos/info:6 via util/mod:494 rustc, system_profiler | P | ICI | read | - |
| util/git/mod:40,69,78 git | P | III, ICI, ICI | run, read, read | init, config name, config email |
| util/git/repo:88,148,162,166,170 git fetch, clone, fetch, reset, clean | P | III | run | - |
| util/git/repo:94,100 git rev-parse | P | ICC | run | - |
| util/git/repo:114,122 git log | P | ICI | read | - |
| util/git/submodule:155,175,198 git | P | III | run | add, update, checkout |
| os/linux/xdg:16 xdg-mime | P | ICI | read | - |
| os/linux/mod:112,163 desktop commands | P, V | NNN | detached | - |
| os/macos/mod:129,153 open, xed | V, P | NNN | detached | application and path, - |
| os/windows/mod:74,201 association, studio | P, V | NNN | detached | - |
| os/{linux,macos,windows}/mod:174,140,207 sh, command, where | P | III, DDD, III | run | - |
| os code_command via init:145 code or code.cmd | P | III | run | extension and optional force |
| update:92 cargo install | P | DDD | run | repo and features |
| doctor/section/apple:34,110,117 xcode-select, ios-deploy, xcodegen | P | DDD, ICC, ICC | run, read, read | - |

| tauri-cli mobile source and command | Env | IO | Operation | Hook arguments |
|---|---|---|---|---|
| android/android_studio_script:342,353,365 adb reverse, list, remove | V | DDO, DCC, DCC | run | - |
| android/check_java_gradle_versions:108 java_home (std output) | P | NCC | run U | - |
| android/mod:692,790 sdkmanager (std status) | P | III | run U | - |
| android/mod:1043 adb emu kill | V | III | run | - |
| ios/mod:392,440 xcodebuild download | P | IDD | run | - |
| ios/mod:418 xcrun runtimes | P | ICI | read | - |
| ios/project:216,232 xcodegen, pod | P | IDD | run | - |

The mobile CLI waits at android/cli:332 and apple/cli:378. Tauri wraps
the returned log or app handle at android/dev:411, android/run:164,
ios/dev:406 and ios/run:124. Its DevChild (mobile/mod:74–86) delegates
kill and wait to duct and records manual kills. Emulator and simulator
starts in android/mod:979,1065 and ios/mod:410 use the detached variants.
The explicit adb emu kill command stops a device, independently of Kill.

No call above prints captured stderr. android/adb/mod:39 inspects it for
unauthorized devices. The ios_deploy and simctl lists check emptiness and
log a fixed message. Inherited stderr goes straight to the parent.
Duct exit diagnostics show original argv, excluding hook arguments, env
and captured output. Callers sometimes add their own command descriptions.

On both systems Kill targets only direct children, never descendants.
An inherited capture pipe can therefore delay Wait after Kill. Dropping
a handle never kills or blocks. Duct retries reaping outstanding Unix
children on later spawns and releases Windows handles. Go reaps in a
background waiter. Duplicated descriptors override outer redirections,
including detach nulls and both ends of the Android stacktrace pipe.

## Running the comparison

From the repository root with CGO_ENABLED=0 and Cargo's default target
directory, run the following commands. Append .exe to the reference path
on Windows. The two drivers execute the same Go child with synthetic input
in temporary working directories. No mobile SDK or GUI is involved.

```sh
cargo build --locked --manifest-path port/reference/mobile-command/Cargo.toml
go run ./port/reference/mobile-command ./port/reference/mobile-command/target/debug/reference
go test -count=1 ./internal/port/cargomobile2/...
```

The table in main.go compares the two drivers' stdout and stderr byte for
byte, including diagnostics. The helper prints only named test variables.
The tree case waits for a grandchild to announce itself, kills its parent,
then releases the grandchild. The wait must see the marker written before
the grandchild closes the inherited pipe. The pipe cases check both an
ordinary connection and the duplicated endpoints from Android.

Use Cmd(AddEnv(vars), program, args...) for device commands and
Cmd(FullEnv(vars), program, args...) for replacement. For a timed adb
call, Start then WaitTimeout(3 * time.Second) returns nil, nil on timeout.
The caller owns the timeout message and decides whether to retry. Drop
the handle without Kill to match these callers. Host and Recorder both
implement Executor. Compare Recorder.Calls and Recorder.Events with the
expected commands, start/run/read choices and per-handle operations.

On Unix, detached Go launches use Setsid and a background waiter.
cargo-mobile2 forks again before setsid, so the Unix parent PID and reaping
schedule can differ. On Windows the wrapper requests CREATE_NEW_PROCESS_GROUP
and CREATE_NO_WINDOW. The comparison exercises duct, not the platform SDKs
or cargo-mobile2's Unix pre-exec hook.

## Resolution and recording

On Windows a bare name is searched in the child's PATH, the application's
directory, the system and Windows directories and then the parent's PATH.
A bare extensionless name gets .exe. Explicit .bat and .cmd files use the
system command processor and Rust's quoted command line with extensions
enabled and delayed expansion disabled. CR and LF arguments fail before
launch. The Windows driver compares duplicate tool names, a batch echo
and a refused newline against duct. Maps have no insertion order. For
case collisions within a map the last spelling in byte order supplies the
value and the first spelling supplies the name. Across setters the inner
setter still wins. Go os/exec adds SYSTEMROOT on Windows when it is absent
to support required system loading. Rust's explicit environment block
does not request this addition. The recorder records only requested keys.

Recorder pipeline responses use PipeExitCodes in left-to-right order and
leave ExitCode and Signal zero. A startup error needs no statuses.
Unsupported nested or detached pipelines and ambiguous statuses are errors.
Compare fields structurally and report only field names. Default formatting
of recorded commands, invocations and outputs suppresses their contents.
Each wait owns its own output and exit error snapshot.
