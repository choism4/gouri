package linux

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Regression: ipc.BridgeScript() (injected after the WebKitGTK internals script by
// every app) replaces window.__GOURI_INTERNALS__ because that script does
// not define __GOURI__. The shared __TAURI_INTERNALS__ script had captured the
// bootstrap object, so __TAURI_INTERNALS__.invoke() posted the request but
// its promise never settled once the runtime resolved the response on the
// current __GOURI_INTERNALS__ (any awaited window getter hung).
func TestTauriInternalsInvokeSettlesWithBridgeScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("node is required in CI: %v", err)
		}
		t.Skipf("node not found: %v", err)
	}
	scripts := strings.Join(buildWindowInitScripts("main", []string{ipc.BridgeScript()}), "\n;\n")
	resolveJS, err := buildResolveJS(core.InvokeResponse{ID: "__ID__", OK: true, Data: false})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "init.js")
	if err := os.WriteFile(scriptPath, []byte(scripts), 0o644); err != nil {
		t.Fatal(err)
	}
	resolveArg, _ := json.Marshal(resolveJS)
	runner := `
const fs = require("fs"); const vm = require("vm");
const posted = [];
const win = { navigator: { platform: "Win32", userAgent: "test" },
  document: { addEventListener() {}, readyState: "complete" },
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  chrome: { webview: { postMessage: (m) => posted.push(m), addEventListener() {} } },
  webkit: { messageHandlers: { gouri: { postMessage: (m) => posted.push(m) } } },
  console, setTimeout, clearTimeout };
win.window = win; win.self = win; win.globalThis = win;
vm.createContext(win);
vm.runInContext(fs.readFileSync(process.argv[1], "utf8"), win);
const p = win.__TAURI_INTERNALS__.invoke("plugin:window|is_fullscreen", { label: "main" });
if (posted.length !== 1) { console.error("posted " + posted.length + " messages"); process.exit(2); }
const msg = typeof posted[0] === "string" ? JSON.parse(posted[0]) : posted[0];
vm.runInContext(` + string(resolveArg) + `.replace("__ID__", msg.id), win);
const timer = setTimeout(() => { console.error("invoke promise never settled"); process.exit(3); }, 500);
p.then((v) => { clearTimeout(timer); if (v !== false) { console.error("resolved " + JSON.stringify(v)); process.exit(4); } },
       (e) => { clearTimeout(timer); console.error("rejected " + e); process.exit(5); });
`
	out, err := exec.Command(node, "-e", runner, scriptPath).CombinedOutput()
	if err != nil {
		t.Fatalf("__TAURI_INTERNALS__.invoke with the WebKitGTK internals + BridgeScript: %v\n%s", err, out)
	}
}
