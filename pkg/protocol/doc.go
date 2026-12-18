// Package protocol implements Gouri's Pure Go (CGO_ENABLED=0) custom URL scheme
// router (gouri://) for embedded frontend assets, development proxy servers,
// automatic Content-Security-Policy (CSP) delivery, RFC 7233 HTTP 206 Range
// streaming, raw binary endpoints, and direct custom-scheme IPC.
//
// # Custom Scheme Routing
//
// [Router] and [NewFromConfig] unify all requests arriving from native WebView
// scheme handlers (macOS WKURLSchemeHandler, Windows WebView2
// WebResourceRequested, and Linux WebKitGTK URI schemes):
//
//   - [FSAssetProvider]: Serves embedded fs.FS / embed.FS web builds with MIME
//     detection ([DetectMIME]), SPA fallback, custom headers, and automatic CSP
//     injection from app.security.csp ([WithCSP]).
//   - [DevProxyProvider]: Proxies frontend requests to a live dev server
//     (e.g., Vite, Next.js, SvelteKit) during gouri dev.
//   - [ipc.BinaryRegistry]: Streams raw []byte payloads from gouri://*/binary/*
//     directly into WebView ArrayBuffer with RFC 7233 byte-range support.
//   - [AssetHandler] and [ServeLocalFileRange]: Serve scope-checked local files
//     with bounded HTTP 206 Partial Content windows ([RangeConfig]) for media
//     playback and large local assets.
//   - Direct IPC & response store hooks ([WithDirectIPCHandler],
//     [WithIPCResponseStore]): Deliver low-latency binary and JSON IPC responses
//     over the custom scheme.
//
// See https://choism4.github.io/gouri/ for binary streaming and CSP details.
package protocol
