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

// Compare every supported stable tag, including adjacent patch versions
// that share a script. Hash the bytes a webview receives, not the archive.
func TestGlobalTauriReleaseScripts(t *testing.T) {
	for _, tc := range []struct{ digest, versions string }{
		{"f4d926d57ea3ed179fc3a3131615a87c631e7a790d67df033b8b1f21a8f6c1af", "2.0.0 2.0.1 2.0.2 2.0.3 2.0.4"},
		{"47d984ec94a2018b59aa62685e723afec2969c432a994edd653df2451d46e2b5", "2.0.5 2.0.6"},
		{"bbe603971900dd69a1e64c0e6c9368761b314661ed8957c14a0a04abd7a4cef7", "2.1.0"},
		{"4292f0d0ef604bef7e28b02f6a0df81e7e4604f2254be9b6a092f5c41ab5f14b", "2.1.1"},
		{"e88507b28b1d27df7af57294263d8a671c4a4f1467187d07d186b8d4ac0cc6d3", "2.2.0 2.2.1 2.2.2 2.2.3 2.2.4 2.2.5"},
		{"4aec180d6b2749e756d993ed43fc79bde13715c5a67320f4af4ace8c5db25b10", "2.3.0 2.3.1"},
		{"7acc73d5086254df23169cb1b8210a5b4440a3e21f77e60a4c8473038331e3b9", "2.4.0 2.4.1"},
		{"019995071e5d655c78308110dcdf38e4dea6f07c5b338237595ff77f8e035bfe", "2.5.0 2.5.1"},
		{"df7d971f789496d969baa4a8ec02aaab9ae032ab0ee0cb74f52346724a403872", "2.6.0 2.6.1 2.6.2"},
		{"2d7133f5a67a8297cfb8a1395b7ea48b5f308247fc83234a74274fe1531162a1", "2.7.0"},
		{"d3de39ef38b453da85c3e59c35d34117584eb377f20eccffbb0aa5b15e04b8fb", "2.8.0 2.8.1 2.8.2 2.8.3 2.8.4 2.8.5"},
		{"e8c420df9a9b25c21ea78a161c3bc963ab3bfa6de40172dd4702f584f928991d", "2.9.0 2.9.1 2.9.2 2.9.3"},
		{"6e3fb204ab3cd7628fab6fef0bd49cbcf67881a74a89e9acb2cc496f5fe82d4b", "2.9.4 2.9.5 2.10.0 2.10.1 2.10.2 2.10.3"},
		{"fe12a35f0590762311f4ddc1af023efb6ddc9116095e49828ccc929da69b5518", "2.11.0 2.11.1 2.11.2 2.11.3 2.11.4 2.11.5 2.11.6"},
		{"a5354c0a20fdc756bd5357695aac0620964a42241cd397530437fb8991c5bd74", "2.12.0 2.12.1"},
		{"558d6878d9da2381ffaf0f24a9ee41a1a667fa58a5e559ca27df410831501306", "2.12.2"},
		{"a3b7a940291799a812e00653bc3ddbe087063627bffa9d8d97a4e33debe9e358", "2.12.3 2.12.4 2.12.5"},
		{"9d930033a51fa4880268bbc2504f73e2575e23854537a0f8bbe07d423c35e3e6", "2.12.6 2.12.7"},
		{"81587d9c9e61909b879e37e1b6ee04d32339e86e23267d95d6ef6660def85887", "2.13.0 2.13.1"},
	} {
		for _, version := range strings.Fields(tc.versions) {
			sum := sha256.Sum256([]byte(tauri.GlobalTauriScriptForVersion(version)))
			if hex.EncodeToString(sum[:]) != tc.digest {
				t.Errorf("tauri-v%s: bundle %x, want %s", version, sum, tc.digest)
			}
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
