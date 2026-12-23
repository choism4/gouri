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
