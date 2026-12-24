# Desktop binding transport

From the repository root run `node internal/desktopadapter/testdata/bindings/transport.mjs`
with Node 22 or later. It evaluates the embedded transport with synthetic fetch
and invoke callbacks, then exercises the real Tauri encoder and callback registry with a simulated native endpoint. It checks the direct URL threshold, the public request
ID, text errors, binary replies and a stored response without opening a view.

Run `go test -p 2 -run '^TestAdapter' ./internal/desktopadapter/...`
for the native side. The fake runtime test installs assets, ConnectIPC and
Bindings.Connect before Build and calls the registered handlers directly.
The queue tests use a controlled clock and small configurable byte limits.
They also exercise the default age, entry count and inline threshold.

Neither test drives a browser engine. The owner supplies DocumentContext,
registers asynchronous commands by name and chooses the public router or
direct handler when constructing Bindings.
