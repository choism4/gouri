package migrate

import (
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

func TestAllKnownPredefinedMenuRolesAccepted(t *testing.T) {
	src, err := os.ReadFile("menu_scanner.go")
	if err != nil {
		t.Fatalf("read menu_scanner.go: %v", err)
	}
	fnStart := strings.Index(string(src), "func isKnownPredefinedMethod(")
	if fnStart < 0 {
		t.Fatal("could not locate isKnownPredefinedMethod in menu_scanner.go")
	}
	fnEnd := strings.Index(string(src)[fnStart:], "\n}")
	if fnEnd < 0 {
		t.Fatal("could not locate end of isKnownPredefinedMethod")
	}
	body := string(src)[fnStart : fnStart+fnEnd]
	reLit := regexp.MustCompile(`"([a-z_]+)"`)
	matches := reLit.FindAllStringSubmatch(body, -1)
	if len(matches) < 16 {
		t.Fatalf("extracted %d predefined methods, want >= 16", len(matches))
	}

	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{
		HostCreatesWindows: true,
	})
	if err != nil {
		t.Fatalf("build headless app: %v", err)
	}
	h := app.Handle()
	for _, m := range matches {
		method := m[1]
		role := rustIdentToGoPascal(method)
		comment := formatMenuGuidanceComments([]MigratedMenu{
			{
				Title: "App",
				Items: []MigratedMenuItem{{Kind: "predefined", Predefined: method}},
			},
		})
		wantLine := `{Role: "` + role + `"}`
		if !strings.Contains(comment, wantLine) {
			t.Errorf("formatMenuGuidanceComments(%q) missing %s:\n%s", method, wantLine, comment)
		}
		item, err := tauri.NewPredefinedMenuItem(h, role, nil)
		if err != nil {
			t.Errorf("NewPredefinedMenuItem(%q) (from Rust %q) failed: %v", role, method, err)
		}
		if item != nil {
			item.Close()
		}
	}
}

func TestStubHintsAndMenuCommentCompileAndVet(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	proj := t.TempDir()
	srcTauri := filepath.Join(proj, "src-tauri")
	for _, dir := range []string{
		filepath.Join(srcTauri, "src"),
		filepath.Join(srcTauri, "capabilities"),
		filepath.Join(proj, "dist"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proj, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("dist/index.html", "<!doctype html><html><body>ok</body></html>")
	write("src-tauri/Cargo.toml", `[package]
name = "own-commands-hints"
version = "0.1.0"
edition = "2021"

[dependencies]
tauri = { version = "2", features = ["tray-icon"] }
tauri-plugin-shell = "2"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
tokio = { version = "1", features = ["sync"] }
`)
	write("src-tauri/tauri.conf.json", `{
  "productName": "own-commands-hints",
  "version": "0.1.0",
  "identifier": "org.example.hints",
  "build": { "frontendDist": "../dist" },
  "app": { "windows": [{ "label": "main", "width": 400, "height": 300 }] }
}`)
	write("src-tauri/capabilities/default.json", `{
  "identifier": "default",
  "windows": ["main"],
  "permissions": ["core:default", "shell:allow-execute"]
}`)
	write("src-tauri/src/commands.rs", `#[tauri::command]
pub fn mod_cmd() -> String {
    "Hello from commands module!".into()
}
`)
	write("src-tauri/src/lib.rs", `use serde::{Serialize, Serializer};
use std::sync::Mutex;
use tauri::ipc::{Channel, Request, Response};
use tauri::menu::{MenuBuilder, SubmenuBuilder};
use tauri::tray::TrayIconBuilder;
use tauri::{AppHandle, Emitter, EventTarget, Listener, Manager, State, Webview, WebviewWindow, Window, WindowEvent};
use tauri_plugin_shell::ShellExt;

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct DownloadStarted<'a> {
    pub url: &'a str,
    pub download_id: usize,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase", rename_all_fields = "camelCase", tag = "event", content = "data")]
pub enum DownloadEvent {
    Started {
        url: String,
        download_id: usize,
        content_length: usize,
    },
    Progress {
        chunk_length: usize,
    },
    Finished,
}

#[derive(Debug)]
pub enum StrError {
    Io(std::io::Error),
}

impl Serialize for StrError {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str("io")
    }
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum ErrorKind {
    Io(String),
    Utf8(String),
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Inner {
    pub item_id: u32,
    pub label: String,
}

#[derive(Serialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum InternallyTaggedNewtype {
    Wrap(Inner),
    Empty,
}

#[derive(Serialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum InternallyTaggedUnknown {
    Wrap(UnknownInner),
    Empty,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub enum ExternalUnknown {
    Wrap(UnknownInner),
}

#[derive(Debug)]
pub enum TaggedError {
    Io(std::io::Error),
    Utf8(std::string::FromUtf8Error),
}

impl Serialize for TaggedError {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str("tagged")
    }
}

#[derive(Default)]
pub struct AppState {
    pub counter: u32,
}

pub struct MyState(pub String);
pub struct AsyncState {
    pub count: u32,
}
pub struct AppData {
    pub welcome_message: &'static str,
}
pub struct Database;

#[derive(Serialize)]
pub struct CustomResponse {
    pub message: String,
    pub other_val: usize,
}

mod commands;

#[tauri::command]
pub fn basic_cmd() {}

#[tauri::command]
pub fn camel_arg(invoke_message: String) -> String {
    invoke_message
}

#[tauri::command(rename_all = "snake_case")]
pub fn snake_arg(invoke_message: String) -> String {
    invoke_message
}

#[tauri::command]
pub fn return_string() -> String {
    "hi".into()
}

#[tauri::command]
pub fn return_bytes() -> Response {
    Response::new(vec![1, 2, 3, 255])
}

#[tauri::command]
pub fn login(user: String) -> Result<String, String> {
    if user == "ok" { Ok("logged_in".into()) } else { Err("bad".into()) }
}

#[tauri::command]
pub fn result_unit_err() -> Result<(), String> {
    Err("unit failure".into())
}

#[tauri::command]
pub fn thiserror_str() -> Result<(), StrError> {
    Ok(())
}

#[tauri::command]
pub fn thiserror_tagged() -> Result<(), TaggedError> {
    Ok(())
}

#[tauri::command]
pub async fn async_owned(value: String) -> String {
    value
}

#[tauri::command]
pub async fn async_borrowed(value: &str) -> String {
    value.into()
}

#[tauri::command]
pub fn channel_bytes(on_event: Channel<Vec<u8>>) {
    let _ = on_event.send(vec![1, 2, 3]);
}

#[tauri::command]
pub fn channel_slice(on_event: Channel<&[u8]>) {
    let _ = on_event.send(&[4, 5]);
}

#[tauri::command]
pub fn cmd_with_window(window: WebviewWindow, plain: Window, view: Webview) -> String {
    let _ = (plain, view);
    let _ = window.menu();
    window.listen("win-evt", |_| {});
    window.once("win-once", |_| {});
    window.emit("win-emit", "ok");
    window.label().into()
}

#[tauri::command]
pub fn cmd_with_lookup_window(app: AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        w.listen("lookup-evt", |_| {});
        let _ = w.menu();
    }
}

#[tauri::command]
pub fn cmd_with_app_handle(app: AppHandle) -> bool {
    let _ = app.app_handle();
    let _ = app.path().resolve("lang/de.json", tauri::path::BaseDirectory::Resource);
    let _ = app.state::<MyState>();
    let _ = app.state::<std::sync::Mutex<AppState>>();
    let _ = app.state::<tokio::sync::Mutex<AsyncState>>();
    let _ = app.state::<UnknownState>();
    let _ = app.tray_by_id("main");
    app.menu().is_some()
}

#[tauri::command]
pub fn cmd_with_state(state: State<'_, MyState>) -> String {
    state.0.clone()
}

#[tauri::command]
pub fn raw_request(request: Request<'_>) -> Result<Response, String> {
    let _ = request;
    Ok(Response::new(vec![]))
}

#[tauri::command]
pub fn combined_custom_resp(window: WebviewWindow, _db: State<'_, Database>) -> CustomResponse {
    CustomResponse { message: window.label().into(), other_val: 84 }
}

#[tauri::command]
pub fn emit_download(app: AppHandle) {
    let _ = app.emit("download", DownloadStarted { url: "https://example.test", download_id: 1 });
}

#[tauri::command]
pub fn emit_to_window(app: AppHandle) {
    let _ = app.emit_to(EventTarget::webview_window("main"), "login", "ok");
}

#[tauri::command]
pub fn emit_filter_window(app: AppHandle) {
    let _ = app.emit_filter("file", "/tmp/demo.txt", |t| matches!(t, EventTarget::WebviewWindow { .. }));
}

#[tauri::command]
pub fn listen_and_once(app: AppHandle) {
    let _ = app.listen("evt", |_| {});
    let _ = app.once("once-evt", |_| {});
}

#[tauri::command]
pub fn channel_tagged_enum(on_event: Channel<DownloadEvent>) {
    let _ = on_event.send(DownloadEvent::Finished);
}

#[tauri::command]
pub fn mutex_state_cmd(state: State<'_, Mutex<AppState>>) -> Vec<u32> {
    let mut g = state.lock().unwrap();
    g.counter += 1;
    vec![g.counter]
}

#[tauri::command]
pub async fn async_mutex_cmd(state: State<'_, tokio::sync::Mutex<AsyncState>>) -> Vec<u32> {
    let mut g = state.lock().await;
    g.count += 1;
    vec![g.count]
}

#[tauri::command]
pub async fn rust_sidecar_output(app: AppHandle) -> String {
    let out = app.shell().sidecar("my-sidecar").unwrap().output().await.unwrap();
    String::from_utf8_lossy(&out.stdout).into()
}

pub fn run() {
    tauri::Builder::default()
        .manage(MyState("some state value".into()))
        .manage(tokio::sync::Mutex::new(AsyncState { count: 0 }))
        .on_window_event(|_window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
            }
        })
        .setup(|app| {
            app.manage(AppData { welcome_message: "Welcome to Tauri!" });
            let recent = SubmenuBuilder::new(app, "Recent").text("recent.a", "Item A").build()?;
            let edit = SubmenuBuilder::new(app, "Edit")
                .close_window()
                .select_all()
                .hide_others()
                .show_all()
                .item(&recent)
                .build()?;
            let menu = MenuBuilder::new(app).item(&edit).build()?;
            app.set_menu(menu)?;
            let _tray = TrayIconBuilder::with_id("main").build(app)?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            basic_cmd,
            commands::mod_cmd,
            camel_arg,
            snake_arg,
            return_string,
            return_bytes,
            login,
            result_unit_err,
            thiserror_str,
            thiserror_tagged,
            async_owned,
            async_borrowed,
            channel_bytes,
            channel_slice,
            cmd_with_window,
            cmd_with_lookup_window,
            cmd_with_app_handle,
            cmd_with_state,
            raw_request,
            combined_custom_resp,
            emit_download,
            emit_to_window,
            emit_filter_window,
            listen_and_once,
            channel_tagged_enum,
            mutex_state_cmd,
            async_mutex_cmd,
            rust_sidecar_output,
        ])
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
`)

	outDir := filepath.Join(proj, "gouri-backend")
	report, err := Run(Options{
		SourcePath:       proj,
		OutputDir:        outDir,
		PackageName:      "main",
		GouriRepoReplace: repoRoot,
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}

	backendBytes, err := os.ReadFile(filepath.Join(outDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	backend := string(backendBytes)

	mainBytes, err := os.ReadFile(filepath.Join(outDir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	mainSrc := string(mainBytes)

	// 1. Targeted hints appear in matching stubs and NOT in BasicCmd.
	basicBody := extractFuncBody(t, backend, "BasicCmd")
	for _, unexpected := range []string{"EventsFor", "EmitTo", "EmitFilter", "PathFor", "ShellFor", "TrayByID", "GetAppMenu", "GetWindowMenu", "TryState", "tauricmd.Bytes"} {
		if strings.Contains(basicBody, unexpected) {
			t.Errorf("BasicCmd stub should not contain %q:\n%s", unexpected, basicBody)
		}
	}

	// Verify state::<T>() prints the real migrated Go types (never TryState[any]).
	if strings.Contains(backend, "TryState[any]") {
		t.Fatalf("backend_migrated.go must never print TryState[any]:\n%s", backend)
	}
	appHandleBody := extractFuncBody(t, backend, "CmdWithAppHandle")
	for _, want := range []string{
		"st, ok := gourirt.TryState[ManagedMyState](b.app)",
		"st, ok := gourirt.TryState[tauricmd.Mutex[ManagedAppState]](b.app)",
		"st, ok := gourirt.TryState[tauricmd.AsyncMutex[ManagedAsyncState]](b.app)",
		"st, ok := gourirt.TryState[T](b.app) // replace T with the registered Go type for UnknownState",
		"m, ok := gourirt.GetAppMenu(b.app)",
	} {
		if !strings.Contains(appHandleBody, want) {
			t.Errorf("CmdWithAppHandle missing %q:\n%s", want, appHandleBody)
		}
	}

	if !strings.Contains(appHandleBody, "ManagedMyState") {
		t.Logf("CmdWithState:\n%s\nAsyncMutexCmd:\n%s\nMutexStateCmd:\n%s",
			extractFuncBody(t, backend, "CmdWithState"),
			extractFuncBody(t, backend, "AsyncMutexCmd"),
			extractFuncBody(t, backend, "MutexStateCmd"),
		)
	}
	winBody := extractFuncBody(t, backend, "CmdWithWindow")
	for _, want := range []string{
		"win, err := gourirt.WebviewWindowFromContext(ctx)",
		"ev, err := gourirt.EventsFor(win)",
		"m, ok := gourirt.GetWindowMenu(win)",
		"ev, err := gourirt.EventsFor(b.app)",
	} {
		if !strings.Contains(winBody, want) {
			t.Errorf("CmdWithWindow missing %q:\n%s", want, winBody)
		}
	}
	lookupBody := extractFuncBody(t, backend, "CmdWithLookupWindow")
	for _, want := range []string{
		`win, ok := gourirt.GetWebviewWindow(b.app, "main")`,
		`if !ok { return fmt.Errorf("window not found") }`,
		"ev, err := gourirt.EventsFor(win)",
		"m, ok := gourirt.GetWindowMenu(win)",
	} {
		if !strings.Contains(lookupBody, want) {
			t.Errorf("CmdWithLookupWindow missing %q:\n%s", want, lookupBody)
		}
	}

	// 2. Verify fallback enum comments & warnings against real serde_json output.
	// Verified with `serde_json::to_string`:
	//   DownloadEvent::Started = {"event":"started","data":{"url":"...","downloadId":0,"contentLength":0}}
	//   ErrorKind::Io          = {"io":"..."}
	//   InternallyTaggedNewtype::Wrap = {"kind":"wrap","itemId":0,"label":"..."}
	for _, want := range []string{
		`// serde(tag = "event", content = "data", rename_all = "camelCase", rename_all_fields = "camelCase")`,
		"//\tStarted { url: String, download_id: usize, content_length: usize }",
		`// Example JSON: {"event": "started", "data": {"url": "...", "downloadId": 0, "contentLength": 0}}`,
		`// Custom impl serde::Serialize for StrError:`,
		`// Custom impl serde::Serialize for TaggedError:`,
		"//\tIo(std::io::Error)",
		`// serde(rename_all = "camelCase")`,
		`// Example JSON: {"io": "..."}`,
		`// Example JSON: {"kind": "wrap", "itemId": 0, "label": "..."}`,
		`// Stream raw bytes as a JSON array with ch.Send(tauricmd.Bytes(chunk)).`,
	} {
		if !strings.Contains(backend, want) {
			t.Errorf("backend_migrated.go missing %q", want)
		}
	}
	// Custom Serialize and unknown inner types must NOT emit guessed Example JSON.
	for _, enumName := range []string{"StrError", "TaggedError", "InternallyTaggedUnknown", "ExternalUnknown"} {
		idx := strings.Index(backend, "// "+enumName+" was migrated from Rust enum")
		if idx < 0 {
			t.Errorf("missing enum declaration comment for %s", enumName)
			continue
		}
		declEnd := strings.Index(backend[idx:], "type "+enumName+" = any")
		if declEnd > 0 && strings.Contains(backend[idx:idx+declEnd], "Example JSON:") {
			t.Errorf("enum %s should not emit Example JSON:\n%s", enumName, backend[idx:idx+declEnd])
		}
	}

	allWarnings := strings.Join(report.Warnings, "\n")
	if !strings.Contains(allWarnings, "enum type(s) fell back to any and need review") {
		t.Errorf("warnings missing fallback enum count:\n%s", allWarnings)
	}
	if !strings.Contains(mainSrc, "gourirt.TrayIconOptions") && !strings.Contains(allWarnings, "gourirt.TrayIconOptions") {
		t.Errorf("neither main.go nor warnings mention gourirt.TrayIconOptions:\n%s", allWarnings)
	}

	// 3. Verify menu guidance uses PascalCase predefined roles and marks nested submenu omitted.
	menuComment := formatMenuGuidanceComments([]MigratedMenu{
		{
			ID:         "edit",
			Title:      "Edit",
			SourceFile: "src/lib.rs",
			Line:       20,
			Items: []MigratedMenuItem{
				{Kind: "predefined", Predefined: "close_window", Label: "Close Window"},
				{Kind: "predefined", Predefined: "select_all", Label: "Select All"},
				{Kind: "predefined", Predefined: "hide_others", Label: "Hide Others"},
				{Kind: "predefined", Predefined: "show_all", Label: "Show All"},
				{Kind: "separator"},
				{Kind: "submenu", Label: "Recent"},
			},
		},
	})
	for _, wantMenu := range []string{
		`{Role: "CloseWindow", Label: "Close Window"}`,
		`{Role: "SelectAll", Label: "Select All"}`,
		`{Role: "HideOthers", Label: "Hide Others"}`,
		`{Role: "ShowAll", Label: "Show All"}`,
		`nested items omitted`,
	} {
		if !strings.Contains(menuComment, wantMenu) {
			t.Errorf("menu comment missing %q:\n%s", wantMenu, menuComment)
		}
	}

	// 4. Extract EVERY multi-line hint block verbatim (without adding any error handling)
	// and compile + `go vet` the result together with the uncommented menu block.
	hintLabels := map[string]bool{
		"emit": true, "emit_to": true, "emit_filter": true,
		"listen": true, "once": true, "state": true,
		"path().resolve": true, "shell().sidecar": true,
		"tray_by_id": true, "menu": true, "app_handle": true,
	}
	reWinHint := regexp.MustCompile(`^\t// For the desktop (?:Window|WebviewWindow|Webview) \w+ use ([^/\n]+?)(?: //.*)?$`)
	reLockHint := regexp.MustCompile(`^\t// Lock \w+: ([^\n]+)$`)
	reBytesHint := regexp.MustCompile(`^\t// Stream raw bytes as a JSON array with (ch\.Send\(tauricmd\.Bytes\(chunk\)\))\.$`)
	reChannelOpen := regexp.MustCompile(`Open with (b\.openChannel\(ctx, args\.\w+\))\.`)

	reFunc := regexp.MustCompile(`(?ms)(^func \(b \*MigratedBackend\) \w+\([^\n]*\) [^{]*\{\n)(.*?)(\n\})`)
	extractedBlocks := 0
	usesGourirt := false
	usesPlugin := false

	rewritten := reFunc.ReplaceAllStringFunc(backend, func(fn string) string {
		m := reFunc.FindStringSubmatch(fn)
		header, body, footer := m[1], m[2], m[3]
		lines := strings.Split(body, "\n")
		var blocks []string
		for i := 0; i < len(lines); i++ {
			trimmed := strings.TrimPrefix(lines[i], "\t// ")
			if strings.HasPrefix(lines[i], "\t// ") && strings.HasSuffix(trimmed, ":") && hintLabels[strings.TrimSuffix(trimmed, ":")] {
				label := strings.TrimSuffix(trimmed, ":")
				var codeLines []string
				for i+1 < len(lines) && strings.HasPrefix(lines[i+1], "\t// ") {
					next := strings.TrimPrefix(lines[i+1], "\t// ")
					if strings.HasSuffix(next, ":") && hintLabels[strings.TrimSuffix(next, ":")] {
						break
					}
					if strings.HasPrefix(next, "TODO(") || strings.HasPrefix(next, "For the desktop ") || strings.HasPrefix(next, "Lock ") {
						break
					}
					i++
					codeLines = append(codeLines, next)
				}
				// Verify every multi-call hint checks the first error instead of dropping it.
				if label == "emit" || label == "listen" || label == "once" || label == "path().resolve" || label == "shell().sidecar" {
					joined := strings.Join(codeLines, "\n")
					if !strings.Contains(joined, "if err != nil {") {
						t.Errorf("hint %q in %s drops error:\n%s", label, strings.TrimSpace(header), joined)
					}
					if label == "shell().sidecar" && strings.Count(joined, "if err != nil {") < 2 {
						t.Errorf("shell().sidecar hint in %s must check both ShellFor and Sidecar errors:\n%s", strings.TrimSpace(header), joined)
					}
				}
				snippet := strings.Join(codeLines, "\n\t\t")
				usesGourirt = usesGourirt || strings.Contains(snippet, "gourirt.")
				usesPlugin = usesPlugin || strings.Contains(snippet, "tauriplugin.")
				// Only silence unused output identifiers; do NOT add any error handling.
				var block string
				if strings.Contains(snippet, "replace T with") {
					// Unknown state placeholder T is declared locally so the exact line compiles.
					block = "{\n\t\ttype T struct{}\n\t\t" + snippet + "\n\t\t_, _ = st, ok\n\t}"
				} else {
					var unused []string
					for _, v := range []string{"ev", "err", "id", "st", "ok", "p", "resolved", "sh", "sc", "out", "tray", "m", "h", "win"} {
						reVar := regexp.MustCompile(`\b` + v + `\s*(?:,|:=)`)
						if reVar.MatchString(snippet) {
							unused = append(unused, v)
						}
					}
					silence := ""
					if len(unused) > 0 {
						silence = "\n\t\t" + strings.Repeat("_, ", len(unused)-1) + "_ = " + strings.Join(unused, ", ")
					}
					block = "{\n\t\t" + snippet + silence + "\n\t}"
				}
				blocks = append(blocks, block)
				extractedBlocks++
				continue
			}
			if sm := reWinHint.FindStringSubmatch(lines[i]); sm != nil {
				s := strings.TrimSpace(sm[1])
				usesGourirt = usesGourirt || strings.Contains(s, "gourirt.")
				blocks = append(blocks, "{ "+s+"; _, _ = win, err }")
				extractedBlocks++
				continue
			}
			if sm := reLockHint.FindStringSubmatch(lines[i]); sm != nil {
				blocks = append(blocks, "{ "+strings.TrimSpace(sm[1])+" }")
				extractedBlocks++
			}
		}
		if cm := reChannelOpen.FindStringSubmatch(body); cm != nil {
			for _, line := range lines {
				if sm := reBytesHint.FindStringSubmatch(line); sm != nil {
					blocks = append(blocks, "{ var chunk []byte; ch, err := "+cm[1]+"; if err == nil { _ = "+sm[1]+" } }")
					extractedBlocks++
				}
			}
		}
		if len(blocks) == 0 {
			return fn
		}
		preamble := "\tname, label, id, rel := \"\", \"\", \"\", \"\"\n\tvar payload any\n\t_, _, _, _, _ = name, label, id, rel, payload\n"
		return header + preamble + "\t" + strings.Join(blocks, "\n\t") + "\n" + body + footer
	})

	if extractedBlocks < 22 {
		t.Fatalf("extracted %d hint blocks, want >= 22\n%s", extractedBlocks, backend)
	}

	var extraImports []string
	if usesGourirt && !strings.Contains(rewritten, `gourirt "github.com/choism4/gouri/pkg/runtime"`) {
		extraImports = append(extraImports, "\tgourirt \"github.com/choism4/gouri/pkg/runtime\"")
	}
	if usesPlugin && !strings.Contains(rewritten, `"github.com/choism4/gouri/pkg/tauriplugin"`) {
		extraImports = append(extraImports, "\t\"github.com/choism4/gouri/pkg/tauriplugin\"")
	}
	if len(extraImports) > 0 {
		rewritten = strings.Replace(rewritten, "import (\n", "import (\n"+strings.Join(extraImports, "\n")+"\n", 1)
	}
	formattedBackend, err := format.Source([]byte(rewritten))
	if err != nil {
		t.Fatalf("gofmt rewritten backend_migrated.go failed: %v\n%s", err, rewritten)
	}
	if err := os.WriteFile(filepath.Join(outDir, "backend_migrated.go"), formattedBackend, 0o644); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(mainSrc, "\t// opts = append(opts, gourirt.WithAppMenu(") {
		mainSrc = strings.Replace(mainSrc, "\n\tif smokeMode {\n\t\topts = append(opts,", "\n"+menuComment+"\n\tif smokeMode {\n\t\topts = append(opts,", 1)
	}
	mainLines := strings.Split(mainSrc, "\n")
	inMenu := false
	uncommented := 0
	for i, line := range mainLines {
		if strings.HasPrefix(line, "\t// opts = append(opts, gourirt.WithAppMenu(") {
			inMenu = true
		}
		if inMenu {
			mainLines[i] = strings.Replace(line, "\t// ", "\t", 1)
			uncommented++
			if strings.HasPrefix(line, "\t// }))") {
				inMenu = false
			}
		}
	}
	if uncommented == 0 {
		t.Fatalf("did not find commented WithAppMenu block in main.go:\n%s", mainSrc)
	}
	if err := os.WriteFile(filepath.Join(outDir, "main.go"), []byte(strings.Join(mainLines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"vet", "./..."}, {"build", "-o", filepath.Join(t.TempDir(), "app"), "."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = outDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
		}
	}
}

func TestStateHintFindsRegisteredState(t *testing.T) {
	type ManagedMyState struct{ Value string }
	type ManagedAppState struct{ Counter uint32 }
	type ManagedAsyncState struct{ Count uint32 }

	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{
		HostCreatesWindows: true,
	})
	if err != nil {
		t.Fatalf("build headless app: %v", err)
	}
	h := app.Handle()
	if !tauri.Manage(h, ManagedMyState{Value: "ok"}) {
		t.Fatal("Manage ManagedMyState failed")
	}
	if !tauri.Manage(h, tauricmd.Mutex[ManagedAppState]{Value: ManagedAppState{Counter: 7}}) {
		t.Fatal("Manage Mutex[ManagedAppState] failed")
	}
	if !tauri.Manage(h, tauricmd.AsyncMutex[ManagedAsyncState]{Value: ManagedAsyncState{Count: 9}}) {
		t.Fatal("Manage AsyncMutex[ManagedAsyncState] failed")
	}

	st, ok := tauri.TryState[ManagedMyState](h)
	if !ok || st.Inner().Value != "ok" {
		t.Fatalf("TryState[ManagedMyState] = (%+v, %v), want ok=true Value=ok", st, ok)
	}
	stMu, ok := tauri.TryState[tauricmd.Mutex[ManagedAppState]](h)
	if !ok || stMu.Inner().Value.Counter != 7 {
		t.Fatalf("TryState[Mutex[ManagedAppState]] = (%+v, %v), want ok=true Counter=7", stMu, ok)
	}
	stAsync, ok := tauri.TryState[tauricmd.AsyncMutex[ManagedAsyncState]](h)
	if !ok || stAsync.Inner().Value.Count != 9 {
		t.Fatalf("TryState[AsyncMutex[ManagedAsyncState]] = (%+v, %v), want ok=true Count=9", stAsync, ok)
	}
	if _, anyOK := tauri.TryState[any](h); anyOK {
		t.Fatal("TryState[any] unexpectedly returned true")
	}
}

func TestWindowListenHintReceivesWindowOnlyEvent(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{
		HostCreatesWindows: true,
	})
	if err != nil {
		t.Fatalf("build headless app: %v", err)
	}
	h := app.Handle()
	wv, err := tauri.NewWebviewWindowBuilder(h, "main", tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlApp, Value: "index.html"}).Build()
	if err != nil {
		t.Fatalf("build main window: %v", err)
	}

	gotApp := false
	gotWin := false
	if _, err := h.Listen("win-only", func(event.Event) { gotApp = true }); err != nil {
		t.Fatalf("app Listen: %v", err)
	}
	if _, err := wv.Listen("win-only", func(event.Event) { gotWin = true }); err != nil {
		t.Fatalf("window Listen: %v", err)
	}

	target := event.EventTarget{Kind: event.TargetWebviewWindow, Label: "main"}
	if err := h.EmitTo(target, "win-only", "payload"); err != nil {
		t.Fatalf("EmitTo window: %v", err)
	}
	if !gotWin {
		t.Error("window listener did not receive event emitted only to window")
	}
	if gotApp {
		t.Error("app listener should NOT receive event emitted only to window")
	}
}

func TestNonTauriReceiversPrintNoHints(t *testing.T) {
	rust := `
use tauri::{AppHandle, Manager};

pub struct MyState(pub String);

#[tauri::command]
pub fn non_tauri_calls(app: AppHandle) {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let _ = listener.listen();
    let _ = other.emit("x", 1);
    let _ = db.state::<MyState>();
    let _ = widget.menu();
    let _ = self.field.menu();
    let _ = req.once("x", || {});
    let _ = app.version();
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backend, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoWithFallback: %v", err)
	}
	body := extractFuncBody(t, string(backend), "NonTauriCalls")
	for _, unexpected := range []string{"EventsFor", "EmitTo", "EmitFilter", "TryState", "GetAppMenu", "GetWindowMenu", "PathFor", "ShellFor", "TrayByID", "AppHandleFor"} {
		if strings.Contains(body, unexpected) {
			t.Errorf("non-Tauri receiver produced unexpected hint %q:\n%s", unexpected, body)
		}
	}
}

func TestChainedAppHandleReceiver(t *testing.T) {
	rust := `
use tauri::{Listener, WebviewWindow};

#[tauri::command]
pub fn chained_app_handle(window: WebviewWindow) {
    let _ = window.app_handle().listen("a", |_| {});
    let _ = window.app_handle()
        .listen("b", |_| {});
    let _ = window.app_handle().once("c", |_| {});
    let _ = window.app_handle().menu();
}

#[tauri::command]
pub fn chained_non_tauri(window: WebviewWindow) {
    let _ = window.label();
    let _ = other.app_handle().listen("x", |_| {});
    let _ = other.app_handle().once("y", |_| {});
    let _ = other.app_handle().menu();
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backend, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoWithFallback: %v", err)
	}
	src := string(backend)

	appBody := extractFuncBody(t, src, "ChainedAppHandle")
	for _, want := range []string{
		"ev, err := gourirt.EventsFor(b.app)",
		"ev.Listen(",
		"ev.Once(",
		"m, ok := gourirt.GetAppMenu(b.app)",
	} {
		if !strings.Contains(appBody, want) {
			t.Errorf("ChainedAppHandle missing %q:\n%s", want, appBody)
		}
	}
	for _, forbidden := range []string{"EventsFor(win)", "GetWindowMenu(win)"} {
		if strings.Contains(appBody, forbidden) {
			t.Errorf("ChainedAppHandle must not contain %q:\n%s", forbidden, appBody)
		}
	}

	otherBody := extractFuncBody(t, src, "ChainedNonTauri")
	for _, unexpected := range []string{"EventsFor", "GetAppMenu", "GetWindowMenu"} {
		if strings.Contains(otherBody, unexpected) {
			t.Errorf("ChainedNonTauri produced unexpected hint %q:\n%s", unexpected, otherBody)
		}
	}
}

func TestManualWindowEventAndTrayWarnings(t *testing.T) {
	proj := t.TempDir()
	srcTauri := filepath.Join(proj, "src-tauri")
	for _, dir := range []string{filepath.Join(srcTauri, "src"), filepath.Join(proj, "dist")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proj, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("dist/index.html", "<!doctype html><html><body>ok</body></html>")
	write("src-tauri/Cargo.toml", "[package]\nname = \"win-ev\"\nversion = \"0.1.0\"\nedition = \"2021\"\n[dependencies]\ntauri = { version = \"2\", features = [\"tray-icon\"] }\n")
	write("src-tauri/tauri.conf.json", `{"productName":"win-ev","version":"0.1.0","identifier":"org.example.winev","build":{"frontendDist":"../dist"},"app":{"windows":[{"label":"main"}]}}`)
	write("src-tauri/src/lib.rs", `use tauri::tray::TrayIconBuilder;
pub fn run() {
    tauri::Builder::default()
        .on_window_event(|_, event| { custom_handler(event); })
        .setup(|app| {
            custom_tray(app, TrayIconBuilder::with_id("main"));
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}
`)
	report, err := Run(Options{
		SourcePath:  proj,
		OutputDir:   filepath.Join(proj, "gouri-backend"),
		PackageName: "main",
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}
	warnings := strings.Join(report.Warnings, "\n")
	for _, want := range []string{"gourirt.WindowEventCloseRequested", "PreventClose()", "gourirt.TrayIconOptions"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings missing %q:\n%s", want, warnings)
		}
	}
}

func extractFuncBody(t *testing.T, src, methodName string) string {
	t.Helper()
	idx := strings.Index(src, "func (b *MigratedBackend) "+methodName+"(")
	if idx < 0 {
		t.Fatalf("method %s not found in generated source", methodName)
	}
	end := strings.Index(src[idx:], "\n}\n")
	if end < 0 {
		t.Fatalf("end of method %s not found", methodName)
	}
	return src[idx : idx+end]
}
