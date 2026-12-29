# Linux child webviews

The two JSON files record 30 replies each from the same page and Tauri
configuration on Linux with WebKitGTK. Both builds enable the Cargo
feature `unstable`. Tauri 2.12.7 stacks its views in a box. Tauri 2.13.1
keeps the primary view at the window size and places the child at the
requested position and size. The test moves the child, changes its size,
enables and disables proportional resizing and moves it between windows.

Each layout reply contains the window's inner size, the main and child
webview rectangles, then each document's viewport size. Both documents
use the same origin. They share their measurements through localStorage.
Eight records each exercise eight commands from one document. They check
the injected window and webview labels and increment a counter on the
invoking page, including after reparenting. They check whether a
WebviewWindow argument is available and which error wins when a number
is missing or out of range. Each run uses private directories.

To record the replies in an isolated Linux desktop at scale 1, copy
`e2e/parity/app/src-tauri/icons/32x32.png` from the repository to
`src-tauri/icon.png` in a scratch copy. Run `cargo run --release` from
`src-tauri` and save the JSON following `__WIRE__` on stdout. The older
recording uses tauri 2.12.7 and tauri-build 2.7.6 in the manifest. Keep
the page and window configuration unchanged.

Run the Go comparison on a disposable display with
`GOURI_GUI_TESTS=1 go test -count=1 ./pkg/migrate -run '^TestMigratedChildWebviews$'`.
