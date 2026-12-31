# Security Policy

## Supported Versions

| Version | Supported |
| --- | --- |
| `v0.13.x` (`main`) | Yes |
| `v0.12.x` | Yes |
| `v0.11.x` | Yes |
| `v0.10.x` | Yes |
| `v0.9.x` | Yes |
| `v0.8.x` | Yes |
| `v0.7.x` | No. Update to `v0.8.0` for the Windows installer protection in `pkg/plugin/updater` |
| `v0.6.x` | No. Update to `v0.8.0`: an application needs no change for it |
| `v0.5.x` | No. Security fixes are in `v0.6.0` |
| `v0.4.x` and earlier | No. Update to `v0.8.0`: these versions have known security problems |

`go.mod` of your project names the Gouri version your application contains. To
raise it, run `go get github.com/choism4/gouri@v0.13.1` in the project folder
and build again. `go version -m <program>` shows the version in a finished program.
See [CHANGELOG.md](CHANGELOG.md) for what an application has to change.

## Reporting a Vulnerability

Please **do not** disclose security vulnerabilities in public GitHub issues or pull requests.

Report vulnerabilities privately by email to `jkya02@gmail.com`, with `[Gouri Security]` in the subject line.

Please include:
- Gouri version or commit SHA (`gouri version`)
- Target OS and architecture (`darwin/arm64`, `windows/amd64`, `linux/amd64`, etc.)
- Minimal reproduction steps or proof-of-concept
- Potential impact (IPC origin bypass, custom scheme traversal, updater signature verification, FFI memory corruption, etc.)

We aim to acknowledge reports within 48 hours and coordinate a fix before public disclosure.

## Zero-Cgo / `purego` Security Model

Gouri avoids C/C++ build toolchains (`CGO_ENABLED=0`) and interacts with OS native frameworks directly from Go:

- **macOS (`WKWebView` / AppKit):** Loaded dynamically via `ebitengine/purego` and dispatched onto the locked main OS thread (`objc.DispatchMainSync`) inside explicit autorelease pools.
- **Windows (`WebView2` / Win32):** Loaded dynamically via pure-Go `syscall` DLL lookups and COM vtable calls.
- **Linux (`WebKitGTK` / GTK3):** Loaded dynamically via `ebitengine/purego` against system `libgtk-3` and `libwebkit2gtk-4.1`.
- **Origin & Scheme Isolation:** Custom scheme handlers (`gouri://`) enforce path cleaning and origin boundaries; IPC commands route through `pkg/ipc.Router` with explicit handler registration and capability checks.
- **Linux media loopback:** WebKitGTK cannot play `<video>`/`<audio>` from a custom scheme, so on Linux the runtime serves `gouri://` and `asset://` media through an HTTP server on `127.0.0.1` with a random port and a per-launch 256-bit token in the path. It accepts only GET/HEAD with its own `Host`, refuses an `Origin`/`Referer` other than `gouri://localhost`, runs the same scheme handler (so the same `assetProtocol` scope), and passes on only `audio/*`/`video/*` responses. The token is the only credential: a process running as the same user that obtains it (for example by reading the WebKit process's memory) can read in-scope media for the life of the app. That process could already read those files directly, so this does not cross a user boundary. Processes of other users cannot read the token.
- **Release & Updater Integrity:** Binary self-updates verify Minisign Ed25519 signatures before atomic binary replacement.
