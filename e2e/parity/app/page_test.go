package main

import (
	"encoding/json"
	"os/exec"
	"testing"
)

// pageStub is the least a page needs to load app.js in node: no window opens.
const pageStub = `
const fs = require("fs"), sent = [], listeners = {};
const node = { addEventListener() {}, value: "" };
globalThis.window = globalThis;
globalThis.navigator ??= {}; // Node before 21
globalThis.addEventListener = () => {};
globalThis.document = { addEventListener() {}, querySelector: () => node };
globalThis.__TAURI__ = {
  window: { getCurrentWindow: () => ({ label: "main" }), Window: { getByLabel: async () => win } },
  event: { listen: async (name, fn) => { listeners[name] = fn; } },
  core: { invoke: async (cmd, a) => { sent.push([cmd, a]); } },
};
const win = {
  title: async () => undefined, theme: async () => null, scaleFactor: async () => NaN,
  isVisible: async () => "true", isFocused: async () => true,
  innerSize: async () => ({ width: 1, $odd: 2, gone: undefined }),
  isEnabled: async () => { throw new Error("no permission"); }, isClosable: async () => { throw "gone"; },
};
(0, eval)(fs.readFileSync("dist/app.js", "utf8"));
setTimeout(() => {
  listeners["parity:cmd"]({ payload: { id: 1, label: "main", op: "getters", args: { window: "main" } } });
  setTimeout(() => {
    const ready = sent.find(([c, a]) => a.event === "ready")[1];
    console.log(JSON.stringify({ reply: sent.find(([c]) => c === "trace_reply")[1], doc: typeof ready.doc, seq: ready.seq }));
  }, 50);
}, 50);`

// TestThePageKeepsTypesAndReasons checks that nothing an app can tell apart
// becomes the same JSON on its way to the driver.
func TestThePageKeepsTypesAndReasons(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	out, err := exec.Command(node, "-e", pageStub).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got struct {
		Reply struct {
			OK   bool
			Data map[string]json.RawMessage
		}
		Doc string
		Seq int
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !got.Reply.OK || got.Doc != "string" || got.Seq != 1 {
		t.Fatalf("got %s", out)
	}
	for name, want := range map[string]string{
		"title": `{"$kind":"undefined","text":""}`, "theme": `null`, "scaleFactor": `{"$number":"NaN"}`,
		"isVisible": `"true"`, "isFocused": `true`,
		"innerSize": `{"width":1,"$$odd":2,"gone":{"$kind":"undefined","text":""}}`,
		"isEnabled": `{"$rejected":"no permission"}`, "isClosable": `{"$rejected":"gone"}`,
		"isMaximized": `{"$kind":"no such method","text":""}`,
	} {
		if string(got.Reply.Data[name]) != want {
			t.Errorf("%s: got %s, want %s", name, got.Reply.Data[name], want)
		}
	}
}

func TestStorageOpsRoundTrip(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	const script = `
const fs = require("fs"), replies = [], listeners = {}, ls = new Map(), idb = new Map();
const node = { addEventListener() {}, value: "" };
let cookie = "";
globalThis.window = globalThis;
globalThis.addEventListener = () => {};
globalThis.location = { origin: "tauri://localhost" };
globalThis.localStorage = { setItem: (k, v) => ls.set(k, v), getItem: (k) => ls.has(k) ? ls.get(k) : null };
Object.defineProperty(globalThis, "document", { value: {
  addEventListener() {}, querySelector: () => node,
  get cookie() { return cookie; },
  set cookie(v) { cookie = String(v).split(";")[0]; },
}});
globalThis.indexedDB = {
  open(name) {
    const req = { result: {
      objectStoreNames: { contains: (s) => idb.has(name + ":" + s) },
      createObjectStore: (s) => { idb.set(name + ":" + s, new Map()); },
      transaction(s) {
        const tx = { objectStore: () => ({
          put: (v, k) => { idb.get(name + ":" + s).set(k, v); setTimeout(() => tx.oncomplete && tx.oncomplete(), 0); },
          get: (k) => { const g = {}; setTimeout(() => { g.result = idb.get(name + ":" + s).get(k); g.onsuccess && g.onsuccess(); }, 0); return g; },
        }) };
        return tx;
      },
      close() {},
    } };
    setTimeout(() => {
      if (!idb.has(name + ":kv")) {
        const tx = { abort() { req.aborted = true; } };
        req.onupgradeneeded && req.onupgradeneeded({ target: { transaction: tx } });
      }
      if (!req.aborted) req.onsuccess && req.onsuccess();
      else req.onerror && req.onerror();
    }, 0);
    return req;
  },
};
// Wait for the actual write acknowledgement before the next read. A busy
// event loop can run several fixed-delay timers before IndexedDB finishes.
let ready;
const started = new Promise(resolve => { ready = resolve; });
const pending = new Map();
function ask(id, op, args) {
  return new Promise(resolve => {
    pending.set(id, resolve);
    listeners["parity:cmd"]({ payload: { id, label: "main", op, args } });
  });
}
globalThis.__TAURI__ = {
  window: { getCurrentWindow: () => ({ label: "main" }) },
  event: { listen: async (name, fn) => { listeners[name] = fn; } },
  core: { invoke: async (cmd, a) => {
    if (cmd === "trace_obs" && a.event === "ready") ready();
    if (cmd === "trace_reply") {
      replies.push(a);
      const done = pending.get(a.id);
      pending.delete(a.id);
      if (done) done();
    }
  } },
};
const timeout = setTimeout(() => {
  console.error("missing storage reply", [...pending.keys()], replies);
  process.exit(1);
}, 5000);
(0, eval)(fs.readFileSync("dist/app.js", "utf8"));
started.then(async () => {
  await ask(1, "storageRead");
  await ask(2, "storageWrite", { token: "tok-123" });
  await ask(3, "storageRead");
  clearTimeout(timeout);
  console.log(JSON.stringify(replies));
});`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var replies []struct {
		ID   int
		OK   bool
		Data map[string]any
	}
	if err := json.Unmarshal(out, &replies); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(replies) != 3 || replies[0].ID != 1 || replies[1].ID != 2 || replies[2].ID != 3 {
		t.Fatalf("got %d replies: %s", len(replies), out)
	}
	if !replies[0].OK || replies[0].Data["localStorage"] != nil || replies[0].Data["cookie"] != nil || replies[0].Data["indexedDB"] != nil {
		t.Fatalf("initial read = %+v", replies[0])
	}
	for _, r := range replies[1:] {
		if !r.OK || r.Data["localStorage"] != "tok-123" || r.Data["cookie"] != "tok-123" || r.Data["indexedDB"] != "tok-123" || r.Data["origin"] != "tauri://localhost" {
			t.Fatalf("reply %d = %+v", r.ID, r)
		}
	}
}

// inputStub loads app.js with a page that has one element and nothing native.
const inputStub = `
const fs = require("fs"), sent = [], on = {}, calls = [];
const field = { id: "text", value: "하", selectionStart: 1, selectionEnd: 1, addEventListener() {}, getBoundingClientRect: () => ({ x: 0, y: 0, width: 1, height: 1 }) };
globalThis.window = globalThis;
globalThis.innerWidth = 900; globalThis.innerHeight = 612; globalThis.outerWidth = 900; globalThis.outerHeight = 640; globalThis.devicePixelRatio = 1;
globalThis.screen = { width: 1, height: 1 };
globalThis.location = { pathname: "/", origin: "o" };
globalThis.matchMedia = () => ({ matches: false });
globalThis.addEventListener = (n, f) => { on["window:" + n] = f; };
let slot;
globalThis.document = {
  addEventListener(n, f) { (on[n] ||= []).push(f); }, querySelector: () => field, activeElement: field, hasFocus: () => true,
  documentElement: { style: {}, clientWidth: 900 },
  createElement: () => ({ style: {}, getBoundingClientRect: () => ({ x: innerWidth - 290, y: 10, width: 270, height: 150 }) }),
  body: { style: {}, appendChild(e) { slot = e; } },
};
const listeners = {};
globalThis.__TAURI__ = {
  window: { getCurrentWindow: () => ({ label: "main" }), Window: {} },
  event: { listen: async (name, fn) => { listeners[name] = fn; } },
  core: { invoke: async (cmd, a) => { sent.push([cmd, a]); if (cmd === "native_view") { calls.push([a.name, a.mode, a.x, a.y, a.w, a.h, a.inner, a.leave].join(" ")); return { clicks: "taken" }; } } },
};
(0, eval)(fs.readFileSync("dist/app.js", "utf8"));
const wait = () => new Promise(r => setTimeout(r, 20));
let id = 0;
async function ask(op, args) {
  listeners["parity:cmd"]({ payload: { id: ++id, label: "main", op, args } });
  await wait();
  return sent.find(([c, a]) => c === "trace_reply" && a.id === id)[1];
}
async function said(name, e) {
  const from = sent.length;
  (on[name] || []).forEach(f => f({ target: field, isTrusted: true, ...e }));
  await wait();
  return sent.slice(from).map(([, a]) => [a.event, a.data]);
}
(async () => {
  await wait();
  const key = { key: "Process", code: "KeyG", shiftKey: false, ctrlKey: false, altKey: false, metaKey: false, keyCode: 229, isComposing: true }, input = { inputType: "insertCompositionText", data: "하", isComposing: true };
  const out = { before: [await said("keydown", key), await said("input", input), await said("compositionupdate", input), (await ask("dom")).data.caret] };
  await ask("watchIME"); await ask("watchIME");
  out.after = [await said("keydown", key), await said("input", input), await said("compositionupdate", input), (await ask("dom")).data.caret];
  await ask("nativeView", { name: "corner", mode: "through", slot: "corner" });
  innerWidth = 800;
  on["window:resize"]({ isTrusted: true });
  innerWidth = 700;
  on["window:resize"]({ isTrusted: true }); // while the first one is still under way
  await wait();
  out.calls = calls;
  console.log(JSON.stringify(out));
})();`

// TestThePageWatchesAnInputMethodOnlyWhenAsked also checks that a native view
// follows the layout to where it ends up.
func TestThePageWatchesAnInputMethodOnlyWhenAsked(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	out, err := exec.Command(node, "-e", inputStub).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got struct {
		Before, After []json.RawMessage
		Calls         []string
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	check := func(what string, got []json.RawMessage, want ...string) {
		for i := range want {
			if string(got[i]) != want[i] {
				t.Errorf("%s, %d:\n got %s\nwant %s", what, i, got[i], want[i])
			}
		}
	}
	const key, input = `"key":"Process","code":"KeyG","shift":false,"ctrl":false,"alt":false,"meta":false`, `"on":"text","inputType":"insertCompositionText","value":"하"`
	check("before", got.Before, `[["dom:keydown",{`+key+`,"trusted":true}]]`, `[["dom:input",{`+input+`,"trusted":true}]]`, `[]`, `null`)
	check("after", got.After, `[["dom:keydown",{`+key+`,"keyCode":229,"composing":true,"trusted":true}]]`,
		`[["dom:input",{`+input+`,"data":"하","composing":true,"caret":{"start":1,"end":1},"trusted":true}]]`,
		`[["dom:compositionupdate",{"on":"text","data":"하","value":"하","trusted":true}]]`, `{"start":1,"end":1}`)
	if len(got.Calls) < 2 || got.Calls[0] != "corner through 610 10 270 150 612 0" || got.Calls[len(got.Calls)-1] != "corner through 410 10 270 150 612 0" {
		t.Errorf("the view was put at %q", got.Calls)
	}
}
