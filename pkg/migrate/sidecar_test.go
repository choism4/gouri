package migrate

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	tipc "github.com/choism4/gouri/internal/port/tauri/ipc"
	shell "github.com/choism4/gouri/internal/port/tauripluginshell"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestMigratedSidecarFromPage(t *testing.T) {
	project := t.TempDir()
	srcTauri := filepath.Join(project, "src-tauri")
	for _, dir := range []string{
		filepath.Join(srcTauri, "src"),
		filepath.Join(srcTauri, "capabilities"),
		filepath.Join(srcTauri, "binaries"),
		filepath.Join(project, "dist"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(project, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("dist/index.html", "<!doctype html><html><body>ok</body></html>")
	write("src-tauri/Cargo.toml", `[package]
name = "sidecar-demo"
version = "0.1.0"
edition = "2021"
[dependencies]
tauri = "2"
tauri-plugin-shell = "=2.6.0"
`)
	write("src-tauri/src/main.rs", `fn main() {
	tauri::Builder::default()
		.plugin(tauri_plugin_shell::init())
		.run(tauri::generate_context!())
		.expect("error while running tauri application");
}
`)
	write("src-tauri/tauri.conf.json", `{
  "productName": "sidecar-demo",
  "version": "0.1.0",
  "identifier": "org.example.sidecardemo",
  "build": { "frontendDist": "../dist" },
  "app": { "windows": [{ "label": "main", "width": 400, "height": 300 }] },
  "bundle": { "externalBin": ["binaries/my-sidecar", "flat-helper", "binaries/win-helper"] }
}`)
	write("src-tauri/capabilities/default.json", `{
  "identifier": "default",
  "windows": ["main"],
  "permissions": [
    "core:default",
    {
      "identifier": "shell:allow-execute",
      "allow": [
        { "name": "binaries/my-sidecar", "sidecar": true, "args": true },
        { "name": "flat-helper", "sidecar": true, "args": true },
        { "name": "binaries/win-helper", "sidecar": true, "args": true }
      ]
    }
  ]
}`)

	outDir := filepath.Join(project, "gouri-backend")
	report, err := Run(Options{
		SourcePath:  srcTauri,
		OutputDir:   outDir,
		PackageName: "main",
	})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	// Bundler and `gouri dev` must keep the rebased paths in core.Config.
	cfgData, err := os.ReadFile(filepath.Join(outDir, "gouri.conf.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(cfgData)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	wantRebased := []string{"../src-tauri/binaries/my-sidecar", "../src-tauri/flat-helper", "../src-tauri/binaries/win-helper"}
	if strings.Join(cfg.Bundle.ExternalBin, ",") != strings.Join(wantRebased, ",") {
		t.Fatalf("core.Config.Bundle.ExternalBin = %v, want %v", cfg.Bundle.ExternalBin, wantRebased)
	}

	// Shell permission summary lines must reflect their real commands.
	for _, perm := range []struct{ in, want string }{
		{"shell:allow-execute", "plugin:shell|execute"},
		{"shell:allow-spawn", "plugin:shell|spawn"},
		{"shell:allow-kill", "plugin:shell|kill"},
		{"shell:allow-stdin-write", "plugin:shell|stdin_write"},
		{"shell:allow-open", "plugin:shell|open"},
		{"shell:default", "plugin:shell|open"},
	} {
		got, ok, _ := mapTauriPermission(perm.in)
		if !ok || got != perm.want {
			t.Errorf("mapTauriPermission(%q) = (%q, %v), want (%q, true)", perm.in, got, ok, perm.want)
		}
	}
	foundExec := false
	for _, pm := range report.Capabilities {
		if pm.Permission == "shell:allow-execute" && pm.GouriPlugin == "plugin:shell|execute" {
			foundExec = true
		}
	}
	if !foundExec {
		t.Errorf("report.Capabilities missing shell:allow-execute -> plugin:shell|execute: %+v", report.Capabilities)
	}

	// ConvertConfig must expose original tauri.conf.json externalBin names to app.Config() and plugins.
	converted, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{})
	if err != nil {
		t.Fatalf("ConvertConfig: %v", err)
	}
	wantOrig := []string{"binaries/my-sidecar", "flat-helper", "binaries/win-helper"}
	if converted.Config.Bundle.ExternalBin == nil || strings.Join(*converted.Config.Bundle.ExternalBin, ",") != strings.Join(wantOrig, ",") {
		t.Fatalf("converted.Config.Bundle.ExternalBin = %v, want %v", converted.Config.Bundle.ExternalBin, wantOrig)
	}

	// Run the real shell plugin execute handler on an in-memory app using the converted config.
	p := shell.Init()
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{
		HostCreatesWindows: true,
		Config:             converted.Config,
		TauriConfigSource:  converted.TauriConfigSource,
	})
	if err != nil {
		t.Fatalf("build app: %v", err)
	}
	h := app.Handle()
	if err := h.Plugin(p); err != nil {
		t.Fatalf("register shell plugin: %v", err)
	}
	wv, err := tauri.NewWebviewWindowBuilder(h, "main", tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlApp, Value: "index.html"}).Build()
	if err != nil {
		t.Fatalf("build main window: %v", err)
	}
	win := wv.Webview
	callExec := func(program string) (ok bool, body string) {
		t.Helper()
		var gotOK bool
		var gotBody string
		done := make(chan struct{})
		raw := `{"program":"` + program + `","args":[],"options":{"sidecar":true}}`
		msg := tipc.NewInvokeMessage(win, "execute", tipc.NewInvokeBodyJSON([]byte(raw)), nil)
		captured := tipc.NewInvokeResolver(win, func(_ tipc.Webview, _ string, r tipc.InvokeResponse, _, _ tipc.CallbackFn) {
			gotOK = !r.IsErr
			if r.IsErr {
				gotBody = string(r.Err.Value)
			} else {
				gotBody = r.Ok.JSON
			}
			close(done)
		}, "execute", 0, 1).AtOnce()
		if !p.ExtendAPI(tipc.Invoke{Message: msg, Resolver: captured}) {
			t.Fatal("shell plugin did not handle execute")
		}
		<-done
		return gotOK, gotBody
	}

	// Configured names must pass the externalBin check (even if the binary isn't on disk yet,
	// we must NOT get "sidecar not configured under `tauri.conf.json > bundle > externalBin`").
	for _, prog := range []string{"binaries/my-sidecar", "flat-helper", "binaries/win-helper", "binaries/win-helper.exe"} {
		_, body := callExec(prog)
		if strings.Contains(body, "sidecar not configured under") {
			t.Errorf("configured sidecar %q rejected as unconfigured: %s", prog, body)
		}
	}

	// Unlisted name must stay refused with exact Tauri text.
	ok, body := callExec("binaries/other-sidecar")
	if ok || !strings.Contains(body, "sidecar not configured under `tauri.conf.json > bundle > externalBin`: binaries/other-sidecar") {
		t.Errorf("unlisted sidecar got ok=%v body=%s", ok, body)
	}

	// Non-migrated app (no TauriConfigSource) keeps cfg.Bundle.ExternalBin unchanged.
	plainConv, err := desktopadapter.ConvertConfig(core.Config{
		ProductName: "plain",
		Identifier:  "org.example.plain",
		Bundle:      core.BundleConfig{ExternalBin: []string{"bin/tool"}},
	}, desktopadapter.Settings{})
	if err != nil {
		t.Fatalf("ConvertConfig plain: %v", err)
	}
	if plainConv.Config.Bundle.ExternalBin == nil || strings.Join(*plainConv.Config.Bundle.ExternalBin, ",") != "bin/tool" {
		t.Errorf("plain ExternalBin = %v, want [bin/tool]", plainConv.Config.Bundle.ExternalBin)
	}

	// Go Sidecar() still resolves both flat and nested names (propagating macOS
	// /var symlink check from tauriutils.CurrentExe(), as on CI runners).
	_, pathErr := tauriutils.CurrentExe()
	for _, name := range []string{"my-sidecar", "binaries/my-sidecar"} {
		_, err := shell.NewSidecarCommand(name)
		if runtime.GOOS == "darwin" && errors.Is(pathErr, os.ErrInvalid) {
			if !errors.Is(err, os.ErrInvalid) || err.Error() != pathErr.Error() {
				t.Errorf("NewSidecarCommand(%q): got %v, want %v", name, err, pathErr)
			}
		} else if err != nil {
			t.Errorf("NewSidecarCommand(%q): %v", name, err)
		}
	}

	// Context config seen by the page must match app.Config().
	data, err := tauriutils.MarshalContextConfig(converted.Config, "2.12.7", converted.TauriConfigSource, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"binaries/my-sidecar"`) || strings.Contains(string(data), `"../src-tauri/binaries/my-sidecar"`) {
		t.Errorf("context config externalBin mismatch: %s", data)
	}
}

func TestMenuGuidanceCommentUsesWithAppMenu(t *testing.T) {
	got := formatMenuGuidanceComments([]MigratedMenu{
		{
			ID:         "file",
			Title:      "File",
			SourceFile: "src/lib.rs",
			Line:       10,
			Items: []MigratedMenuItem{
				{Kind: "item", ID: "open", Label: "Open", Accelerator: "CmdOrCtrl+O"},
				{Kind: "separator"},
				{Kind: "predefined", Predefined: "close_window", Label: "Close Window"},
				{Kind: "predefined", Predefined: "select_all"},
				{Kind: "predefined", Predefined: "quit", Label: "Quit"},
				{Kind: "submenu", Label: "Recent"},
			},
		},
	})
	if strings.Contains(got, "WithMenu(") {
		t.Fatalf("comment still references WithMenu:\n%s", got)
	}
	for _, want := range []string{
		"gourirt.WithAppMenu(gourirt.AppMenu{",
		"gourirt.SetAppMenu(app, gourirt.AppMenu{...})",
		`{ID: "file", Label: "File", Submenu: []core.MenuItem{`,
		`{ID: "open", Label: "Open", Accelerator: "CmdOrCtrl+O"},`,
		`{Role: "Separator"},`,
		`{Role: "CloseWindow", Label: "Close Window"},`,
		`{Role: "SelectAll"},`,
		`{Role: "Quit", Label: "Quit"},`,
		`{Label: "Recent", Submenu: []core.MenuItem{}}, // nested items omitted; port from Rust source`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in comment:\n%s", want, got)
		}
	}
}
