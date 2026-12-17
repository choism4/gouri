import Foundation
import WebKit

/// JS <-> Go bridge, one round trip:
///
///   window.__GOURI__.invoke("ping", {msg: "hello"})
///     -> bridge.js posts {"id":...,"cmd":"ping","args":{...}} to
///        window.webkit.messageHandlers.gouri (this class)
///     -> GouriHandleInvoke (Go, pkg/runtime/ios -> pkg/ipc.Router)
///     -> returns `window.__GOURI_INTERNALS__.resolve({...})` JS
///     -> evaluated in the webview, settling the invoke promise.
///
/// The wire format is exactly the desktop one (core.InvokeRequest /
/// InvokeResponse); only the transport differs.
final class GouriBridge: NSObject, WKScriptMessageHandler {
    weak var webView: WKWebView?

    func userContentController(
        _ userContentController: WKUserContentController,
        didReceive message: WKScriptMessage
    ) {
        guard message.name == "gouri", let body = message.body as? String else { return }
        // Command handlers may block; never run them on the main thread.
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let request = strdup(body) else { return }
            defer { free(request) }
            guard let resolveJS = GouriHandleInvoke(request) else { return }
            let js = String(cString: resolveJS)
            GouriFree(resolveJS)
            DispatchQueue.main.async {
                self?.webView?.evaluateJavaScript(js, completionHandler: nil)
            }
        }
    }
}

/// Serves the bundled frontend (dist/ folder resource) over the gouri://
/// scheme, matching the desktop custom-protocol origin
/// (gouri://localhost/...). Serving Go-embedded assets instead of a bundle
/// folder needs a GouriServeAsset C export; see mobile/ios/DESIGN.md.
final class GouriSchemeHandler: NSObject, WKURLSchemeHandler {
    private var stopped = Set<ObjectIdentifier>()

    func webView(_ webView: WKWebView, start urlSchemeTask: WKURLSchemeTask) {
        guard let url = urlSchemeTask.request.url else {
            urlSchemeTask.didFailWithError(URLError(.badURL))
            return
        }
        var path = url.path
        if path.isEmpty || path == "/" { path = "/index.html" }
        // Reject traversal outside the bundled dist folder.
        guard !path.contains(".."),
              let dist = Bundle.main.url(forResource: "dist", withExtension: nil)
        else {
            respond(urlSchemeTask, url: url, status: 404, mime: "text/plain", body: Data("not found".utf8))
            return
        }
        let file = dist.appendingPathComponent(String(path.dropFirst()))
        guard let data = try? Data(contentsOf: file) else {
            respond(urlSchemeTask, url: url, status: 404, mime: "text/plain", body: Data("not found".utf8))
            return
        }
        respond(urlSchemeTask, url: url, status: 200, mime: Self.mimeType(for: file.pathExtension), body: data)
    }

    func webView(_ webView: WKWebView, stop urlSchemeTask: WKURLSchemeTask) {
        stopped.insert(ObjectIdentifier(urlSchemeTask as AnyObject))
    }

    private func respond(_ task: WKURLSchemeTask, url: URL, status: Int, mime: String, body: Data) {
        guard !stopped.contains(ObjectIdentifier(task as AnyObject)) else { return }
        let response = HTTPURLResponse(
            url: url,
            statusCode: status,
            httpVersion: "HTTP/1.1",
            headerFields: [
                "Content-Type": mime,
                "Content-Length": String(body.count),
            ]
        )!
        task.didReceive(response)
        task.didReceive(body)
        task.didFinish()
    }

    private static func mimeType(for ext: String) -> String {
        switch ext.lowercased() {
        case "html": return "text/html; charset=utf-8"
        case "js", "mjs": return "text/javascript; charset=utf-8"
        case "css": return "text/css; charset=utf-8"
        case "json": return "application/json"
        case "svg": return "image/svg+xml"
        case "png": return "image/png"
        case "jpg", "jpeg": return "image/jpeg"
        case "woff2": return "font/woff2"
        case "wasm": return "application/wasm"
        default: return "application/octet-stream"
        }
    }
}
