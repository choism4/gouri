package ipc_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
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
window["__gouri_cb_" + cbId]({ ok: 1 });
assert.equal(window["__gouri_cb_" + cbId], undefined);
assert.deepEqual(cbValues, [{ ok: 1 }]);
assert.equal(window.__TAURI_INTERNALS__.convertFileSrc("/tmp/sub dir/clip.mp4"), "asset://localhost/%2Ftmp%2Fsub%20dir%2Fclip.mp4");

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

		cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
		cmd.Env = append(cmd.Environ(),
			"BRIDGE_SCRIPT="+script,
			"API_URL="+apiURL,
			"RESOLVE_OK_JS="+resolveOKJS,
			"RESOLVE_ERR_JS="+resolveErrJS,
			"RESOLVE_NIL_JS="+resolveNilJS,
			"RESOLVE_JSON_NULL_JS="+resolveJSONNullJS,
			"EMIT_JS="+emitJS,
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

	t.Run("window drag-region mousedown and dblclick handlers", func(t *testing.T) {
		runner := `
import assert from "node:assert/strict";
import vm from "node:vm";

const docListeners = new Map();
const posted = [];

function makeEl({ interactive = false, dragAttr = null, gouriDragAttr = null } = {}) {
  return {
    nodeType: 1,
    getAttribute(name) {
      if (name === "data-tauri-drag-region") return dragAttr;
      if (name === "data-gouri-drag-region") return gouriDragAttr;
      return null;
    },
    closest(selector) {
      if (interactive && selector.includes("button")) return this;
      if ((dragAttr !== null || gouriDragAttr !== null) && selector.includes("data-tauri-drag-region") && !selector.includes('="false"')) {
        return this;
      }
      if ((dragAttr === "false" || gouriDragAttr === "false") && selector.includes('="false"')) {
        return this;
      }
      return null;
    },
  };
}

const windowObj = {
  document: {
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, []);
      docListeners.get(type).push(fn);
    },
    dispatch(type, ev) {
      for (const fn of docListeners.get(type) || []) fn(ev);
    },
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
};

globalThis.window = windowObj;
vm.runInThisContext(process.env.BRIDGE_SCRIPT);

let prevented = false;
// 1. Click on data-tauri-drag-region at clientY 120 -> triggers start_dragging
windowObj.document.dispatch("mousedown", {
  button: 0,
  buttons: 1,
  detail: 1,
  clientY: 120,
  target: makeEl({ dragAttr: "" }),
  preventDefault() { prevented = true; },
});
assert.equal(prevented, true);
assert.equal(posted.length, 1);
assert.equal(posted[0].cmd, "plugin:window|start_dragging");

// 2. Click inside top 36px without drag attribute on non-interactive el -> triggers start_dragging
windowObj.document.dispatch("mousedown", {
  button: 0,
  buttons: 1,
  detail: 1,
  clientY: 20,
  target: makeEl({}),
  preventDefault() {},
});
assert.equal(posted.length, 2);
assert.equal(posted[1].cmd, "plugin:window|start_dragging");

// 3. Click on interactive control inside top 36px -> ignored
windowObj.document.dispatch("mousedown", {
  button: 0,
  buttons: 1,
  detail: 1,
  clientY: 16,
  target: makeEl({ interactive: true, dragAttr: "" }),
  preventDefault() { throw new Error("should not preventDefault interactive control"); },
});
assert.equal(posted.length, 2);

// 4. Click on data-tauri-drag-region="false" -> ignored
windowObj.document.dispatch("mousedown", {
  button: 0,
  buttons: 1,
  detail: 1,
  clientY: 16,
  target: makeEl({ dragAttr: "false" }),
  preventDefault() {},
});
assert.equal(posted.length, 2);

// 5. Double-click in drag region -> triggers toggle_maximize
windowObj.document.dispatch("dblclick", {
  button: 0,
  buttons: 0,
  clientY: 18,
  target: makeEl({ dragAttr: "" }),
  preventDefault() {},
});
assert.equal(posted.length, 3);
assert.equal(posted[2].cmd, "plugin:window|toggle_maximize");
`
		cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
		cmd.Env = append(cmd.Environ(), "BRIDGE_SCRIPT="+script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Node drag handler test failed: %v\n%s", err, string(out))
		}
	})
}
