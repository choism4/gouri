# Security Policy

## Supported Versions

| Version | Supported |
| --- | --- |
| `v0.2.x` (`main`) | Yes |
| `v0.1.x` | Security fixes backported for critical issues only |

## Reporting a Vulnerability

Please **do not** disclose security vulnerabilities in public GitHub issues or pull requests.

Report vulnerabilities privately through one of these channels:

1. **GitHub Security Advisories (preferred):** Open a private advisory at `https://github.com/choism4/gouri/security/advisories/new`.
2. **Email:** Send details to `jkya02@gmail.com` with `[Gouri Security]` in the subject line.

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
- **Linux (`WebKitGTK` / GTK3):** Loaded dynamically via `ebitengine/purego` against system `libgtk-3` and `libwebkit2gtk-4.1`/`4.0`.
- **Origin & Scheme Isolation:** Custom scheme handlers (`gouri://`) enforce path cleaning and origin boundaries; IPC commands route through `pkg/ipc.Router` with explicit handler registration and capability checks.
- **Release & Updater Integrity:** Binary self-updates verify Minisign Ed25519 signatures before atomic binary replacement.
