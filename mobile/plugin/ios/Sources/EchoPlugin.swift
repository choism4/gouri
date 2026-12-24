import Foundation
import Tauri
import WebKit

private class EchoArgs: Decodable {
    let value: String
    let count: Int
}

private class DelayedArgs: Decodable {
    let value: String
    let delayMs: UInt64
}

private class ChannelArgs: Decodable {
    let onData: Channel
    let size: Int
}

private struct EchoConfig: Decodable {
    let greeting: String
}

class EchoPlugin: Plugin {
    private var loadedGreeting: String = "unloaded"

    @objc public override func load(webview: WKWebView) {
        if let cfg = try? parseConfig(EchoConfig.self) {
            loadedGreeting = cfg.greeting
        }
    }

    @objc public func ping(_ invoke: Invoke) throws {
        let args = try invoke.parseArgs(EchoArgs.self)
        invoke.resolve([
            "value": args.value,
            "count": args.count,
        ])
    }

    @objc public func fail(_ invoke: Invoke) {
        invoke.reject(
            "rejected-by-plugin",
            code: "E_SAMPLE",
            data: .dictionary(["reason": "test"])
        )
    }

    @objc public func delayed(_ invoke: Invoke) throws {
        let args = try invoke.parseArgs(DelayedArgs.self)
        let delay = DispatchTimeInterval.milliseconds(Int(args.delayMs))
        DispatchQueue.global().asyncAfter(deadline: .now() + delay) {
            invoke.resolve([
                "value": args.value,
                "delayed": true,
            ])
        }
    }

    @objc public func emitEvents(_ invoke: Invoke) {
        for i in 1...3 {
            trigger("seq", data: ["seq": i])
        }
        invoke.resolve(["sent": 3])
    }

    @objc public func sendLarge(_ invoke: Invoke) throws {
        let args = try invoke.parseArgs(ChannelArgs.self)
        let payload = String(repeating: "x", count: args.size)
        args.onData.send([
            "payload": payload,
            "len": args.size,
        ])
        invoke.resolve(["sent": args.size])
    }

    @objc public func config(_ invoke: Invoke) {
        invoke.resolve(["greeting": loadedGreeting])
    }

    @objc public override func checkPermissions(_ invoke: Invoke) {
        invoke.resolve(["sample": "granted"])
    }

    @objc public override func requestPermissions(_ invoke: Invoke) {
        invoke.resolve(["sample": "granted"])
    }
}

@_cdecl("init_plugin_echo")
func initPlugin() -> Plugin {
    return EchoPlugin()
}
