# Application command reference

The Rust app runs the same calls as the generated desktop backend in
`TestMigratedInvokeWebview`. The page records the value or the rejection
from each promise, including an absent argument, explicit null, unsigned
and signed overflow, unexpected keys, a renamed command and byte vectors.
The 1496 observations check which global APIs a project without plugins
exposes, including the binding for the core bundle. They include integers
and byte vectors inside structs, options,
sequences and maps. An ordered set checks nonzero values, element widths,
sorting and deduplication. Duration and SystemTime cover positional and
named input, nanosecond carry and invalid fields. Fixed-size arrays include
a type alias, nested arrays, optional colors, and errors in elements
before a length mismatch. Tuples
cover different element types, optional slots, nesting and singletons.
There are also newtypes, a transparent struct, a unit struct, an empty tuple
struct and a tuple struct with a trailing default. The page sends them both
as command arguments and inside a snapshot. The tagged enum cases cover all
four variant shapes, aliases, defaulted fields, and internal and adjacent
tags. They distinguish a missing payload from an explicit null.
Untagged inputs cover overlapping alternatives, rejections, and legacy
fallbacks that must see the complete original object after a tag fails.
Directional names cover separate input and output keys, aliases, field
case rules and a variant that overrides just one direction. Literal keys
include a dash, an empty name, commas, quotes, Unicode, a backslash and
a backtick, including flattened maps and conditional omission. The Cargo
feature cases use a default feature that enables a second feature. One
handler and two fields are disabled in the default build. Thirteen more
records check nested cfg_attr predicates on required fields for map and
sequence inputs. Another 57 calls compare Rust char inputs, including map
keys, type aliases, defaults, non-BMP characters, combining sequences and
invalid strings. Object cases vary the order of invalid values and absent
fields to compare which error reaches the caller. Generic records exercise
different integer widths, nested records, options, vectors and newtypes.
They include default type arguments, const lengths in an array bound,
renamed imports, generic aliases, and a command with a Result alias.
Generic enum calls cover distinct payload types, defaults, untagged
alternatives, recursive branches, and the order of tag and content keys.
Two modules use the same names for their row, status and integer alias.
The page uses both directly and through nested fields and re-exports.
The calls also cover original request headers, empty buffers,
typed array views with an offset, raw responses and rejection of named
arguments on a binary input. A regular array at the top level of a request
goes through the Tauri transport's binary path. The recorded bytes for
`[1,2,255]` are the UTF-8 representation of `1,2,255`.

Thirteen calls use the original global JavaScript API for application
metadata, windows, webviews, an image and a menu under `core:default`.
The reference includes the denied default icon request. After closing the
image, the page checks the complete error string against the ID allocated in
that same run. Only after this check does the page record an ID-independent
result. The Go test supplies the app's edge from Cargo.lock so the reported
Tauri crate version is the one used by the Rust reference.

Ten calls keep the exact error value caught by JavaScript for
synchronous and asynchronous commands. They distinguish objects from
JSON-looking strings and preserve arrays, null, false, numbers and empty
strings. Nine further calls cover non-finite floats, empty and optional maps,
and boolean keys. Another 35 calls check key parsing, range errors and a
struct containing both non-finite floats and maps. Three more check
empty and absent maps in rejected promises and ordered channel messages.
The channel types are imported through re-exports with local names.
Nine additional calls check nested callbacks and invalid channel IDs.
Six calls pass an application-defined `Window` value to a command taking
renamed framework handles and managed state. Page-supplied fields with
the same names as the handles leave the caller and state unchanged.
Nine calls cover distinct commands that share a generated Go method name,
a numbered sibling and the absence of Go aliases on the Tauri bridge.
Six more check cfg attributes inside `generate_handler!` and an omitted
command. For macOS and Windows the test derives the two changed replies
from the fixture's explicit target guards. Linux compares the complete
unmodified recording.
Twelve calls follow Rust type aliases through imports and re-exports.
They include empty and nonempty binary responses, a channel that returns
the calling window label, and a nested callback that receives the caption
of an application-defined Window. The latter two reject bad channel IDs.
Seven calls distinguish declaration order from handler registration
order for two pairs of commands sharing a wire name. The second pair
includes a desktop-only async command and a synchronous fallback.
The fixture has separate desktop and mobile entry points. Four calls to
client_label verify that the desktop handler selects the string argument
instead of the number required by the mobile definition. Only the desktop
application runs in this test.

On Tauri 2.12.1 with
serde_json 1.0.133, two replies differ from the current reference. The
app reports the older Tauri version and the error for a 25-digit key
formats the exponent as `1e25` instead of `1e+25`.

The path calls resolve all five user directory overrides. The
fixture replaces only the home prefix and normalizes path separators so
the reference can run on each OS. It does not write to those directories.
The page also checks whether Object.prototype was frozen and reads four
configured response headers from a same-origin request to an embedded file.
Preferences from older profiles exercise aliases, missing fields,
container and field defaults, explicit nulls, positional inputs, and
strict rejection of unknown keys. A flattened map includes a key also
used by a skipped input field to check serialization order.
Unit enums exercise renamed variants, aliases, derived and named defaults,
catch-all variants, discriminants, one-key maps and errors in nested lists.
A platform-specific struct includes desktop and mobile fields. Check the
active fields in objects, positional arguments, results and error messages.

A view specification uses re-exported DPI types, window settings, an event
target, paths, URLs, IP addresses and a C string in one command. It also
checks a JSON number, a 128-bit optional value and ordered 128-bit keys.
A separate command exercises Tauri's direct `i128` argument rejection,
including the missing argument case. A window request uses the internally
tagged attention type as both a direct and a nested parameter. A
deserialize-only record includes a fixed array of sizes, a pixel unit,
a socket address and nonzero integers. Commands also echo a complete
window configuration and an array of effects. Another reports which of
four image variants a request selected and the numeric progress.
These handlers only visit data. They never open the requested windows,
read image files or change the taskbar.

The `read_icon` command goes on to resolve images. The page checks the
pixels of a live image, closes the resource and tries its ID again. It
also supplies raw pixels and a PNG with two different alpha values.
The command rejects file paths before opening them.

The monitor commands query the current, primary and available monitors
and a point on the desktop. The page compares each reply with the
corresponding window plugin response in the same session. It also checks
property order. No display name or desktop geometry is stored. A separate
rectangle result exercises signed positions and a large unsigned width.

A request with two spellings of the same header keeps both values as
combined by the webview. The tests grow the request from no additional
headers to 128, including both a request-only and a mixed signature.

The `read_config` command returns `app.config().clone()`. It checks the
configuration embedded by `generate_context!`, including source-relative
paths, startup flags, capabilities and build and bundle defaults.
The `echo_config` command takes settings as data. Cases include the
positional form, a duplicate alias, a deferred window, a runner, and
nested errors from the pattern, file associations and installer options.
The five section commands use AppConfig, BuildConfig, BundleConfig,
SecurityConfig and PluginConfig as independent arguments and results.
`read_security` returns the compiled security configuration alone.

`replies.json` records Tauri 2.12.7 with tauri-macros 2.7.6 and
serde_json 1.0.157, on Linux arm64 with WebKitGTK. The Go test checks the
complete array, in order. For object and array results it also compares the
serialized JSON, including nested property order. It does not require a Rust
toolchain.

To reproduce the reference on Linux from the repository root, in a
disposable checkout with the desktop build dependencies installed, run

```sh
work=$(mktemp -d)
cp -R pkg/migrate/testdata/invoke/. "$work"
cp e2e/parity/app/src-tauri/icons/32x32.png "$work/src-tauri/icon.png"
cd "$work/src-tauri"
cargo update -p tauri-macros --precise 2.7.6
cargo build --release
dbus-run-session -- xvfb-run -a ./target/release/wireexample > "$work/output"
sed -n 's/^__WIRE__//p' "$work/output" > "$work/actual.json"
diff -u <(jq -S . ../replies.json) <(jq -S . "$work/actual.json")
```

The generated-app test uses the normal interactive GUI test guard.
In a Linux test session with a virtual display, from the repository root, run

```sh
GOURI_GUI_TESTS=1 CGO_ENABLED=0 dbus-run-session -- xvfb-run -a \
  go test -count=1 ./pkg/migrate -run '^TestMigratedInvokeWebview$'
```
