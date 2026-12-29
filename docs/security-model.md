# Security Model

This document describes what Gouri protects, how, and — just as
importantly — what it does not protect. If you find a gap between this
document and the implementation, that gap is a bug: please report it
through the process in [../SECURITY.md](../SECURITY.md).

## Architecture in brief

- Gouri applications run a Go backend (`CGO_ENABLED=0`, no Cgo) and a
  web frontend inside the operating system's native WebView:
  WKWebView on macOS, WebView2 on Windows, WebKitGTK on Linux.
- The frontend talks to the Go backend over IPC. IPC is the security
  boundary: anything reachable through it is reachable by whatever
  content is loaded in that window.
- Frontend assets are served over the custom `gouri://` protocol
    rather than from the filesystem directly. The app origin is
  `gouri://localhost` (also reachable as `http(s)://gouri.localhost`
  where the platform requires it); Tauri's `asset://` protocol is
  disabled unless `app.security.assetProtocol.enable` is set, and then
  only serves files inside its configured scope.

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

IPC access is controlled per window and per origin.

**Which page is the application's own.** Only pages of the `gouri://`
protocol are, and documents the application itself loads with `LoadHTML`.
During development the configured `devUrl` is added, with exactly its scheme,
host and port. Every other page is a page of another site, including pages of
other servers on `localhost`. An application that delivers its interface from
an HTTP server of its own names that server:

```go
gourirt.WithLocalOrigins("http://127.0.0.1:8080")
```

A program counts as being developed while `GOURI_DEV` or `GOURI_DEV_URL` is
set, or when it uses `WithDevMode`. Programs made by `gouri build` are marked
as production builds: they ignore the two variables, and `WithDevMode` only
keeps the developer tools on. A program made with plain `go build` carries no
mark, so build releases with `gouri build`.

**What a page may call.** The application's own pages may call the commands
the application registered. Core and plugin commands (names that start with
`plugin:`) need a permission in a capability file, as in Tauri:

```json
{
  "identifier": "default",
  "windows": ["main"],
  "permissions": ["core:default"]
}
```

Save it as `capabilities/default.json` and load it in Go:

```go
//go:embed all:capabilities
var capabilities embed.FS

policy, err := ipc.LoadProjectCapabilities(capabilities, "capabilities", cfg)
// handle err
router.SetPolicy(policy)
app, err := gourirt.NewApp(gourirt.WithIPCPolicy(policy) /* ... */)
```

`gouri init` and `gouri migrate` write this code. For a migrated Tauri 2 app,
`gouri migrate` reads the Tauri dependency from `Cargo.lock`. The runtime
uses this version to expand the core permission sets and check explicit
permissions. It uses 2.12.7 when the dependency cannot be identified.
For example, `core:tray:allow-show-menu` requires 2.13 or later.

`ipc.LoadCapabilities` takes only the security settings. It keeps using
the bundled permission definitions, as do native Gouri projects without
a configured Tauri version.

- **No capability means refused.** Core and plugin commands are then denied,
  and the error names the file to add. An application that wants no checks
  says so with `ipc.AllowAll()`; pages of other sites stay refused.
- **Files.** `.json`, `.json5` and `.toml` files in the folder and its
  subfolders are read. A file that cannot be read stops the start.
  `app.security.capabilities` in `gouri.conf.json` selects capabilities by
  name or contains them, as in `tauri.conf.json`.
- **Denied commands** in a capability file are denied in every window,
  whichever windows the capability lists.
- **Own commands** need a permission (`allow-<command>`) only when
  `app.security.declaredCommands` lists them. `gouri migrate` fills the list
  from `AppManifest::commands` in the Tauri build script.
- **`DisableIPC`** removes IPC from a window entirely. Use it for any
  window that displays content the app does not fully control. The page has no
  bridge and no key. The message handler of the engine is there, as in every
  WebView, and every message to it is refused.
- **`IPCPolicy`** can also be written in Go: `CapabilityRule` values
  (`windows`, `allowedOrigins`, `allowedCommands`, `deniedCommands`, plus
  command scopes), with deny rules taking precedence. When rules are
  non-empty or `DefaultDeny` is set, a window/origin must match a rule
  permitting the command.
- **Runtime and router.** A policy can be installed with `WithIPCPolicy`,
  with `router.SetPolicy`, or both. One policy decides for all calls; two
  must both allow, every deny counts, and of the allowed paths and addresses
  only those written in both remain. `$HOME/**` in one and `$HOME/a` in the
  other allow nothing, not `$HOME/a`; write the same entry in both. An application that dispatches calls with its own function
  instead of an `ipc.Router` has to use `WithIPCPolicy`.
- **A function in front of the router.** The handler of `WithRouter`,
  `WithDirectIPCHandler` or `WithRawIPCHandler` gets every command of a page
  first, also those that the runtime carries out itself, such as
  `plugin:window|close`. If it refuses one, or answers without the router, that
  is the answer. If it passes the command to a router, the policy and the
  `CapabilityChecker` of that router decide, the runtime carries it out with the
  arguments that the router got, and the function sees the result. If no router
  has a handler for the command, each says `ERR_UNKNOWN_COMMAND`, and the
  runtime carries the command out when the function returns that answer
  unchanged. It does not if one of the routers has refused or answered the command,
  or if two were asked with different arguments. To forbid a command, answer with an error
  of your own.
  Such a function does not see the commands for dragging the window, nor
  `plugin:event|listen` and `plugin:event|unlisten` of `@tauri-apps/api`.
- **Events reach every page that listens for them.** As in Tauri, a page can listen
  with another window or `Any` as the target and then hears what `EmitTo` sends to
  that window. Deny `plugin:event|listen` in the policy for windows whose pages you
  do not trust.
- **One name, one value.** Go's `encoding/json` reads `Label` as `label`, and
  Tauri does not. A command of Tauri's core whose arguments have a name twice,
  also in another case, is refused, but for the data of an event. So is an
  argument whose name differs only in the case.
- **Dragging the window.** `plugin:window|start_dragging`,
  `plugin:window|toggle_maximize` and `plugin:window|internal_toggle_maximize`
  belong to the title bar that a page draws itself. The policy of
  `WithIPCPolicy` alone decides about them if there is one: deny them there,
  not on the router. Without it the policy of the router decides. No
  `CapabilityChecker` is asked about them, as in v0.5.0.
- Enforcement happens both where the bridge is injected into the WebView and
  where commands are dispatched in Go, so removing or tampering with the
  injected bridge does not grant access.

**Guidance:** treat every IPC command as a public API exposed to the
web content in that window. Validate arguments in Go, scope commands
to the minimum capability needed, and default new windows to
`DisableIPC` or a restrictive policy.

## Content Security Policy

Gouri delivers a Content-Security-Policy automatically for assets
served over `gouri://` when one is configured via
`app.security.csp` in `gouri.conf.json`. There is no built-in default
policy: if you do not set one, no CSP header is added, so setting a
restrictive policy is on you. A restrictive CSP limits
where scripts, styles, and network requests may originate, reducing
the impact of content injection.

**Guidance:** keep the policy as restrictive as your frontend allows.
If you must relax it (for example, to load remote resources), prefer
narrow allowances over wildcards, and never enable inline script
execution casually. The policy string is passed through as
  configured, so any relaxation you write is exactly what ships.

An application with `app.useTauriOrigin` can let Gouri name its own scripts and
styles in the policy, as Tauri does: set
`app.security.dangerousDisableAssetCspModification` to `false`, or to a list of
the directives that stay as they are written. `script-src` then gets a hash for
each script of the application, also for those inside its HTML files, and
`style-src` a new nonce with every answer for each `<style>`. Without the
setting, the policy ships as written.

## The `gouri://` protocol

Application assets are served through the `gouri://` custom scheme,
including binary payloads and range requests, without exposing the
  local filesystem as a web origin. Request paths are cleaned and
  traversal or outside-root paths are rejected; asset serving is
  confined to the bundled asset root (and, for `asset://`, to the
  configured scope).

Binary handlers (`/binary/<name>`) and files served with `WithLocalFileRoot`
answer only the application's own pages, and only those can read the answer.
One limit remains: the request of a picture, script, style sheet or media
element does not say which page it comes from. **Any page shown in a frame of
your application can start a binary handler, but not read the answer. A binary
handler must only read.** Use a command for everything that changes something.

A site that fills a whole window also receives the injected script and with it
the key that marks its calls. The key alone grants nothing: the address of the
page still decides. On Linux, however, messages of a frame carry the address of
the main page, because WebKitGTK does not name the frame. Do not show a site in
a frame of your own pages if the same run of the application has shown it as a
main page before.

**Guidance:** anything placed in your bundled assets is readable by
the frontend. Do not bundle secrets, tokens, or private keys in
frontend assets.

## Updates: signatures are mandatory

The built-in updater verifies update artifacts with Minisign
(Ed25519) signatures:

- An update is refused unless a public key is configured
  (`plugins.updater.pubkey`, or `updater.WithPublicKey` in Go) and the
  signature verifies.
- There is an explicit unsafe opt-in to skip signature verification
  (`updater.WithoutSignatureVerification()`). It exists for embedders whose installer verifies
  authenticity itself. Enabling it means anyone who controls the
  update endpoint — or the network path to it — can ship arbitrary
    code to your users. Gouri logs a warning when this opt-in is set.
- Protect your signing key accordingly: it is, in effect, code
  execution on every installed copy of your app. Keep it offline or
    in a secrets manager. A documented key-rotation procedure does not
  exist yet; plan for the possibility that rotating means shipping a
  new build with the new public key.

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
  database for you; no built-in storage plugin offers encryption
  today. Use OS keychain/credential storage for secrets.
- **Side channels and fingerprinting** between windows or origins are
  not addressed beyond the IPC and CSP controls above.

## Reporting

Report vulnerabilities privately via
[../SECURITY.md](../SECURITY.md). Please include reproduction
steps and the affected platform and version. We aim to acknowledge
reports within 48 hours and coordinate a fix before public
disclosure.
