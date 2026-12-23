# Tauri runtime seam (experiment)

Question: can Rust code written against Tauri's `AppHandle`, `WebviewWindow`,
events and `run_on_main_thread` keep compiling unmodified while Go owns the only
application object, event loop, windows and webviews?

This directory answers it with a prototype. It is not wired into Gouri and not
ready for use.

## How it works

`tauri` reaches the native world through the traits in `tauri-runtime`, and picks
the implementation by crate name: `pub type Wry = tauri_runtime_wry::Wry<..>`.

- `runtime/` is a crate with that name and version (`tauri-runtime-wry` 2.12.5)
  and the public types `tauri` uses. It implements the traits by calling a table
  of Go functions. It does not depend on `tao` or `wry`, so it has no way to open
  a window of its own.
- `host/` is the Go process. It owns a Gouri `App`, loads the Rust library, hands
  it the function table (`gouri_runtime_attach`) and performs its requests.
- `sample/` is an ordinary Tauri 2 library. Its sources and `Cargo.toml` do not
  mention Go. The replacement is switched on from the command line:

```sh
cd sample
cargo build --config 'patch.crates-io.tauri-runtime-wry.path="../runtime"'
go build -o seam-host ../host
./seam-host target/debug/libseam_sample.dylib      # seam_sample.dll on Windows
```

On Windows, copy `host/host.manifest` next to the executable as
`<exe name>.manifest`; Tauri imports common controls v6.

### Rules the crate keeps

- One FIFO queue feeds the main thread. Window events, proxy events, `close`,
  `destroy` and `exit` are always queued and never re-enter a running handler, as
  in tao.
- A native close is refused by Go and forwarded. Rust runs the `CloseRequested`
  handlers, then asks Go to destroy the window unless one prevented it.
- When the last window is gone Rust fires `ExitRequested`, then `Exit`, then asks
  Go to stop the loop. `run()` ends the process, as upstream does.
- The manifest keeps the `objc2-*` and `windows` features that tao, wry and the
  original crate enable, because apps compile against them without declaring them.
- An operation Go cannot perform returns an error and logs it. Creation options
  that are not forwarded are named in a warning.

## What CI checks

`.github/workflows/runtime-seam.yml` builds the sample twice, with this runtime
and with the stock one, on macOS and Windows. `host -verify` then drives the page
and compares each result with what the OS reports: `verify.go` lists the claims.
The stock build is the negative control: the same window enumeration has to catch
tao's windows there.

## Not implemented

| Area | State |
| --- | --- |
| Child webviews, webview bounds, `reparent` | error |
| Windows without a webview | error |
| `create_tao_window`, tao window messages, wry plugins | types exist, cannot be constructed |
| `run_iteration` | logged, does nothing |
| IPC fallback through `window.ipc.postMessage` | absent; pages need the `ipc:` protocol |
| Moved, theme-changed and drag-and-drop events | not delivered |
| New-window, title-changed, download, permission handlers | warned, not called |
| Cookies, browsing data, data stores, incognito, proxy, data directory | error or warned |
| `eval_with_callback`, print, devtools control | error |
| Max size, size constraints, shadow, title bar style after creation | error |
| Attention, badge, progress, overlay icon, cursor control | error |
| Page zoom on Windows | error |
| Linux | does not compile |

Menus and tray icons do not pass through the runtime traits. `tauri` calls the
`muda` and `tray-icon` crates directly, which attach to the native handle of a
window or to `NSApp`. A tray icon still creates its own hidden window on Windows.
Crates that call `wry` or `tao` themselves bring their own copy along; this crate
cannot redirect them.

## Licence

`runtime/` adapts code from tauri-runtime-wry 2.12.5, Copyright 2019-2024 Tauri
Programme within The Commons Conservancy, under Apache-2.0 or MIT. Both licence
texts are in that directory.
