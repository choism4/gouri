package ipc_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/jsbundle"
	"github.com/choism4/gouri/pkg/ipc"
)

const compatDir = "../../js/@gouri-apps/tauri-compat"

func bundleGlobalTauri(t *testing.T) string {
	t.Helper()
	ns := make([]jsbundle.Namespace, 0, len(ipc.GlobalTauriNamespaces))
	for _, n := range ipc.GlobalTauriNamespaces {
		ns = append(ns, jsbundle.Namespace{Key: n.Key, Module: n.Module, Plugin: n.Plugin})
	}
	out, err := jsbundle.Bundle(os.DirFS(compatDir), ns)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// window.__TAURI__ is the bundle of the canonical compat sources (the
// embedded copy is kept identical by pkg/migrate), it is the same on every
// call, and bundling is deterministic, so every process builds the same
// script.
func TestGlobalTauriScriptIsTheCompatBundle(t *testing.T) {
	want := bundleGlobalTauri(t)
	if got := ipc.GlobalTauriScript(); got != want {
		t.Fatal("window.__TAURI__ differs from the bundle of js/@gouri-apps/tauri-compat; is pkg/migrate/compat_assets out of sync?")
	}
	if again := bundleGlobalTauri(t); again != want {
		t.Fatal("bundling the compat sources twice gave different scripts")
	}
	first := ipc.GlobalTauriScript()
	if second := ipc.GlobalTauriScript(); unsafe.StringData(first) != unsafe.StringData(second) {
		t.Fatal("GlobalTauriScript rebuilt the script instead of reusing it")
	}
}

// globalTauriNodeTest runs the generated script in a Node vm context shaped
// like a webview and compares window.__TAURI__ with the compat modules.
const globalTauriNodeTest = `
import assert from "node:assert/strict";
import vm from "node:vm";
import { pathToFileURL } from "node:url";
import path from "node:path";
const script = process.env.GLOBAL_TAURI_JS;
const compatDir = process.env.COMPAT_DIR;
const namespaces = JSON.parse(process.env.NAMESPACES);

function makeWindow(top) {
  const calls = [];
  const win = {
    console,
    __GOURI_INTERNALS__: {
      invoke(cmd, args) { calls.push({ cmd, args }); return Promise.resolve(cmd === "plugin:window|title" ? "Native title" : null); },
      currentWindowLabel() { return "main"; },
      listen() { return Promise.resolve(function () {}); },
    },
    __GOURI_WINDOW_LABEL__: "main",
  };
  win.window = win;
  win.self = win;
  win.top = top === undefined ? win : top;
  win.globalThis = win;
  return { win, calls };
}

// Main frame: window.__TAURI__ with upstream's layout.
const { win, calls } = makeWindow();
const ctx = vm.createContext(win);
vm.runInContext(script, ctx);
const T = win.__TAURI__;
assert.ok(T, "window.__TAURI__ is defined");
const core = namespaces.filter((n) => !n.Plugin).map((n) => n.Key).sort();
assert.equal(JSON.stringify(Object.keys(T).sort()), JSON.stringify(core), "core namespaces are the enumerable properties");
for (const n of namespaces.filter((n) => n.Plugin)) {
  const d = Object.getOwnPropertyDescriptor(T, n.Key);
  assert.ok(d, "plugin namespace " + n.Key + " is defined");
  assert.equal(d.enumerable, false, n.Key + " is non-enumerable like api-iife.js");
  assert.equal(d.writable, false, n.Key + " is read-only like api-iife.js");
}

// Every namespace exposes exactly the compat module's exports.
for (const n of namespaces) {
  const mod = await import(pathToFileURL(path.join(compatDir, n.Module)).href);
  assert.equal(JSON.stringify(Object.keys(T[n.Key]).sort()), JSON.stringify(Object.keys(mod).sort()), "window.__TAURI__." + n.Key + " exports");
  for (const k of Object.keys(mod)) {
    assert.equal(typeof T[n.Key][k], typeof mod[k], "window.__TAURI__." + n.Key + "." + k + " type");
  }
}

// Shared module instances, like one bundle: fs re-exports path's BaseDirectory.
assert.equal(T.fs.BaseDirectory, T.path.BaseDirectory);
assert.equal(T.window.Window, Object.getPrototypeOf(T.webviewWindow.WebviewWindow));

// Calls go through the IPC transport at call time.
await T.core.invoke("my_command", { a: 1 });
assert.equal(JSON.stringify(calls.at(-1)), JSON.stringify({ cmd: "my_command", args: { a: 1 } }));
const title = await T.window.getCurrentWindow().title();
assert.equal(title, "Native title");
assert.equal(JSON.stringify(calls.at(-1)), JSON.stringify({ cmd: "plugin:window|title", args: { label: "main" } }));

// Sub-frames get no window.__TAURI__ (Tauri injects it in the main frame only).
const frame = makeWindow({});
vm.runInContext(script, vm.createContext(frame.win));
assert.equal(frame.win.__TAURI__, undefined);
console.log("ok");
`

func TestGlobalTauriScriptMatchesCompatModules(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI to check window.__TAURI__")
		}
		t.Skip("node not found in PATH")
	}
	dir := t.TempDir()
	testFile := filepath.Join(dir, "global_tauri_test.mjs")
	if err := os.WriteFile(testFile, []byte(globalTauriNodeTest), 0o644); err != nil {
		t.Fatal(err)
	}
	absCompat, err := filepath.Abs(compatDir)
	if err != nil {
		t.Fatal(err)
	}
	nsJSON, err := json.Marshal(ipc.GlobalTauriNamespaces)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(nodeBin, testFile)
	cmd.Env = append(os.Environ(),
		"GLOBAL_TAURI_JS="+ipc.GlobalTauriScript(),
		"COMPAT_DIR="+absCompat,
		"NAMESPACES="+string(nsJSON),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("window.__TAURI__ check failed: %v\n%s", err, out)
	}
}

// window.__TAURI__ goes after the IPC internals (which runtimes add first) and
// before the app's init scripts, only when app.withGlobalTauri is set.
func TestPrependGlobalTauri(t *testing.T) {
	app := []string{"app-a", "app-b"}
	if got := ipc.PrependGlobalTauri(false, app); len(got) != 2 || got[0] != "app-a" || got[1] != "app-b" {
		t.Fatalf("disabled: %q", got)
	}
	got := ipc.PrependGlobalTauri(true, app)
	if len(got) != 3 || got[0] != ipc.GlobalTauriScript() || got[1] != "app-a" || got[2] != "app-b" {
		t.Fatalf("enabled: got %d scripts", len(got))
	}
	got[1] = "changed"
	if app[0] != "app-a" {
		t.Fatal("PrependGlobalTauri must not alias the caller's slice")
	}
}
