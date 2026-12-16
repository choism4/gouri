# Security Model

This document describes what Gouri protects, how, and — just as
importantly — what it does not protect. If you find a gap between this
document and the implementation, that gap is a bug: please report it
through the process in [SECURITY.md](SECURITY.md) [VERIFY: link and
contact once published].

## Architecture in brief

- Gouri applications run a Go backend (`CGO_ENABLED=0`, no Cgo) and a
  web frontend inside the operating system's native WebView:
  WKWebView on macOS, WebView2 on Windows, WebKitGTK on Linux.
- The frontend talks to the Go backend over IPC. IPC is the security
  boundary: anything reachable through it is reachable by whatever
  content is loaded in that window.
- Frontend assets are served over the custom `gouri://` protocol
  rather than from the filesystem directly [VERIFY: exact scheme
  handling and asset origin semantics per platform].

## Threat model

Gouri's security features are designed against these threats:

1. **Untrusted or compromised web content** in a window (for example,
   a window showing remote content, or a frontend dependency that was
   compromised) attempting to reach native capabilities it should not
   have.
2. **Over-privileged windows**: a secondary window (settings, help,
   external link viewer) inheriting the full native API surface of the
   main window.
3. **Content injection**: injected scripts or resources executing in
   the app's origin.
4. **Malicious or compromised update endpoints** serving arbitrary
   code to installed applications.

Out of scope (see "What is not protected" below): a compromised
operating system, a malicious application author, and vulnerabilities
in the OS WebView engines themselves.

## IPC capabilities: `IPCPolicy` and `DisableIPC`

IPC access is controlled per window and per origin:

- **`DisableIPC`** removes IPC from a window entirely. Use it for any
  window that displays content the app does not fully control.
- **`IPCPolicy`** allows finer-grained rules: which windows and which
  origins may invoke which commands, with deny rules taking precedence
  and a fail-closed default available (`DefaultDeny`)
  [VERIFY: exact field names and matching semantics against the
  current API].
- Enforcement happens both where the bridge is injected into the
  WebView and where commands are dispatched in Go, so removing or
  tampering with the injected bridge does not grant access
  [VERIFY: confirm dual-enforcement in current implementation].

**Guidance:** treat every IPC command as a public API exposed to the
web content in that window. Validate arguments in Go, scope commands
to the minimum capability needed, and default new windows to
`DisableIPC` or a restrictive policy.

## Content Security Policy

Gouri delivers a Content-Security-Policy automatically for assets
served over `gouri://`, derived from the app's configuration
[VERIFY: config key name and default policy]. A restrictive CSP limits
where scripts, styles, and network requests may originate, reducing
the impact of content injection.

**Guidance:** keep the policy as restrictive as your frontend allows.
If you must relax it (for example, to load remote resources), prefer
narrow allowances over wildcards, and never enable inline script
execution casually [VERIFY: which relaxations are possible via
config].

## The `gouri://` protocol

Application assets are served through the `gouri://` custom scheme,
including binary payloads and range requests, without exposing the
local filesystem as a web origin [VERIFY: path traversal protections
and how asset roots are confined].

**Guidance:** anything placed in your bundled assets is readable by
the frontend. Do not bundle secrets, tokens, or private keys in
frontend assets.

## Updates: signatures are mandatory

The built-in updater verifies update artifacts with Minisign
(Ed25519) signatures:

- An update is refused unless a public key is configured and the
  signature verifies [VERIFY: config key / API name].
- There is an explicit unsafe opt-in to skip signature verification
  [VERIFY: API name]. It exists for embedders whose installer verifies
  authenticity itself. Enabling it means anyone who controls the
  update endpoint — or the network path to it — can ship arbitrary
  code to your users. Gouri logs a warning at startup when this
  opt-in is set [VERIFY].
- Protect your signing key accordingly: it is, in effect, code
  execution on every installed copy of your app. Keep it offline or
  in a secrets manager, and plan rotation before you need it
  [VERIFY: key rotation support and procedure].

## What is not protected

Honesty about limits matters more than a long feature list:

- **The Go backend is fully trusted.** IPC policy constrains web
  content, not your own Go code. A vulnerability in a command handler
  is a vulnerability in your app.
- **WebView engine vulnerabilities** (in WKWebView, WebView2, or
  WebKitGTK) are the OS vendor's to fix. Gouri inherits both their
  patches and their bugs. Keep the OS and WebView runtime updated.
- **Local attackers** with access to the user's account or machine
  are out of scope. Gouri does not sandbox your app from the user
  running it.
- **Frontend supply chain.** A compromised npm dependency runs with
  whatever IPC access its window has. `IPCPolicy` limits the blast
  radius; it does not make untrusted code safe.
- **Data at rest.** Gouri does not encrypt your app's files or
  database for you [VERIFY: whether any storage plugin offers
  encryption]. Use OS keychain/credential storage for secrets.
- **Side channels and fingerprinting** between windows or origins are
  not addressed beyond the IPC and CSP controls above [VERIFY].

## Reporting

Report vulnerabilities privately via [SECURITY.md](SECURITY.md)
[VERIFY: link and contact]. Please include reproduction steps and the
affected platform and version. We will acknowledge reports and
coordinate disclosure [VERIFY: response-time commitment, if any].
