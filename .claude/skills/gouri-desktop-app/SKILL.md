---
name: gouri-desktop-app
description: Greenfield playbook for building new cross-platform desktop applications from scratch with Gouri (Pure Go, CGO_ENABLED=0) and any web frontend (React, Vue, Svelte, or vanilla HTML/JS), covering scaffolding, BindStruct IPC, ipc.Channel streaming, gouri:// binary/Range delivery, security defaults, --smoke-test verification, and 3-OS packaging.
argument-hint: "<app-name> [--dir <path>] [--identifier <bundle-id>]"
---

# Gouri Greenfield Desktop App Playbook

> **Mission:** Build a new, cross-platform desktop application (`macOS`, `Windows`, `Linux`) from scratch using Pure Go (`CGO_ENABLED=0`, Go 1.25+, `Go stdlib + ebitengine/purego + golang.org/x/net`) for the native host and any web UI (React, Vue, Svelte, or vanilla HTML/JS) inside the OS WebView (`WKWebView`, `WebView2`, `WebKitGTK`).

Use this playbook for **new** desktop apps. If you are migrating an existing Rust Tauri v2 repository (`src-tauri/`), use `skills/tauri-to-gouri/SKILL.md` instead.

---

## Core Engineering Invariants

1. **Strict Zero-Cgo (`CGO_ENABLED=0`):** Never introduce `import "C"` or C/C++ linker toolchains. Keep the Go backend compilable with `CGO_ENABLED=0` across `darwin`, `windows`, and `linux` using only Go stdlib, Gouri `pkg/*`, and `github.com/ebitengine/purego` as the runtime core dependency.
2. **Keep Binary Payloads Off JSON:** Never base64-encode large images, audio, video, or binary buffers through JSON IPC. Register raw byte slices or stream providers in `pkg/ipc.BinaryRegistry` and serve them over `gouri://localhost/binary/<name>` with RFC 7233 HTTP 206 Range support.
3. **Fail-Closed Security Defaults:** Keep `app.security.csp` set in `gouri.conf.json`, set `DisableIPC: true` on untrusted or external-content windows, enforce `ipc.IPCPolicy` for multi-window or external-origin apps, and never disable mandatory Minisign Ed25519 signature verification in `pkg/plugin/updater`.
4. **Verify Every Change Against a Real OS WebView:** Run `CGO_ENABLED=0 go vet ./...`, `CGO_ENABLED=0 go test ./...`, 3-OS cross-compile checks, and `gouri dev --dir <app-dir> --smoke-test` (confirming `"event":"smoke.pass"` and exit code `0`) before declaring work complete.

---

## Step 1: Install CLI & Scaffold (`gouri init`)

Requires Go 1.25+ on macOS, Windows, or Linux (no Xcode, MSVC, MinGW, gcc, or Rust toolchain required at build time):

```sh
# Install Gouri v0.13.2 via Homebrew (macOS) or Zero-Cgo Go (macOS / Windows / Linux)
brew install choism4/tap/gouri
# or:
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.13.2

# Scaffold a new Pure Go desktop project
gouri init my-app --identifier com.example.myapp
cd my-app
```

`gouri init` writes:
- `go.mod` (`go 1.25.0`, `github.com/choism4/gouri`, `github.com/ebitengine/purego`)
- `gouri.conf.json` (product metadata, `build.frontendDist`, `app.windows[]`, `app.security.csp`)
- `main.go` (Zero-Cgo bootstrap with `//go:embed all:dist`, `//go:embed gouri*.conf.json`, `ipc.Router`, `ipc.BinaryRegistry`, `protocol.NewFromConfig`, `plugin.RegisterAllOnRouter`, and `--smoke-test` wiring)
- `dist/index.html` and `dist/app.js`

### Connecting Vite / React / Vue / Svelte

To use a modern web frontend bundler instead of static `dist/`, configure `gouri.conf.json`:

```json
{
  "productName": "my-app",
  "version": "0.1.0",
  "identifier": "com.example.myapp",
  "build": {
    "devUrl": "http://localhost:5173",
    "frontendDist": "./dist",
    "beforeDevCommand": "npm run dev",
    "beforeBuildCommand": "npm run build"
  },
  "app": {
    "windows": [
      {
        "label": "main",
        "title": "my-app",
        "width": 1024,
        "height": 720,
        "resizable": true
      }
    ],
    "security": {
      "csp": "default-src 'self' gouri: 'unsafe-inline'; img-src 'self' gouri: data: blob:; media-src 'self' gouri: blob:; connect-src 'self' gouri:"
    }
  }
}
```

Use optional OS-specific RFC 7396 merge overlays (`gouri.macos.conf.json`, `gouri.windows.conf.json`, `gouri.linux.conf.json`) for platform differences such as macOS `titleBarStyle` or OS-specific bundle metadata; `core.ParseConfigFS(configFS, runtime.GOOS)` merges them automatically.

---

## Step 2: Backend IPC (`BindStruct` + `ipc.Channel<T>`) & `gouri://` Binary Streaming

### 2.1 Expose Typed Go Services with `BindStruct`

Group commands on domain structs and bind them on `*ipc.Router`:

```go
type NotesService struct {
	store *Store
}

type SaveNoteArgs struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

func (s *NotesService) SaveNote(ctx context.Context, args SaveNoteArgs) (map[string]any, error) {
	if err := s.store.Put(ctx, args.ID, args.Body); err != nil {
		return nil, err
	}
	return map[string]any{"saved": true, "id": args.ID}, nil
}

// In main.go:
if err := router.BindStruct(&NotesService{store: store}); err != nil {
	return err
}
```

`BindStruct` is the shortest way to register commands and can generate `.d.ts` types. If the size of your app matters, register them with `ipc.Handle*` or `Bind` instead: the Go linker can then drop unused code. One call of `BindStruct` anywhere in the program takes that gain away.

You can generate TypeScript definitions from `ipc.Handle*` commands without `BindStruct` by calling `ipc.WriteRouterDTS` (or `ipc.GenerateRouterDTS`) from a Go test:

```go
func TestGenerateTypes(t *testing.T) {
	r := ipc.NewRouter()
	registerCommands(r, &AppAPI{})
	if err := ipc.WriteRouterDTS("src/gouri-commands.d.ts", r); err != nil {
		t.Fatal(err)
	}
}
```

It types `window.__GOURI__.invoke` strictly (no `cmd: string` fallback) and augments `@tauri-apps/api/core` overloads; because `@tauri-apps/api/core` keeps its own `invoke<T>(cmd: string, ...)` overload, assign `const invoke: GouriInvoke = rawInvoke;` there for strict checking. With the generated file, a helper of the page that takes the command as a plain `string` must take `keyof GouriCommands` instead (`GouriCommands` is global); without the file nothing changes. Plain `Bind` commands emit `args: unknown; result: unknown;`, and `plugin:*` / `__gouri*` commands are excluded.

Initialize non-optional Go slices as non-nil (`make([]Item, 0)`) so JSON serializes `[]` instead of `null`.

### 2.2 Stream Incremental Updates with `ipc.Channel<T>`

For progress updates, search results, or live telemetry streams from Go to the WebView, accept a typed `*ipc.Channel[T]` argument in your bound command handler and send chunks incrementally rather than buffering entire responses in memory.

### 2.3 Raw Binary & HTTP 206 Range Delivery (`pkg/ipc.BinaryRegistry`)

Register raw byte slices or stream providers on `binaries := ipc.NewBinaryRegistry()` so the native custom scheme handler (`WKURLSchemeHandler`, `WebView2` `WebResourceRequested`, `WebKitGTK` URI scheme) serves `gouri://localhost/binary/<name>` directly with RFC 7233 `Range` (`206 Partial Content`) support:

```go
binaries.Register("preview", func(ctx context.Context, params map[string]string) ([]byte, string, error) {
	data, err := renderPreview(ctx, params["id"])
	return data, "application/octet-stream", err
})
```

### 2.4 Frontend SDK (`@gouri-apps/api`)

Call backend commands, subscribe to events, and read raw binary `ArrayBuffer` responses from JavaScript/TypeScript using `@gouri-apps/api` (or `window.__GOURI__` injected by `ipc.BridgeScript()`):

```ts
import { invoke, listen, emit, fetchBinary } from "@gouri-apps/api";

const result = await invoke<{ saved: boolean }>("saveNote", {
  id: "welcome",
  body: "Hello from Pure Go",
});

const unlisten = await listen<{ status: string }>("sync:updated", (evt) => {
  console.log(evt.payload.status);
});

// Direct binary transfer over gouri://localhost/binary/preview -> ArrayBuffer
const bytes: ArrayBuffer = await fetchBinary("preview", { id: "welcome" });
```

Built-in Zero-Cgo plugins registered via `plugin.RegisterAllOnRouter` cover `dialog`, `fs` (scoped + watch), `clipboard`, `shell`, `opener`, `notification`, `os`, `process`, `event`, `window`, `tray`, `menu`, `global-shortcut`, `autostart`, `window-state`, `deep-link`, `sql`, `single-instance`, and `updater`.

---

## Step 3: Security Isolation Defaults

Apply these four defaults before shipping any desktop app:

1. **Auto-CSP (`app.security.csp`):** Define a strict `Content-Security-Policy` in `gouri.conf.json`. Gouri's `pkg/protocol` handler injects the `Content-Security-Policy` header automatically on `gouri://` asset responses.
2. **Untrusted Window Isolation (`DisableIPC`):** Set `DisableIPC: true` on `core.WindowOptions` for any window loading external or third-party URLs so the IPC bridge script is never injected into that WebView.
3. **Capabilities and `IPCPolicy`:** `gouri init` writes `capabilities/default.json` with `core:default` for the `main` window. Core and plugin commands are refused unless a capability grants them, so add the permission (for example `dialog:allow-open`) when you use a plugin, and one file per additional window. Do not switch the checks off with `ipc.AllowAll()`. Only `gouri://localhost` and, under `gouri dev`, the exact `devUrl` count as the application's own pages; name a server of your own with `gourirt.WithLocalOrigins(...)`. For rules written in Go, configure `gourirt.WithIPCPolicy(...)` with explicit `DisableIPCWindows` and ordered `CapabilityRule` entries (`Windows` globs, `AllowedOrigins`, `AllowedCommands`, `DeniedCommands`, `DefaultDeny: true`). Gouri enforces policies at both WebView injection and Go `Router` dispatch.
4. **Mandatory Minisign Updater Signatures:** Configure `plugins.updater.pubkey` in `gouri.conf.json` (or `updater.WithPublicKey`) using keys generated by `gouri signer generate` (format-compatible with `tauri signer`). `pkg/plugin/updater` refuses unsigned updates by default—never opt into `updater.WithoutSignatureVerification()` unless an external signed installer verifies authenticity independently.

---

## Step 4: Fast Verification Gate (`go test` + `--smoke-test`)

Run static, unit, cross-compile, and live WebView verification on every change:

```sh
# 1. Zero-Cgo vet and unit tests
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./...

# 2. Verify 3-OS Zero-Cgo compilation from any host OS
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...

# 3. Boot a real native WebView, verify IPC, emit JSON, and exit 0
# (On headless Linux CI, prefix with: dbus-run-session -- xvfb-run -a)
gouri dev --dir . --smoke-test
```

Confirm stdout/stderr includes `"event":"smoke.pass"` and the command exits `0`. Across parallel git worktrees, Go's shared lock-free `GOCACHE` keeps rebuilds fast without duplicating multi-gigabyte build directories.

Go keeps what it compiles for each folder separately when you call `go test`, `go vet` or `go build` yourself. With many worktrees or agents, run `go env -w GOFLAGS=-trimpath` once on the computer: then they share it, and the cache does not grow with every folder. `gouri dev` and `gouri build` do this by themselves.

---

## Step 5: Packaging Native 3-OS Installers (`gouri build`)

Configure `bundle.targets` (`"all"` or a subset of `app`, `dmg`, `deb`, `appimage`, `nsis`, `msi`) and optional `bundle.createUpdaterArtifacts` in `gouri.conf.json`, then run `gouri build`:

```sh
# Build native bundle and configured installers for the host OS
gouri build --dir .

# Override installer targets explicitly
gouri build --dir . --bundles dmg
# Linux:   gouri build --dir . --bundles deb,appimage
# Windows: gouri build --dir . --bundles nsis,msi

# macOS release signing, Hardened Runtime, DMG, and Apple notarization
gouri build --dir . --hardened-runtime --dmg --notarize --notary-profile "<profile>"
```

- **macOS:** Stripped `.app` bundle, inside-out codesigning, Hardened Runtime, optional `.dmg` and notarization (requires `--notarize`; accepts `--notary-profile` / `GOURI_NOTARY_PROFILE`, `APPLE_ID` + `APPLE_PASSWORD` + `APPLE_TEAM_ID` with `GOURI_APPLE_*` overrides and `APPLE_APP_SPECIFIC_PASSWORD` fallback, or `APPLE_API_KEY` + `APPLE_API_ISSUER` + optional `APPLE_API_KEY_PATH`), plus signed `.app.tar.gz` + `latest.json` when `bundle.createUpdaterArtifacts` is enabled.
- **Windows:** Native GUI `.exe` with embedded icon and manifest, NSIS `-setup.exe` (requires `makensis`), and WiX `.msi`. End-user machines load Microsoft Edge `WebView2` dynamically at runtime.
- **Linux:** Stripped ELF binary, pure-Go `.deb`, and `.AppImage` (requires `mksquashfs`). End-user machines need system `libgtk-3` and `libwebkit2gtk-4.1` at runtime.

---

## When to Recommend Another Framework

Be transparent with the user before scaffolding if their requirements fall outside Gouri's scope:
- **iOS / Android mobile targets, smaller binaries, Brotli-compressed large JS bundles, lower memory use, or zero-GC CPU/DSP hot loops:** Recommend **Rust Tauri v2** (or Gouri's Rung 2 `cdylib` hybrid pattern if only a compute core needs Rust).
- **Single pinned Chromium engine identical across every OS version:** Recommend **Electron**.
- **Existing Wails v2 codebase or templates where Cgo toolchains are already acceptable:** **Wails v2** remains a mature Go option.
