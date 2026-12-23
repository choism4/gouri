# Desktop protocol comparison

Run from the repository root on macOS, Linux or Windows with Go 1.26.

```sh
go test -p 2 -count=1 -run '^(TestAdapter|TestScheme)' ./internal/desktopadapter/... ./internal/port/tauri
```

The tests use the shared runtime fake, a pending webview, temporary files and a fake HTTP transport. They do not open a window or listen on a port. The CI verification matrix runs the same requests on each desktop OS.

`requests.json` records method, encoded path, request headers, public status and bytes, and the bytes returned on the Tauri scheme (status 200 for these inputs). TestAdapterAssets sends every row to the current public router and the handler actually installed on the pending view. It compares status, every response header value and body bytes. Header names are case insensitive and order is immaterial to a Go map. It also compares the installed Tauri handler against GetTauriResponse using the same app manager. The recorded bytes keep two matching regressions from passing as parity.

| Request | Public result | Tauri result |
| --- | --- | --- |
| Root, space or literal percent in a name, empty file | Provider bytes and MIME, cache, security and custom headers | Same bytes, MIME from the requested path and data, app origin and HTML CSP from the manager |
| /docs with docs.html present | SPA index | docs.html before index |
| Missing .js | 404 and not found | Index fallback |
| Range on embedded bytes | 206 or 416, content and range metadata | Whole asset and 200 |
| HEAD on embedded bytes | Empty body, retain metadata | Same body as GET |
| If-None-Match | Static router keeps 200. Development proxy forwards it and preserves 304 | Static lookup keeps 200 |
| Scoped file range from byte 1 | The fixture caps the read at three bytes. HEAD returns none | The port's cap is 1,024,000 bytes. Range precedes HEAD and returns seven bytes here |
| Scoped missing, denied or unsatisfiable | 404, 403 or 416 with public headers and origin rules | Same statuses, Tauri headers. Its 416 carries only Content-Range |

TestAdapterScopedAssets builds encoded file URLs at runtime so that no machine path appears in the fixtures. The proxy test keeps the query, status and headers from the transport. TestAdapterCustomSchemes covers the main and additional handlers alongside configured assets.

## Connection

Set Settings.AppScheme from options.AppScheme() before converting a window. Pass publicassets.Connect(options) in the owner's Connect list before building the app. It binds the existing public router and asset handler. Explicit protocol handlers take precedence. A supplied Router keeps its own options, including local roots, binary handlers and range limits. Pass a DevProxyProvider or a router built with protocol.NewFromConfig for proxy mode. The configured development page is otherwise selected by ConvertWindow.

The port manager keeps its own tauri scheme and a static asset store with exact keys. It never uses a proxy or a local router as a store. A filesystem provider still authorizes each read. Dynamic providers without a filesystem are public-only. There are no precomputed CSP hashes on a public file system.

RequestContext is the integration point for the owner to bind the current window and committed page before work leaves the callback thread. Supply a context canceled on detach. Without a lookup only the label is passed, as in the standalone public router adapters. No origin is inferred from a target URL. Permission decisions remain in the public packages. The runtime accepts one byte slice per response, so bounded range reads do not imply a streaming native response API.

Native scheme rewriting, browser storage, page navigation, and production owner wiring are outside this comparison.

TestAdapterConfiguredFiles compares 24 requests through Config.Assets alone
with the desktop BuildAssetResponseWithCSP function and the macOS provider
fallback. This is a headless comparison of the response code. Directory
indexes and invalid paths have separate expectations in ADOPTION.md.
TestAdapterOwnerQueue delivers eight callbacks from other goroutines before
the owner processes one turn. Set Options.DevMode for concurrent development
handlers. Window cancellation comes from RequestContext. The port has no
stopped-load signal for the development proxy. Direct IPC and the response
store are connected in step 8.
