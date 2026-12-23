// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// From tauri 2.12.7 mobile/ios-api/Sources/Tauri/Tauri.swift, lines 112–118.
private var stdoutRedirector: StdoutRedirector?

@_cdecl("log_stdout")
public func logStdout() {
  stdoutRedirector = StdoutRedirector()
  stdoutRedirector!.start()
}
