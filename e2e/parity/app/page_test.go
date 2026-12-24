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
const fs = require("fs"), sent = [], listeners = {}, ls = new Map(), idb = new Map();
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
globalThis.__TAURI__ = {
  window: { getCurrentWindow: () => ({ label: "main" }) },
  event: { listen: async (name, fn) => { listeners[name] = fn; } },
  core: { invoke: async (cmd, a) => { sent.push([cmd, a]); } },
};
(0, eval)(fs.readFileSync("dist/app.js", "utf8"));
setTimeout(async () => {
  listeners["parity:cmd"]({ payload: { id: 1, label: "main", op: "storageRead" } });
  await new Promise(r => setTimeout(r, 30));
  listeners["parity:cmd"]({ payload: { id: 2, label: "main", op: "storageWrite", args: { token: "tok-123" } } });
  await new Promise(r => setTimeout(r, 40));
  listeners["parity:cmd"]({ payload: { id: 3, label: "main", op: "storageRead" } });
  await new Promise(r => setTimeout(r, 30));
  const replies = sent.filter(([c]) => c === "trace_reply").map(([, a]) => a);
  console.log(JSON.stringify(replies));
}, 30);`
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
	if len(replies) != 3 {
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
