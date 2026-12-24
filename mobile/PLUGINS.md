# Tauri mobile plugin calls

The host owns the foreign calls. The shared Go code in
`internal/port/tauri` implements the Tauri 2.12.7 plugin request and
response tables, channels, Android paths and iOS registration. It uses
the app's runtime handle. No plugin receives an attached thread or a
reference that it must detach or delete itself.

## Android

The generated activity supplies `getPluginManager()` and the Tauri Kotlin
plugin package. Keep the JNI names
`Java_app_tauri_plugin_PluginManager_handlePluginResponse` and
`Java_app_tauri_plugin_PluginManager_sendChannelData` even when the
application ID changes. The runtime supplies a local frame on the activity
thread. Find the class through the application loader, construct with the
current activity and call the manager in that same frame. Registration
before view creation passes a null view. The creation hook needs a real
view. Each command looks up the manager again after rotation. Never cache
a local reference in a plugin handle. On a callback the VM owns the thread
and outer frame. Copy the Java strings before returning.

## iOS

Link the [K3 packages](K3.md) into the application. The minimal comparison
host links only the logger. A plugin host must retain and export the four
additional C symbols below so that the host can resolve them with
`dlsym(RTLD_DEFAULT, ...)`. For static libraries pass both
`-Wl,-u,_NAME` and `-Wl,-exported_symbol,_NAME` for each NAME and preserve
the host's other required exports. Verify the exported symbols in the final
executable, including release builds with dead stripping.

- SwiftRs supplies `string_from_bytes`.
- Tauri supplies `register_plugin`, `on_webview_created` and
  `run_plugin_command`.

The Go entry package installs the bridge once. Missing symbols return
errors. The Objective-C adapter holds a retain across each call and Go
releases the string arguments in reverse order, including on partial
failure. Keep the initializer and registration on one thread. Use
`intptr_t` and C Bool for Swift Int and Bool so the callback does not
depend on the upper register bits of a narrower argument. The Go table
still uses signed 32-bit IDs. Channel callbacks accept UInt64.

The runtime must keep the owned WebKit view and manager alive for the
whole WithWebview callback and borrow the window's view controller there.
A closed view cannot supply a zero pointer. The iOS runtime adapter that
provides these objects is separate work.

## Completion and evidence

Reserve the ID before entering native code. Skip occupied IDs on wrap
to avoid delivering a reply to a different caller. Remove the pending
entry before notifying application code, so reentrant and duplicate
replies cannot complete it twice. As upstream, an unanswered request
has no timeout. Channel sends borrow a clone for the duration of delivery.
Malformed responses become errors instead of unwinding through foreign
code.

The recording in `internal/port/tauri/testdata/mobile` uses the desktop
mock runtime. Go fakes check frame scope, thread identity on Linux,
command order, exception paths, rotation, string retains and callback
delivery. Building the sample checks native linkage. It does not exercise
a Kotlin or Swift plugin on a running device.
