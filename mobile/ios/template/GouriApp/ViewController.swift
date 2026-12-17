import UIKit
import WebKit

final class ViewController: UIViewController {
    private let bridge = GouriBridge()
    private let schemeHandler = GouriSchemeHandler()
    private var webView: WKWebView!

    override func viewDidLoad() {
        super.viewDidLoad()

        let contentController = WKUserContentController()
        // Name must match pkg/ipc/bridge.js: window.webkit.messageHandlers.gouri
        contentController.add(bridge, name: "gouri")
        if let script = Self.goInitScript() {
            contentController.addUserScript(WKUserScript(
                source: script,
                injectionTime: .atDocumentStart,
                forMainFrameOnly: true
            ))
        }

        let config = WKWebViewConfiguration()
        config.userContentController = contentController
        config.setURLSchemeHandler(schemeHandler, forURLScheme: "gouri")

        webView = WKWebView(frame: view.bounds, configuration: config)
        webView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        bridge.webView = webView
        view.addSubview(webView)

        webView.load(URLRequest(url: URL(string: "gouri://localhost/index.html")!))
    }

    /// The bridge script comes from the Go core (pkg/ipc.BridgeScript via
    /// pkg/runtime/ios.App.InitScript) so JS and Go can never drift apart.
    private static func goInitScript() -> String? {
        guard let raw = GouriInitScript() else { return nil }
        defer { GouriFree(raw) }
        return String(cString: raw)
    }
}
