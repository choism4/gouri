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
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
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
		// Verify via the real menu guidance comment output as well.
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
	// Covers all 37 official patterns plus custom impl Serialize, fallback enums,
	// window events, tray builder, and menus with predefined snake_case roles + nested submenu.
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
    window.label().into()
}

#[tauri::command]
pub fn cmd_with_app_handle(app: AppHandle) -> bool {
    let _ = app.app_handle();
    let _ = app.path().resolve("lang/de.json", tauri::path::BaseDirectory::Resource);
    let _ = app.state::<MyState>();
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

	// 1. Verify targeted hints appear in the matching stubs and NOT in BasicCmd.
	basicIdx := strings.Index(backend, "func (b *MigratedBackend) BasicCmd(")
	if basicIdx < 0 {
		t.Fatalf("BasicCmd stub missing:\n%s", backend)
	}
	basicEnd := strings.Index(backend[basicIdx:], "\n}\n")
	basicBody := backend[basicIdx : basicIdx+basicEnd]
	for _, unexpected := range []string{"EventsFor", "EmitTo", "EmitFilter", "PathFor", "ShellFor", "TrayByID", "GetAppMenu", "TryState", "tauricmd.Bytes"} {
		if strings.Contains(basicBody, unexpected) {
			t.Errorf("BasicCmd stub should not contain %q:\n%s", unexpected, basicBody)
		}
	}

	// 2. Verify fallback enum comments & warnings (no silent `any`).
	for _, want := range []string{
		`// serde(tag = "event", content = "data", rename_all = "camelCase", rename_all_fields = "camelCase")`,
		"//\tStarted { url: String, download_id: usize, content_length: usize }",
		`// Example JSON: {"event": "started", "data": {"url": "...", "downloadId": 0, "contentLength": 0}}`,
		`// Custom impl serde::Serialize for StrError:`,
		`// Custom impl serde::Serialize for TaggedError:`,
		"//\tIo(std::io::Error)",
		`// serde(rename_all = "camelCase")`,
		`// Example JSON: {"io": "..."}`,
		`// Stream raw bytes as a JSON array with ch.Send(tauricmd.Bytes(chunk)).`,
	} {
		if !strings.Contains(backend, want) {
			t.Errorf("backend_migrated.go missing %q", want)
		}
	}
	// Custom impl Serialize must not emit a guessed Example JSON line.
	for _, enumName := range []string{"StrError", "TaggedError"} {
		idx := strings.Index(backend, "// Custom impl serde::Serialize for "+enumName)
		if idx < 0 {
			continue
		}
		declEnd := strings.Index(backend[idx:], "type "+enumName+" = any")
		if declEnd > 0 && strings.Contains(backend[idx:idx+declEnd], "Example JSON:") {
			t.Errorf("custom Serialize enum %s should not emit Example JSON:\n%s", enumName, backend[idx:idx+declEnd])
		}
	}

	allWarnings := strings.Join(report.Warnings, "\n")
	if !strings.Contains(allWarnings, "enum type(s) fell back to any and need review") {
		t.Errorf("warnings missing fallback enum count:\n%s", allWarnings)
	}
	if !strings.Contains(mainSrc, "gourirt.TrayIconOptions") && !strings.Contains(allWarnings, "gourirt.TrayIconOptions") {
		t.Errorf("neither main.go nor warnings mention gourirt.TrayIconOptions:\n%s", allWarnings)
	}
	if !strings.Contains(mainSrc, "gourirt.WithOnWindowEvent(") {
		for _, wantWarn := range []string{"gourirt.WindowEventCloseRequested", "PreventClose()"} {
			if !strings.Contains(allWarnings, wantWarn) {
				t.Errorf("warnings missing %q:\n%s", wantWarn, allWarnings)
			}
		}
	}

	// 3. Verify menu guidance uses PascalCase predefined roles and marks nested submenu omitted,
	// and compile/vet the uncommented comment literal as Go.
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

	// 4. Extract EVERY Go snippet printed by hints, substitute them into the stub bodies,
	// uncomment the generated menu block in main.go, and run `go vet ./...` + `go build .`.
	reBodyHint := regexp.MustCompile(`(?m)^\t// (?:emit|emit_to|emit_filter|listen|once|state|path\(\)\.resolve|shell\(\)\.sidecar|tray_by_id|menu|app_handle): ([^/\n]+?)(?: //.*)?$`)
	reWinHint := regexp.MustCompile(`(?m)^\t// For the desktop (?:Window|WebviewWindow|Webview) \w+ use ([^/\n]+?)(?: //.*)?$`)
	reLockHint := regexp.MustCompile(`(?m)^\t// Lock \w+: ([^\n]+)$`)
	reBytesHint := regexp.MustCompile(`(?m)^\t// Stream raw bytes as a JSON array with (ch\.Send\(tauricmd\.Bytes\(chunk\)\))\.$`)
	reChannelOpen := regexp.MustCompile(`Open with (b\.openChannel\(ctx, args\.\w+\))\.`)

	reFunc := regexp.MustCompile(`(?ms)(^func \(b \*MigratedBackend\) \w+\([^\n]*\) [^{]*\{\n)(.*?)(\n\})`)
	extractedCount := 0
	usesGourirt := false
	usesPlugin := false

	rewritten := reFunc.ReplaceAllStringFunc(backend, func(fn string) string {
		m := reFunc.FindStringSubmatch(fn)
		header, body, footer := m[1], m[2], m[3]
		var stmts []string
		for _, sm := range reBodyHint.FindAllStringSubmatch(body, -1) {
			s := strings.TrimSpace(sm[1])
			usesGourirt = usesGourirt || strings.Contains(s, "gourirt.")
			usesPlugin = usesPlugin || strings.Contains(s, "tauriplugin.")
			stmts = append(stmts, "{ "+s+"; _ = err }")
			// Silence unused locals inside the isolated block.
			last := stmts[len(stmts)-1]
			switch {
			case strings.Contains(last, "id, err :="):
				stmts[len(stmts)-1] = "{ " + s + "; _, _ = id, err }"
			case strings.Contains(last, "st, ok :="):
				stmts[len(stmts)-1] = "{ " + s + "; _, _ = st, ok }"
			case strings.Contains(last, "tray, ok :="):
				stmts[len(stmts)-1] = "{ " + s + "; _, _ = tray, ok }"
			case strings.Contains(last, "m, ok :="):
				stmts[len(stmts)-1] = "{ " + s + "; _, _ = m, ok }"
			case strings.Contains(last, "resolved, err :="):
				stmts[len(stmts)-1] = "{ " + s + "; _, _ = resolved, err }"
			case strings.Contains(last, "out, err :="):
				stmts[len(stmts)-1] = "{ " + s + "; _, _ = out, err }"
			case strings.Contains(last, "h, err :="):
				stmts[len(stmts)-1] = "{ " + s + "; _, _ = h, err }"
			}
			extractedCount++
		}
		for _, sm := range reWinHint.FindAllStringSubmatch(body, -1) {
			s := strings.TrimSpace(sm[1])
			usesGourirt = usesGourirt || strings.Contains(s, "gourirt.")
			stmts = append(stmts, "{ "+s+"; _, _ = win, err }")
			extractedCount++
		}
		for _, sm := range reLockHint.FindAllStringSubmatch(body, -1) {
			s := strings.TrimSpace(sm[1])
			stmts = append(stmts, "{ "+s+" }")
			extractedCount++
		}
		if cm := reChannelOpen.FindStringSubmatch(body); cm != nil {
			for _, sm := range reBytesHint.FindAllStringSubmatch(body, -1) {
				stmts = append(stmts, "{ var chunk []byte; ch, err := "+cm[1]+"; if err == nil { _ = "+sm[1]+" } }")
				extractedCount++
			}
		}
		if len(stmts) == 0 {
			return fn
		}
		preamble := "\tname, label, id, rel := \"\", \"\", \"\", \"\"\n\tvar payload any\n\t_, _, _, _, _ = name, label, id, rel, payload\n"
		return header + preamble + "\t" + strings.Join(stmts, "\n\t") + "\n" + body + footer
	})

	// Expect all 11 body-call hints + 3 window/webview hints + 2 lock hints + 2 channel bytes hints = 18.
	if extractedCount < 18 {
		t.Fatalf("extracted %d hint statements, want >= 18\n%s", extractedCount, backend)
	}

	// Add imports required by the extracted hints.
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

	// Uncomment the generated menu guidance comment block (or splice menuComment when setup translated the menu directly).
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
