package ipc_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestBridgeScriptAndJSSDK(t *testing.T) {
	script := ipc.BridgeScript()
	if strings.TrimSpace(script) == "" {
		t.Fatal("BridgeScript() returned empty string")
	}

	requiredSymbols := []string{
		"__GOURI_INTERNALS__",
		"__GOURI__",
		"__TAURI_INTERNALS__",
		"transformCallback",
		"convertFileSrc",
		"metadata",
		"windowLabel",
		"currentWindowLabel",
		"invoke",
		"resolve",
		"listen",
		"emit",
		"emitTo",
		"fetchBinary",
		"invokeBinary",
		"window.webkit",
	}
	for _, sym := range requiredSymbols {
		if !strings.Contains(script, sym) {
			t.Errorf("BridgeScript() missing required symbol %q", sym)
		}
	}

	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found in PATH; skipping JS syntax and runtime tests")
	}

	t.Run("node syntax check on bridge.js and @gouri-apps/api/index.js", func(t *testing.T) {
		bridgePath := filepath.Join("bridge.js")
		apiPath := filepath.Join("..", "..", "js", "@gouri-apps", "api", "index.js")
		for _, p := range []string{bridgePath, apiPath} {
			cmd := exec.Command(nodeBin, "--check", p)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("node --check %s failed: %v\n%s", p, err, string(out))
			}
		}
	})

	t.Run("end-to-end JS runtime verification with FormatResolveJS and FormatEmitJS", func(t *testing.T) {
		resolveOKJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_1", map[string]string{
			"greeting": "hello\u2028world\u2029!",
		}))
		if err != nil {
			t.Fatalf("FormatResolveJS error: %v", err)
		}
		resolveErrJS, err := ipc.FormatResolveJS(core.InvokeResponse{
			ID:    "req_2",
			OK:    false,
			Error: "ERR_UNKNOWN_COMMAND: nope",
		})
		if err != nil {
			t.Fatalf("FormatResolveJS error: %v", err)
		}
		resolveNilJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_3", nil))
		if err != nil {
			t.Fatalf("FormatResolveJS(nil) error: %v", err)
		}
		resolveJSONNullJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_4", json.RawMessage("null")))
		if err != nil {
			t.Fatalf("FormatResolveJS(json.RawMessage(null)) error: %v", err)
		}
		emitJS, err := ipc.FormatEmitJS("media:ready", map[string]int{"frame": 42})
		if err != nil {
			t.Fatalf("FormatEmitJS error: %v", err)
		}

		apiURL := func() string {
			abs, err := filepath.Abs(filepath.Join("..", "..", "js", "@gouri-apps", "api", "index.js"))
			if err != nil {
				t.Fatalf("Abs failed: %v", err)
			}
			slashed := filepath.ToSlash(abs)
			if !strings.HasPrefix(slashed, "/") {
				slashed = "/" + slashed
			}
			return "file://" + slashed
		}()

		runner := `
import assert from "node:assert/strict";
import vm from "node:vm";

const listeners = new Map();
const posted = [];
const fetchedURLs = [];

class FakeCustomEvent {
  constructor(type, init = {}) {
    this.type = type;
    this.detail = init.detail;
  }
}

const windowObj = {
  CustomEvent: FakeCustomEvent,
  addEventListener(type, fn) {
    if (!listeners.has(type)) listeners.set(type, new Set());
    listeners.get(type).add(fn);
  },
  removeEventListener(type, fn) {
    const set = listeners.get(type);
    if (set) set.delete(fn);
  },
  dispatchEvent(ev) {
    const set = listeners.get(ev.type);
    if (set) {
      for (const fn of [...set]) fn(ev);
    }
    return true;
  },
  webkit: {
    messageHandlers: {
      gouri: {
        postMessage(msg) {
          assert.equal(typeof msg, "string");
          posted.push(JSON.parse(msg));
        },
      },
    },
  },
  async fetch(url) {
    fetchedURLs.push(url);
    const bytes = new Uint8Array([10, 20, 30, 40]).buffer;
    return {
      ok: true,
      status: 200,
      async arrayBuffer() {
        return bytes;
      },
    };
  },
};

globalThis.window = windowObj;
globalThis.CustomEvent = FakeCustomEvent;
vm.runInThisContext(process.env.BRIDGE_SCRIPT);

assert.ok(window.__GOURI_INTERNALS__, "__GOURI_INTERNALS__ missing");
assert.ok(window.__GOURI__, "__GOURI__ missing");
assert.ok("__TAURI_INTERNALS__" in window, "__TAURI_INTERNALS__ missing on window");
assert.equal(typeof window.__TAURI_INTERNALS__.invoke, "function");
assert.equal(typeof window.__TAURI_INTERNALS__.transformCallback, "function");
assert.equal(typeof window.__TAURI_INTERNALS__.convertFileSrc, "function");
assert.equal(window.__GOURI_INTERNALS__.currentWindowLabel(), "main");
assert.equal(window.__GOURI_INTERNALS__.windowLabel, "main");
assert.equal(window.__TAURI_INTERNALS__.metadata.currentWindow.label, "main");
assert.equal(window.__TAURI_INTERNALS__.metadata.currentWebview.label, "main");
window.__GOURI_WINDOW_LABEL__ = "project-manager";
assert.equal(window.__GOURI_INTERNALS__.currentWindowLabel(), "project-manager");
assert.equal(window.__GOURI_INTERNALS__.windowLabel, "project-manager");
assert.equal(window.__TAURI_INTERNALS__.metadata.currentWindow.label, "project-manager");
assert.equal(window.__TAURI_INTERNALS__.metadata.currentWebview.label, "project-manager");

// Test __TAURI_INTERNALS__.transformCallback and convertFileSrc
const cbValues = [];
const cbId = window.__TAURI_INTERNALS__.transformCallback((val) => cbValues.push(val), true);
assert.equal(typeof cbId, "number");
window.__TAURI_INTERNALS__.runCallback(cbId, { ok: 1 });
assert.equal(window.__TAURI_INTERNALS__.callbacks.has(cbId), false);
assert.deepEqual(cbValues, [{ ok: 1 }]);

// Go ipc.Channel messages ({message, index} via runCallback) reach the callback.
const chanMsgs = [];
const chanId = window.__TAURI_INTERNALS__.transformCallback((m) => chanMsgs.push(m));
vm.runInThisContext(process.env.CHANNEL_JS.replace("__ID__", String(chanId)));
assert.deepEqual(chanMsgs, [{ message: { n: 7 }, index: 3 }]);
assert.equal(window.__TAURI_INTERNALS__.convertFileSrc("/tmp/sub dir/clip.mp4"), "asset://localhost/%2Ftmp%2Fsub%20dir%2Fclip.mp4");
// On Linux the runtime defines __GOURI_MEDIA_BASE__ (token-guarded loopback);
// audio/video from asset:// and gouri:// must go through it, other files not.
window.__GOURI_MEDIA_BASE__ = "http://127.0.0.1:4567/tok/";
assert.equal(window.__TAURI_INTERNALS__.convertFileSrc("/tmp/sub dir/clip.mp4"), "http://127.0.0.1:4567/tok/asset/%2Ftmp%2Fsub%20dir%2Fclip.mp4");
assert.equal(window.__TAURI_INTERNALS__.convertFileSrc("/a/song.OGG", "gouri"), "http://127.0.0.1:4567/tok/gouri/%2Fa%2Fsong.OGG");
assert.equal(window.__TAURI_INTERNALS__.convertFileSrc("/a/pic.png"), "asset://localhost/%2Fa%2Fpic.png");
assert.equal(window.__TAURI_INTERNALS__.convertFileSrc("/a/clip.mp4", "custom"), "custom://localhost/%2Fa%2Fclip.mp4");
delete window.__GOURI_MEDIA_BASE__;

const api = await import(process.env.API_URL);

// Test invoke + FormatResolveJS success (and windowLabel in posted IPC message)
const p1 = api.invoke("greet", { name: "Alice" });
assert.equal(posted.length, 1);
assert.equal(posted[0].id, "req_1");
assert.equal(posted[0].cmd, "greet");
assert.equal(posted[0].windowLabel, "project-manager");
vm.runInThisContext(process.env.RESOLVE_OK_JS);
const res1 = await p1;
assert.equal(res1.greeting, "hello\u2028world\u2029!");

// Test invoke + FormatResolveJS error
const p2 = api.invoke("missing");
assert.equal(posted[1].id, "req_2");
assert.equal(posted[1].windowLabel, "project-manager");
vm.runInThisContext(process.env.RESOLVE_ERR_JS);
await assert.rejects(p2, /ERR_UNKNOWN_COMMAND: nope/);

// Test invoke + FormatResolveJS with nil data and json.RawMessage("null") resolves strictly to null
const p3 = api.invoke("return_nil");
assert.equal(posted[2].id, "req_3");
vm.runInThisContext(process.env.RESOLVE_NIL_JS);
const res3 = await p3;
assert.strictEqual(res3, null);

const p4 = api.invoke("return_raw_null");
assert.equal(posted[3].id, "req_4");
vm.runInThisContext(process.env.RESOLVE_JSON_NULL_JS);
const res4 = await p4;
assert.strictEqual(res4, null);

// Test bridge resolve() hardens ok:true with omitted/undefined data to null
const p5 = api.invoke("return_undefined_data");
assert.equal(posted[4].id, "req_5");
window.__GOURI_INTERNALS__.resolve({ id: "req_5", ok: true });
const res5 = await p5;
assert.strictEqual(res5, null);

// Test calling window.__TAURI_INTERNALS__.invoke directly
const pTauri = window.__TAURI_INTERNALS__.invoke("direct_tauri", { ok: true });
assert.equal(posted.length, 6);
assert.equal(posted[5].cmd, "direct_tauri");
assert.equal(posted[5].windowLabel, "project-manager");
window.__GOURI_INTERNALS__.resolve({ id: posted[5].id, ok: true, data: "from_tauri_internals" });
assert.equal(await pTauri, "from_tauri_internals");

// Test listen + FormatEmitJS + emit (IPC broadcast via plugin:event|emit) + unlisten
const received = [];
const unlisten = await api.listen("media:ready", (ev) => received.push(ev));
vm.runInThisContext(process.env.EMIT_JS);
posted.length = 0;
const emitPromise1 = api.emit("media:ready", { frame: 99 });
assert.equal(posted.length, 1);
assert.equal(posted[0].cmd, "plugin:event|emit");
assert.deepEqual(posted[0].args, { event: "media:ready", payload: { frame: 99 } });
window.dispatchEvent(new CustomEvent("gouri://media:ready", { detail: { frame: 99 } }));
window.__GOURI_INTERNALS__.resolve({ id: posted[0].id, ok: true, data: null });
await emitPromise1;
unlisten();
const emitPromise2 = api.emit("media:ready", { frame: 100 });
assert.equal(posted.length, 2);
assert.equal(posted[1].cmd, "plugin:event|emit");
window.dispatchEvent(new CustomEvent("gouri://media:ready", { detail: { frame: 100 } }));
window.__GOURI_INTERNALS__.resolve({ id: posted[1].id, ok: true, data: null });
await emitPromise2;
assert.deepEqual(received, [
  { event: "media:ready", payload: { frame: 42 } },
  { event: "media:ready", payload: { frame: 99 } },
]);

// Test fetchBinary and invokeBinary
const buf1 = await api.fetchBinary("frame.rgba", { width: 1920, height: 1080 });
const buf2 = await api.invokeBinary("/lut.bin", { size: 32 });
assert.ok(buf1 instanceof ArrayBuffer);
assert.deepEqual([...new Uint8Array(buf1)], [10, 20, 30, 40]);
assert.deepEqual([...new Uint8Array(buf2)], [10, 20, 30, 40]);
assert.equal(fetchedURLs[0], "gouri://localhost/binary/frame.rgba?width=1920&height=1080");
assert.equal(fetchedURLs[1], "gouri://localhost/binary/lut.bin?size=32");

// emitTo targeting current window still routes via IPC plugin:event|emit_to (respecting IPCPolicy/DisableIPC)
posted.length = 0;
const selfEmitToPromise = window.__GOURI_INTERNALS__.emitTo("project-manager", "local-ping", { ok: 1 });
assert.equal(posted.length, 1);
assert.equal(posted[0].cmd, "plugin:event|emit_to");
assert.deepEqual(posted[0].args, { target: "project-manager", label: "project-manager", event: "local-ping", payload: { ok: 1 } });
window.__GOURI_INTERNALS__.resolve({ id: posted[0].id, ok: true, data: null });
await selfEmitToPromise;

// emitTo targeting another window invokes plugin:event|emit_to
posted.length = 0;
const emitToPromise = window.__GOURI_INTERNALS__.emitTo({ kind: "Window", label: "main" }, "cross-ping", { hello: "main" });
assert.equal(posted.length, 1);
assert.equal(posted[0].cmd, "plugin:event|emit_to");
assert.deepEqual(posted[0].args, { target: "main", label: "main", event: "cross-ping", payload: { hello: "main" } });
window.__GOURI_INTERNALS__.resolve({ id: posted[0].id, ok: true, data: null });
await emitToPromise;
`

		channelJS, err := ipc.FormatChannelMessageJS(424242, 3, map[string]int{"n": 7})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
		cmd.Env = append(cmd.Environ(),
			"BRIDGE_SCRIPT="+script,
			"API_URL="+apiURL,
			"RESOLVE_OK_JS="+resolveOKJS,
			"RESOLVE_ERR_JS="+resolveErrJS,
			"RESOLVE_NIL_JS="+resolveNilJS,
			"RESOLVE_JSON_NULL_JS="+resolveJSONNullJS,
			"EMIT_JS="+emitJS,
			"CHANNEL_JS="+strings.Replace(channelJS, "424242", "__ID__", 1),
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Node JS integration test failed: %v\n%s", err, string(out))
		}
	})

	t.Run("invoke serializes NaN, Infinity, -Infinity, and undefined via JSON.stringify", func(t *testing.T) {
		runner := `
import assert from "node:assert/strict";
import vm from "node:vm";

const rawPosted = [];
const windowObj = {
  webkit: {
    messageHandlers: {
      gouri: {
        postMessage(msg) {
          rawPosted.push(msg);
        },
      },
    },
  },
};

globalThis.window = windowObj;
vm.runInThisContext(process.env.BRIDGE_SCRIPT);

const p = window.__GOURI_INTERNALS__.invoke("compute", {
  nanVal: NaN,
  infVal: Infinity,
  negInfVal: -Infinity,
  undefVal: undefined,
  arr: [1, NaN, Infinity, -Infinity, undefined, 2],
});

assert.equal(rawPosted.length, 1);
assert.equal(typeof rawPosted[0], "string");
const parsed = JSON.parse(rawPosted[0]);
assert.equal(parsed.cmd, "compute");
assert.equal(parsed.windowLabel, "main");
assert.deepEqual(parsed.args, {
  nanVal: null,
  infVal: null,
  negInfVal: null,
  arr: [1, null, null, null, null, 2],
});
assert.equal("undefVal" in parsed.args, false);

window.__GOURI_INTERNALS__.resolve({ id: parsed.id, ok: true, data: "ok" });
assert.equal(await p, "ok");
`
		cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
		cmd.Env = append(cmd.Environ(), "BRIDGE_SCRIPT="+script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Node NaN/Infinity serialization test failed: %v\n%s", err, string(out))
		}
	})

	// Regression: every mousedown in the top 36px of any page started a window
	// drag (and preventDefault'ed focus/selection), and drag regions ignored
	// Tauri's "deep"/self-only/clickable rules. Mirrors
	// crates/tauri/src/window/scripts/drag.js.
	t.Run("window drag regions follow Tauri drag.js", func(t *testing.T) {
		runner := `
import assert from "node:assert/strict";
import vm from "node:vm";

const docListeners = new Map();
const posted = [];

class HTMLElement {
  constructor(tagName, attrs = {}) {
    this.tagName = tagName;
    this.attrs = attrs;
  }
  getAttribute(name) {
    return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null;
  }
  hasAttribute(name) {
    return Object.prototype.hasOwnProperty.call(this.attrs, name);
  }
}
globalThis.HTMLElement = HTMLElement;

const windowObj = {
  document: {
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, []);
      docListeners.get(type).push(fn);
    },
  },
  addEventListener() {},
  removeEventListener() {},
  webkit: {
    messageHandlers: {
      gouri: {
        postMessage(msg) {
          posted.push(JSON.parse(msg));
        },
      },
    },
  },
};
globalThis.window = windowObj;
vm.runInThisContext(process.env.BRIDGE_SCRIPT);
const isMac = process.env.TARGET_OS === "darwin";

function fire(type, path, extra = {}) {
  const ev = {
    button: 0,
    detail: 1,
    clientX: 5,
    clientY: 10,
    prevented: false,
    composedPath: () => path,
    preventDefault() { this.prevented = true; },
    stopImmediatePropagation() {},
    ...extra,
  };
  for (const fn of docListeners.get(type) || []) fn(ev);
  return ev;
}

const body = new HTMLElement("BODY");
const bar = new HTMLElement("DIV", { "data-tauri-drag-region": "" });
const deepBar = new HTMLElement("DIV", { "data-tauri-drag-region": "deep" });
const span = new HTMLElement("SPAN");
const button = new HTMLElement("BUTTON");
const tabbable = new HTMLElement("DIV", { tabindex: "0" });
const off = new HTMLElement("DIV", { "data-tauri-drag-region": "false" });

// Plain element near the top of the page: no drag, no preventDefault.
let ev = fire("mousedown", [span, body], { clientY: 4 });
assert.equal(posted.length, 0);
assert.equal(ev.prevented, false);

// Direct click on a bare drag region drags.
ev = fire("mousedown", [bar, body]);
assert.equal(ev.prevented, true);
assert.equal(posted.length, 1);
assert.equal(posted[0].cmd, "plugin:window|start_dragging");

// Child of a bare region does not drag; child of a "deep" region does.
fire("mousedown", [span, bar, body]);
assert.equal(posted.length, 1);
fire("mousedown", [span, deepBar, body]);
assert.equal(posted.length, 2);

// Clickable elements and opt-outs block dragging.
fire("mousedown", [button, deepBar, body]);
fire("mousedown", [tabbable, deepBar, body]);
fire("mousedown", [span, off, deepBar, body]);
assert.equal(posted.length, 2);

// data-gouri-drag-region is accepted as an alias.
fire("mousedown", [new HTMLElement("DIV", { "data-gouri-drag-region": "" }), body]);
assert.equal(posted.length, 3);

// Double click maximizes via internal_toggle_maximize (on mouseup on macOS).
fire("mousedown", [bar, body], { detail: 2 });
if (isMac) {
  assert.equal(posted.length, 3);
  fire("mouseup", [bar, body], { detail: 2 });
}
assert.equal(posted.length, 4);
assert.equal(posted[3].cmd, "plugin:window|internal_toggle_maximize");
`
		cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
		cmd.Env = append(cmd.Environ(), "BRIDGE_SCRIPT="+script, "TARGET_OS="+runtime.GOOS)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Node drag handler test failed: %v\n%s", err, string(out))
		}
	})
}

// The desktop runtime has only invoke, and the bridge adds what window.__GOURI__ and the npm package need.
func TestBridgeOnATransportWithOnlyInvoke(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available:", err)
	}
	cmd := exec.Command(node, "--input-type=module", "-e", `
import assert from "node:assert/strict";
import vm from "node:vm";
const invoke = async () => null;
globalThis.window = { __GOURI_WINDOW_LABEL__: "a", __GOURI_INTERNALS__: { invoke } };
vm.runInThisContext(process.env.BRIDGE_SCRIPT);
const t = window.__GOURI_INTERNALS__;
assert.equal(t.invoke, invoke);
for (const name of ["listen", "emit", "emitTo", "fetchBinary", "invokeBinary", "decodeBinary"]) assert.equal(typeof t[name], "function", name);
assert.equal(window.__GOURI__.currentWindowLabel(), "a");
window.__GOURI_WINDOW_LABEL__ = "b";
assert.equal(t.windowLabel, "b");
`)
	cmd.Env = append(os.Environ(), "BRIDGE_SCRIPT="+ipc.BridgeScript())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
