// Original Swift host for the subset of wry's WKURLSchemeHandler and
// WKScriptMessageHandler exercised by the fixture.
import UIKit
import WebKit

func probe(_ input: String) -> String {
    var bytes = input.utf8CString
    return bytes.withUnsafeMutableBufferPointer { buffer in
        let result = Probe(buffer.baseAddress)!
        defer { free(result) }
        return String(cString: result)
    }
}

func record(_ message: String, fileName: String = "probe.log") {
    Logger.info(message)
    let file = NSHomeDirectory() + "/Documents/" + fileName
    if !FileManager.default.fileExists(atPath: file) {
        FileManager.default.createFile(atPath: file, contents: nil)
    }
    if let handle = FileHandle(forWritingAtPath: file) {
        handle.seekToEndOfFile()
        handle.write(Data((message + "\n").utf8))
        handle.closeFile()
    }
}

@objc(AppDelegate)
class Host: UIResponder, UIApplicationDelegate, WKURLSchemeHandler, WKScriptMessageHandler {
    var window: UIWindow?

    func application(_ application: UIApplication,
        didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
        record(Thread.isMainThread ? "main-thread" : "wrong-thread", fileName: "entry.log")
        record(probe("reporter-test"), fileName: "entry.log")
        record(probe("callback"))
        let config = WKWebViewConfiguration()
        config.setURLSchemeHandler(self, forURLScheme: "tauri")
        config.userContentController.add(self, name: "ipc")
        let view = WKWebView(frame: .zero, configuration: config)
        let controller = UIViewController()
        controller.view = view
        window = UIWindow(frame: UIScreen.main.bounds)
        window?.rootViewController = controller
        window?.makeKeyAndVisible()
        view.load(URLRequest(url: URL(string: "tauri://localhost/")!))
        return true
    }

    func applicationWillResignActive(_ application: UIApplication) { record(probe("pause")) }
    func applicationWillEnterForeground(_ application: UIApplication) { record(probe("resume")) }

    func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
        guard let url = task.request.url, url.absoluteString == "tauri://localhost/" else {
            task.didFailWithError(URLError(.unsupportedURL))
            return
        }
        let data = Data(probe("page").utf8)
        task.didReceive(URLResponse(url: url, mimeType: "text/html",
            expectedContentLength: data.count, textEncodingName: "utf-8"))
        task.didReceive(data)
        task.didFinish()
    }

    func webView(_ webView: WKWebView, stop task: WKURLSchemeTask) {}

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        guard message.frameInfo.isMainFrame, let body = message.body as? String else { return }
        let reply = probe(body)
        if reply.hasPrefix("{") {
            for frame in reply.split(separator: "\n") {
                message.webView?.evaluateJavaScript("receive(\(frame))")
            }
        } else {
            record(reply)
        }
    }
}

start_app()
