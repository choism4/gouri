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

private let host = Host()

@_cdecl("gouri_sample")
func sample(_ raw: UInt, _ event: Int32) {
    if event == 4 { record("callback-failed", fileName: "entry.log"); return }
    if event == 3 { record("connected", fileName: "entry.log"); return }
    if event == 1 { record(probe("pause")); return }
    if event == 2 { record(probe("resume")); return }
    let root = Unmanaged<UIView>.fromOpaque(UnsafeRawPointer(bitPattern: raw)!).takeUnretainedValue()
    host.attach(root)
}

class Host: NSObject, WKURLSchemeHandler, WKScriptMessageHandler {
    func attach(_ root: UIView) {
        record(Thread.isMainThread ? "main-thread" : "wrong-thread", fileName: "entry.log")
        record(probe("reporter-test"), fileName: "entry.log")
        record(probe("callback"))
        let config = WKWebViewConfiguration()
        config.setURLSchemeHandler(self, forURLScheme: "tauri")
        config.userContentController.add(self, name: "ipc")
        let view = WKWebView(frame: .zero, configuration: config)
        view.frame = root.bounds
        view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        root.addSubview(view)
        view.load(URLRequest(url: URL(string: "tauri://localhost/")!))
    }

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
