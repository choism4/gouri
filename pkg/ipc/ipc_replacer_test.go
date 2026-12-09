package ipc_test

import (
	"os/exec"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

// ipcReplacerCases runs in node against a gouriIpcReplacer in scope and checks
// it serializes invoke arguments the way Tauri's process-ipc-message-fn does.
const ipcReplacerCases = `
const assert = require("node:assert/strict");
const args = {
  rgba: new Uint8Array([1, 2, 255]),
  buf: new Uint8Array([7, 8]).buffer,
  map: new Map([["a", 1], ["b", new Uint8Array([3])]]),
  img: { rid: 9, ["__TAURI_TO_IPC_KEY__"]() { return 9; } },
  nested: [{ bytes: new Uint8Array([4]) }],
  plain: { x: 1 },
};
assert.deepEqual(JSON.parse(JSON.stringify(args, gouriIpcReplacer)), {
  rgba: [1, 2, 255],
  buf: [7, 8],
  map: { a: 1, b: [3] },
  img: 9,
  nested: [{ bytes: [4] }],
  plain: { x: 1 },
});
`

func TestIPCReplacerSerializesLikeTauri(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found in PATH")
	}
	run := func(t *testing.T, script string) {
		t.Helper()
		cmd := exec.Command(nodeBin, "-e", script)
		cmd.Env = append(cmd.Environ(), "BRIDGE_SCRIPT="+ipc.BridgeScript())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("node: %v\n%s", err, out)
		}
	}
	t.Run("TransportCodecJS", func(t *testing.T) {
		run(t, ipc.TransportCodecJS+ipcReplacerCases)
	})
	t.Run("bridge.js invoke", func(t *testing.T) {
		run(t, `
const assert = require("node:assert/strict");
const vm = require("node:vm");
const posted = [];
globalThis.window = {
  addEventListener() {}, removeEventListener() {}, dispatchEvent() { return true; },
  webkit: { messageHandlers: { gouri: { postMessage(msg) { posted.push(JSON.parse(msg)); } } } },
};
globalThis.CustomEvent = class { constructor(t, i = {}) { this.type = t; this.detail = i.detail; } };
vm.runInThisContext(process.env.BRIDGE_SCRIPT);
window.__GOURI_INTERNALS__.invoke("plugin:image|new", {
  rgba: new Uint8Array([1, 2, 3, 4]),
  map: new Map([["k", "v"]]),
  res: { ["__TAURI_TO_IPC_KEY__"]() { return 5; } },
});
assert.equal(posted.length, 1);
assert.deepEqual(posted[0].args, { rgba: [1, 2, 3, 4], map: { k: "v" }, res: 5 });
`)
	})
}
