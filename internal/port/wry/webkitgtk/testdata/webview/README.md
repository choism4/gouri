# The web view next to the published wry

`src/main.rs` uses the unmodified crate wry 0.57.4, with the features that `tauri-runtime-wry` 2.12.5 enables on Linux
and `devtools`. `go/main.go` is the same program with the port. Each scenario prints what an application sees, in
channels, because WebKit promises no order between, for instance, a title and a request.

`recordings/` is the output of the Rust program on Ubuntu 24.04 with WebKitGTK 2.52.6. `recordings_test.go` puts some
of it through the fake on every system.

## Running it

This opens windows and moves the pointer, on an X server of its own (Xvfb). It is meant for CI: see
`.github/workflows/linux-webview-compare.yml`. It needs Linux with Go, Rust, `libwebkit2gtk-4.1-dev`,
`libgtk-3-dev`, `xvfb`, `xauth`, `xdotool` and `dbus-x11`.

```sh
sh compare.sh          # builds both, runs every scenario with both, and shows the differences
sh compare.sh record   # the same, and copies the output of the Rust program to recordings/
```

`compare.sh` compares two outputs only if both programs came to the end of the scenario: exit status 0, no step that
waited in vain (`timeout:`), and the last step with its last result. Two programs that hang alike are a failure. Only
such runs are recorded. `sh compare.sh check` looks again at what the last run has left in `work/`; `compare_test.go`
uses it on every system but Windows.

Everything is written below `work/`, the crates and the homes of the programs too. To start again, delete `work/`.

## Scenarios

| Scenario | What it shows |
|---|---|
| `eval` | results of scripts of every kind, one that comes before the page, messages of the page, HTML without an address |
| `scheme` | method, address, headers and body of requests; answers that come late from another thread, never, or after the web view was closed; a responder that is dropped |
| `shared` | two web views with one context, the same scheme twice, and what goes on after the first web view and the context are closed |
| `download` | names, numbers for names that are taken, `data:` addresses, handlers of two web views with one context, a refusal |
| `navigation` | refused and allowed navigations, history, reload |
| `close-*` | closing the web view inside of a handler: page load started and finished, title, message, navigation, new window, permission, scheme request. After that the context makes another web view |
| `window` | new windows refused, made by the application, and allowed twice; closing one by script and one by the user |
| `permission` | the three answers, for notifications and the position |
| `release` | how many references GObject still counts for a web view, its popup and its context when everything is closed |
| `mouse` | the events of the buttons for back and forward, with modifiers and zoom, and what they do to the history |
| `drag` | a real drag from another window that leaves again, and one that is dropped |
| `bounds` | bounds in a `GtkFixed`, hiding, moving to another container, focus, DevTools |
| `cookie` | setting, reading, deleting, attributes, clearing all data |
| `order` | which document is the committed one when a message comes: at the start of twenty navigations inside of one origin and twenty between two, when a page is left, and from a frame. `CommittedPage`, which only the port has, is checked against it |
| `flight` | forty navigations away from pages that send messages without a pause, and while they are left: how many come with the address of another page than the committed one, and how many of these have the random value of the committed document |
| `x11` | a child web view in an X11 window |

## What it does not show

- What Rust does not compile or what ends the Rust program: an answer that is given twice, use after closing, another
  thread, handlers that panic, and the panics in the table of departures in `port/ARCHITECTURE.md`. Unit tests cover the
  side of the port.
- Automation with a WebDriver, printing, web extensions, proxies, camera and microphone, sharing of the screen,
  the clipboard, input methods, and pixels.
- Wayland, a real window manager, a scale factor other than 1, and other versions of WebKitGTK.
- The mouse buttons are sent to the widget as GTK events, not pressed on a device.
- A web view that fills a window through its X11 handle: closing it destroys the window of the application.
- Lines that JavaScriptCore writes because Go has a handler for the signal it uses (`JSC_SIGNAL_FOR_GC`), blank
  lines, process numbers and times are taken out before the comparison. Without an id of its own a web view has its
  address as one, which is printed as `address`.
