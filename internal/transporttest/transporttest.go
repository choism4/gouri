// Package transporttest checks, in Node, that a runtime's window init
// scripts followed by ipc.BridgeScript() keep one working IPC transport.
// Each runtime package calls Check from a headless unit test with its real
// init script list and its real resolve JS builder.
package transporttest

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/invokekey"
)

// ResolveJS returns the JavaScript a runtime evaluates to deliver an invoke
// response {id, ok: true, data} to the page.
type ResolveJS func(id string, data any) (string, error)

const runner = `
const fs = require("fs"); const vm = require("vm");
const scripts = JSON.parse(fs.readFileSync(process.argv[1], "utf8"));
const resolveFor = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const key = process.argv[3];
function fail(msg) { console.error(msg); process.exit(2); }
const posted = [];
const fetched = [];
let blocked = false;
const post = (m) => posted.push(typeof m === "string" ? JSON.parse(m) : m);
const win = { navigator: { platform: "test", userAgent: "test" },
  location: { protocol: "gouri:", host: "localhost", hostname: "localhost", origin: "gouri://localhost" },
  document: { addEventListener() {}, readyState: "complete" },
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  chrome: { webview: { postMessage: post, addEventListener() {} } },
  webkit: { messageHandlers: { gouri: { postMessage: post } } },
  fetch(url, init) {
    fetched.push({ url, init });
    if (blocked) return Promise.reject(new TypeError("Load failed"));
    if (url.startsWith("gouri://localhost/__ipc__/direct_json")) {
      return Promise.resolve({
        ok: true, status: 200,
        headers: { get(k) { const l = k.toLowerCase(); return l === "content-type" ? "application/json; charset=utf-8" : (l === "x-gouri-ipc-status" ? "ok" : null); } },
        json() { return Promise.resolve({ hop: 1, fast: true }); },
      });
    }
    if (url.startsWith("gouri://localhost/__ipc__/direct_bin")) {
      return Promise.resolve({
        ok: true, status: 200,
        headers: { get(k) { const l = k.toLowerCase(); return l === "content-type" ? "application/octet-stream" : (l === "x-gouri-ipc-status" ? "ok" : (l === "x-gouri-ipc-binary" ? "1" : null)); } },
        arrayBuffer() { return Promise.resolve(new Uint8Array([1, 3, 5]).buffer); },
      });
    }
    if (url.startsWith("gouri://localhost/__ipc__/direct_refused")) {
      return Promise.resolve({ ok: false, status: 403, headers: { get(k) { return k.toLowerCase() === "x-gouri-ipc-status" ? "err" : null; } }, text() { return Promise.resolve("refused"); } });
    }
    if (url.startsWith("gouri://localhost/__ipc__/direct_err")) {
      return Promise.resolve({
        ok: true, status: 200,
        headers: { get(k) { const l = k.toLowerCase(); return l === "content-type" ? "text/plain; charset=utf-8" : (l === "x-gouri-ipc-status" ? "err" : null); } },
        text() { return Promise.resolve("ERR_PERMISSION_DENIED: denied"); },
      });
    }
    if (url === "gouri://localhost/__ipc_res__/tok_json") {
      return Promise.resolve({
        ok: true, status: 200,
        headers: { get(k) { return k.toLowerCase() === "content-type" ? "application/json; charset=utf-8" : (k.toLowerCase() === "x-gouri-ipc-status" ? "ok" : null); } },
        json() { return Promise.resolve({ big: true, items: [1, 2, 3] }); },
      });
    }
    if (url === "gouri://localhost/__ipc_res__/tok_bin") {
      return Promise.resolve({
        ok: true, status: 200,
        headers: { get(k) { return k.toLowerCase() === "content-type" ? "application/octet-stream" : (k.toLowerCase() === "x-gouri-ipc-status" ? "ok" : null); } },
        arrayBuffer() { return Promise.resolve(new Uint8Array([7, 8, 9]).buffer); },
      });
    }
    return Promise.resolve({ ok: false, status: 404, headers: { get() { return null; } } });
  },
  console, setTimeout, clearTimeout, btoa, atob, ArrayBuffer, Uint8Array, Uint32Array, crypto: globalThis.crypto };
win.window = win; win.self = win; win.globalThis = win;
vm.createContext(win);
for (let i = 0; i < scripts.length - 1; i++) vm.runInContext(scripts[i], win);
const runtimeTransport = win.__GOURI_INTERNALS__;
if (!runtimeTransport || typeof runtimeTransport.invoke !== "function") fail("runtime defined no __GOURI_INTERNALS__ transport");
vm.runInContext(scripts[scripts.length - 1], win); // ipc.BridgeScript()
if (win.__GOURI_INTERNALS__ !== runtimeTransport) fail("BridgeScript replaced the runtime __GOURI_INTERNALS__ transport");
for (const k of ["invoke", "resolve", "fetchResponse", "listen", "emit", "emitTo", "fetchBinary", "invokeBinary", "currentWindowLabel"]) {
  if (typeof win.__GOURI_INTERNALS__[k] !== "function") fail("__GOURI_INTERNALS__." + k + " is missing");
}
if (typeof win.__gouri_ipc_fetch !== "function") fail("window.__gouri_ipc_fetch is missing");
for (const k of ["invoke", "listen", "emit", "emitTo", "fetchBinary", "invokeBinary", "currentWindowLabel"]) {
  if (typeof win.__GOURI__[k] !== "function") fail("__GOURI__." + k + " is missing");
}
function respond(key) {
  const msg = posted.shift();
  if (!msg) fail("nothing was posted for " + key);
  vm.runInContext(resolveFor[key].split("__ID__").join(msg.id), win);
  return msg;
}
function settle(p, what) {
  return new Promise((ok) => {
    const timer = setTimeout(() => fail(what + ": promise never settled"), 500);
    p.then((v) => { clearTimeout(timer); ok(v); }, (e) => fail(what + ": rejected " + e));
  });
}
(async () => {
  // Single-hop direct custom-scheme fetch IPC (zero postMessage).
  const dj = await settle(win.__GOURI__.invoke("direct_json", { q: 1 }), "direct_json");
  if (!dj || dj.hop !== 1 || dj.fast !== true) fail("direct_json mismatch: " + JSON.stringify(dj));
  if (posted.length !== 0) fail("direct_json unexpectedly used postMessage");
  const init = fetched[0].init;
  if (!init || init.method !== "POST" || init.body !== '{"q":1}') fail("direct_json is no POST with the arguments in the body: " + JSON.stringify(init));
  if (init.headers["X-Gouri-Invoke-Key"] !== key) fail("direct_json sent no invoke key: " + JSON.stringify(init));

  const db = await settle(win.__GOURI__.invoke("direct_bin"), "direct_bin");
  if (!(db instanceof ArrayBuffer) || Array.from(new Uint8Array(db)).join(",") !== "1,3,5") fail("direct_bin mismatch");
  if (posted.length !== 0) fail("direct_bin unexpectedly used postMessage");

  let errMsg = "";
  try { await win.__GOURI__.invoke("direct_err"); } catch (e) { errMsg = e && e.message ? e.message : String(e); }
  if (!errMsg.includes("ERR_PERMISSION_DENIED")) fail("direct_err did not reject with expected error: " + errMsg);
  if (posted.length !== 0) fail("direct_err unexpectedly fell back to postMessage");

  // Binary args + custom headers automatically use postMessage path.
  const b = win.__GOURI__.invoke("bin_cmd", new Uint8Array([1, 2, 3]), { headers: { "x-test": "1" } });
  const sent = respond("binary");
  if (!sent.args || sent.args.__gouri_raw_b64__ !== "AQID") fail("raw body not sent as __gouri_raw_b64__: " + JSON.stringify(sent.args));
  if (sent.__GOURI_INVOKE_KEY__ !== key) fail("the message carries no invoke key");
  if (!sent.headers || sent.headers["x-test"] !== "1") fail("invoke headers not sent: " + JSON.stringify(sent.headers));
  const bin = await settle(b, "__GOURI__.invoke");
  if (!(bin instanceof ArrayBuffer) || Array.from(new Uint8Array(bin)).join(",") !== "4,5") fail("binary result not decoded to ArrayBuffer [4,5]");

  // postMessage + ResponseStore fallback when directIPC is disabled (or args > 4 MiB).
  win.__GOURI_INTERNALS__.directIPC = false;
  const a = win.__TAURI_INTERNALS__.invoke("plugin:window|is_fullscreen", { label: "main" });
  respond("false");
  if ((await settle(a, "__TAURI_INTERNALS__.invoke")) !== false) fail("__TAURI_INTERNALS__.invoke did not resolve false");
  // Large-payload fast-path via window.__gouri_ipc_fetch(id, token).
  const bigP = win.__GOURI__.invoke("large_cmd");
  const bigMsg = posted.shift();
  vm.runInContext("window.__gouri_ipc_fetch(" + JSON.stringify(bigMsg.id) + ", \"tok_json\");", win);
  const bigVal = await settle(bigP, "__gouri_ipc_fetch json");
  if (!bigVal || bigVal.big !== true || bigVal.items.join(",") !== "1,2,3") fail("__gouri_ipc_fetch json mismatch: " + JSON.stringify(bigVal));
  const rawBinP = win.__GOURI__.invoke("raw_bin_cmd");
  const rawBinMsg = posted.shift();
  vm.runInContext("window.__gouri_ipc_fetch(" + JSON.stringify(rawBinMsg.id) + ", \"tok_bin\");", win);
  const rawBinVal = await settle(rawBinP, "__gouri_ipc_fetch binary");
  if (!(rawBinVal instanceof ArrayBuffer) || Array.from(new Uint8Array(rawBinVal)).join(",") !== "7,8,9") fail("__gouri_ipc_fetch binary mismatch");
  for (const f of fetched.slice(-2)) {
    if (f.init.method !== "POST" || f.init.headers["X-Gouri-Invoke-Key"] !== key) fail("a large response was fetched without the invoke key: " + JSON.stringify(f));
  }
  delete win.__GOURI_INTERNALS__.directIPC;
  // The page cannot fetch a stored response, for example because of its
  // Content-Security-Policy: it asks for the response in a message, and the
  // command does not run again.
  blocked = true;
  for (const name of ["binary", "false"]) {
    win.__GOURI_INTERNALS__.directIPC = false;
    const p = win.__GOURI__.invoke("blocked_" + name);
    delete win.__GOURI_INTERNALS__.directIPC;
    const call = posted.shift();
    vm.runInContext("window.__gouri_ipc_fetch(" + JSON.stringify(call.id) + ", \"tok_blocked\");", win);
    await new Promise((r) => setTimeout(r, 5));
    const again = posted[0];
    if (!again || again.__GOURI_RESPONSE__ !== "tok_blocked" || again.id !== call.id || again.cmd || again.__GOURI_INVOKE_KEY__ !== key) fail("the response was not asked for in a message: " + JSON.stringify(posted));
    respond(name);
    const v = await settle(p, "response in a message");
    if (name === "false" ? v !== false : Array.from(new Uint8Array(v)).join(",") !== "4,5") fail("response in a message: " + JSON.stringify(v));
  }
  blocked = false;
  // A refused request ran nothing. The call goes on as a message, and so do all
  // later calls.
  for (const cmd of ["direct_refused", "direct_json"]) {
    const n = fetched.length;
    const p = win.__GOURI__.invoke(cmd);
    await new Promise((r) => setTimeout(r, 5));
    if (fetched.length - n !== (cmd === "direct_refused" ? 1 : 0)) fail(cmd + ": " + (fetched.length - n) + " requests after a refusal");
    if (!posted[0] || posted[0].cmd !== cmd) fail(cmd + " was not sent as a message after a refusal");
    respond("false");
    if ((await settle(p, cmd)) !== false) fail(cmd + " after a refusal");
  }
  // Neither __GOURI__ nor __TAURI_INTERNALS__ may hold on to a transport
  // object: calls go to whatever __GOURI_INTERNALS__ is current.
  const seen = [];
  const replacement = Object.assign({}, win.__GOURI_INTERNALS__, {
    invoke: (cmd) => { seen.push(cmd); return Promise.resolve("replacement"); },
  });
  win.__GOURI_INTERNALS__ = replacement;
  if ((await settle(win.__GOURI__.invoke("via_gouri"), "__GOURI__.invoke after replacement")) !== "replacement") fail("__GOURI__.invoke used a captured transport");
  if ((await settle(win.__TAURI_INTERNALS__.invoke("via_tauri"), "__TAURI_INTERNALS__.invoke after replacement")) !== "replacement") fail("__TAURI_INTERNALS__.invoke used a captured transport");
  if (seen.join(",") !== "via_gouri,via_tauri") fail("replacement transport saw " + seen.join(","));
  // WebView2 runs the scripts in frames too. A frame of another site gets no key.
  const frame = Object.assign({}, win, {
    location: { protocol: "https:", host: "example.com", hostname: "example.com", origin: "https://example.com" },
    top: { get location() { throw new Error("SecurityError"); } },
  });
  for (const k of Object.keys(frame)) if (/^__(GOURI|gouri|TAURI)/.test(k)) delete frame[k];
  delete frame.ipc;
  frame.window = frame; frame.self = frame; frame.globalThis = frame;
  vm.createContext(frame);
  for (const s of scripts) vm.runInContext(s, frame);
  posted.length = 0;
  frame.__GOURI_INTERNALS__.invoke("from_frame").catch(() => {});
  await new Promise((r) => setTimeout(r, 5));
  if (posted.length !== 1 || posted[0].__GOURI_INVOKE_KEY__ !== "") fail("a frame of another site got the key: " + JSON.stringify(posted));
  if (fetched[0].url.includes("id=" + posted[0].id + "&")) fail("the first calls of two pages have the same number: " + posted[0].id);
})();
`

// Check runs scripts (whose last element must be ipc.BridgeScript()) in a
// Node vm and asserts that the bridge keeps the runtime's transport and adds
// the SDK members, that __TAURI_INTERNALS__.invoke and __GOURI__.invoke
// settle when the runtime resolves through resolve, and that raw bodies,
// headers and binary results use the Gouri wire format.
func Check(t *testing.T, scripts []string, resolve ResolveJS) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("node is required in CI: %v", err)
		}
		t.Skipf("node not found: %v", err)
	}
	resolveFalse, err := resolve("__ID__", false)
	if err != nil {
		t.Fatal(err)
	}
	resolveBinary, err := resolve("__ID__", map[string]any{"__gouri_binary_b64__": "BAU="})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sp := write("scripts.json", scripts)
	rp := write("resolve.json", map[string]string{"false": resolveFalse, "binary": resolveBinary})
	out, err := exec.Command(node, "-e", runner, sp, rp, invokekey.Value()).CombinedOutput()
	if err != nil {
		t.Fatalf("runtime transport check failed: %v\n%s", err, out)
	}
}
