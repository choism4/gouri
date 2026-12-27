// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

func TestGlobalTauriScriptMatchesUpstreamSHA256(t *testing.T) {
	sum := sha256.Sum256([]byte(tauri.GlobalTauriScript()))
	got := hex.EncodeToString(sum[:])
	if got != tauri.GlobalTauriScriptSHA256 {
		t.Fatalf("scripts/bundle.global.js sha256 = %s, want %s (tauri 2.12.7)", got, tauri.GlobalTauriScriptSHA256)
	}
}

func TestGlobalTauriScriptForVersion(t *testing.T) {
	const v13 = "81587d9c9e61909b879e37e1b6ee04d32339e86e23267d95d6ef6660def85887"
	for version, want := range map[string]string{
		"":       tauri.GlobalTauriScriptSHA256,
		"2.12.7": tauri.GlobalTauriScriptSHA256,
		"2.13.0": v13, "2.13.1": v13, "2.13.1+build": v13,
	} {
		sum := sha256.Sum256([]byte(tauri.GlobalTauriScriptForVersion(version)))
		if hex.EncodeToString(sum[:]) != want {
			t.Errorf("crate %q global script sha256 = %x, want %s", version, sum, want)
		}
	}
}

func TestGlobalTauriScriptAndTauriAPICommands(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `
const calls = [];
const listeners = new Map();
let nextCB = 1;
const callbacks = new Map();
globalThis.window = globalThis;
globalThis.isTauri = true;
globalThis.__TAURI_INTERNALS__ = {
  metadata: { currentWindow: { label: "main" }, currentWebview: { label: "main" } },
  transformCallback(fn, once) {
    const id = nextCB++;
    callbacks.set(id, { fn, once });
    return id;
  },
  unregisterCallback(id) { callbacks.delete(id); },
  convertFileSrc(p, proto) { return proto + "://localhost/" + p; },
  async invoke(cmd, args) {
    calls.push({ cmd, args });
    if (cmd === "plugin:event|listen") {
      listeners.set(args.event, args.handler);
      return 1;
    }
    if (cmd === "plugin:window|get_all_windows") return ["main"];
    if (cmd === "plugin:menu|new") return [1, "Menu"];
    if (cmd === "plugin:tray|new") return [2, "parity-tray"];
    return null;
  },
};
globalThis.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };

const fs = require("node:fs");
eval(fs.readFileSync(process.env.BUNDLE_PATH, "utf8"));

(async () => {
  const T = window.__TAURI__;
  const w = T.window.getCurrentWindow();
  const resToggle = await w.toggleMaximize();
  const resMin = await w.minimize();
  await w.setFullscreen(true);
  await w.onCloseRequested(() => {});
  new T.webviewWindow.WebviewWindow("second", { url: "index.html", width: 420, height: 420 });
  const menu = await T.menu.Menu.new({ items: [{ id: "a", text: "A" }] });
  await T.tray.TrayIcon.new({ id: "parity-tray", menu, action() {} });
  if (resToggle !== null) throw new Error("toggleMaximize returned " + String(resToggle));
  if (resMin !== null) throw new Error("minimize returned " + String(resMin));
  console.log(JSON.stringify(calls));
})().catch((e) => { console.error(e); process.exit(1); });
`
	dir := t.TempDir()
	bundlePath := filepath.Join(dir, "bundle.global.js")
	if err := os.WriteFile(bundlePath, []byte(tauri.GlobalTauriScript()), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", script)
	cmd.Env = append(os.Environ(), "BUNDLE_PATH="+bundlePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node bundle.global.js check failed: %v\n%s", err, out)
	}
	var calls []struct {
		Cmd  string         `json:"cmd"`
		Args map[string]any `json:"args"`
	}
	if err := json.Unmarshal(out, &calls); err != nil {
		t.Fatalf("decode calls: %v\n%s", err, out)
	}
	assertCall := func(wantCmd string, check func(map[string]any)) {
		t.Helper()
		for _, c := range calls {
			if c.Cmd == wantCmd {
				if check != nil {
					check(c.Args)
				}
				return
			}
		}
		t.Fatalf("missing call %q in %+v", wantCmd, calls)
	}
	assertCall("plugin:window|toggle_maximize", nil)
	assertCall("plugin:window|minimize", nil)
	assertCall("plugin:window|set_fullscreen", func(a map[string]any) {
		if v, ok := a["value"].(bool); !ok || !v {
			t.Fatalf("set_fullscreen args = %+v, want value:true", a)
		}
	})
	assertCall("plugin:event|listen", func(a map[string]any) {
		if a["event"] != "tauri://close-requested" {
			t.Fatalf("listen event = %+v, want tauri://close-requested", a)
		}
	})
	assertCall("plugin:webview|create_webview_window", func(a map[string]any) {
		opts, _ := a["options"].(map[string]any)
		if opts["label"] != "second" {
			t.Fatalf("create_webview_window options = %+v, want label:second", opts)
		}
	})
	assertCall("plugin:tray|new", func(a map[string]any) {
		h, _ := a["handler"].(string)
		if !strings.HasPrefix(h, "__CHANNEL__:") {
			t.Fatalf("tray|new handler = %#v, want __CHANNEL__:<id>", a["handler"])
		}
	})

	// Also exercise the unmodified @tauri-apps/api npm package (ESM) when present.
	apiDir := os.Getenv("GOURI_TAURI_API_DIR")
	if apiDir == "" {
		return
	}
	esmPath := filepath.Join(dir, "tauri_api_page.mjs")
	esmScript := `
import { pathToFileURL } from "node:url";
import { join } from "node:path";

const calls = [];
let nextCB = 1;
const callbacks = new Map();
globalThis.window = globalThis;
globalThis.isTauri = true;
globalThis.__TAURI_INTERNALS__ = {
  metadata: { currentWindow: { label: "main" }, currentWebview: { label: "main" } },
  transformCallback(fn, once) {
    const id = nextCB++;
    callbacks.set(id, { fn, once });
    return id;
  },
  unregisterCallback(id) { callbacks.delete(id); },
  convertFileSrc(p, proto) { return proto + "://localhost/" + p; },
  async invoke(cmd, args) {
    calls.push({ cmd, args });
    if (cmd === "plugin:event|listen") return 1;
    if (cmd === "plugin:window|get_all_windows") return ["main"];
    if (cmd === "plugin:menu|new") return [1, "Menu"];
    if (cmd === "plugin:tray|new") return [2, "parity-tray"];
    return null;
  },
};
globalThis.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };

const apiDir = process.env.GOURI_TAURI_API_DIR;
const load = (f) => import(pathToFileURL(join(apiDir, f)).href);
const winMod = await load("window.js");
const wvMod = await load("webviewWindow.js");
const menuMod = await load("menu.js");
const trayMod = await load("tray.js");

const w = winMod.getCurrentWindow();
if ((await w.toggleMaximize()) !== null) throw new Error("toggleMaximize != null");
if ((await w.minimize()) !== null) throw new Error("minimize != null");
await w.setFullscreen(true);
await w.onCloseRequested(() => {});
new wvMod.WebviewWindow("second", { url: "index.html", width: 420, height: 420 });
const menu = await menuMod.Menu.new({ items: [{ id: "a", text: "A" }] });
await trayMod.TrayIcon.new({ id: "parity-tray", menu, action() {} });
console.log(JSON.stringify(calls));
`
	if err := os.WriteFile(esmPath, []byte(esmScript), 0o600); err != nil {
		t.Fatal(err)
	}
	esmCmd := exec.Command(node, esmPath)
	esmCmd.Env = append(os.Environ(), "GOURI_TAURI_API_DIR="+apiDir)
	esmOut, err := esmCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node @tauri-apps/api check failed: %v\n%s", err, esmOut)
	}
	calls = nil
	if err := json.Unmarshal(esmOut, &calls); err != nil {
		t.Fatalf("decode @tauri-apps/api calls: %v\n%s", err, esmOut)
	}
	assertCall("plugin:window|toggle_maximize", nil)
	assertCall("plugin:window|minimize", nil)
	assertCall("plugin:window|set_fullscreen", func(a map[string]any) {
		if v, ok := a["value"].(bool); !ok || !v {
			t.Fatalf("@tauri-apps/api set_fullscreen args = %+v, want value:true", a)
		}
	})
	assertCall("plugin:event|listen", func(a map[string]any) {
		if a["event"] != "tauri://close-requested" {
			t.Fatalf("@tauri-apps/api listen event = %+v", a)
		}
	})
	assertCall("plugin:webview|create_webview_window", func(a map[string]any) {
		opts, _ := a["options"].(map[string]any)
		if opts["label"] != "second" {
			t.Fatalf("@tauri-apps/api create_webview_window options = %+v", opts)
		}
	})
	assertCall("plugin:tray|new", func(a map[string]any) {
		h, _ := a["handler"].(string)
		if !strings.HasPrefix(h, "__CHANNEL__:") {
			t.Fatalf("@tauri-apps/api tray|new handler = %#v", a["handler"])
		}
	})
}
