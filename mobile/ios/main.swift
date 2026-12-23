// Original simulator fixture. Go owns the web views and their handlers.
import UIKit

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

@_cdecl("wkRecord")
func wkRecord(_ text: UnsafePointer<CChar>) {
    record(String(cString: text))
}

@_cdecl("gouri_sample")
func sample(_ raw: UInt, _ event: Int32) {
    if event == 5 { record("released", fileName: "entry.log"); return }
    if event == 6 { record("refused", fileName: "entry.log"); return }
    if event == 4 { record("callback-failed", fileName: "entry.log"); return }
    if event == 3 { record("connected", fileName: "entry.log"); return }
    if event == 1 { record(probe("pause")); return }
    if event == 2 { record(probe("resume")); return }
    record(Thread.isMainThread ? "main-thread" : "wrong-thread", fileName: "entry.log")
    record(probe("reporter-test"), fileName: "entry.log")
    record(probe("callback"))
}

start_app()
