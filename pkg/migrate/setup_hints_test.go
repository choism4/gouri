package migrate

import (
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func extractSetupHintLines(t *testing.T, mainGo string) []string {
	t.Helper()
	const marker = "\t// Setup hints from "
	idx := strings.Index(mainGo, marker)
	if idx < 0 {
		t.Fatalf("main.go missing setup hints block:\n%s", mainGo)
	}
	var out []string
	lines := strings.Split(mainGo[idx:], "\n")[1:]
	for _, line := range lines {
		if !strings.HasPrefix(line, "\t//") {
			break
		}
		trimmed := strings.TrimPrefix(line, "\t//")
		trimmed = strings.TrimPrefix(trimmed, " ")
		if trimmed == "" {
			continue
		}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		t.Fatalf("setup hints block was empty:\n%s", mainGo[idx:])
	}
	return out
}

func migrateTempProject(t *testing.T, repoRoot, libRS string) (string, Report, string) {
	t.Helper()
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
	write("src-tauri/Cargo.toml", `[package]
name = "setup-hints-demo"
version = "0.1.0"
edition = "2021"
[dependencies]
tauri = "2"
serde = { version = "1", features = ["derive"] }
`)
	write("src-tauri/tauri.conf.json", `{"productName":"setup-hints-demo","version":"0.1.0","identifier":"org.example.setuphints","build":{"frontendDist":"../dist"},"app":{"windows":[{"label":"main","title":"Demo"}]}}`)
	write("src-tauri/src/lib.rs", libRS)
	outDir := filepath.Join(proj, "gouri-backend")
	rep, err := Run(Options{
		SourcePath:       proj,
		OutputDir:        outDir,
		PackageName:      "main",
		GouriRepoReplace: repoRoot,
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}
	mainBytes, err := os.ReadFile(filepath.Join(outDir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	return outDir, rep, string(mainBytes)
}

func vetAndBuildWithSetupHints(t *testing.T, outDir, mainGo string) {
	t.Helper()
	var optCodeLines []string
	for _, line := range strings.Split(mainGo, "\n") {
		if strings.HasPrefix(line, "\t// var st") || strings.HasPrefix(line, "\t// opts = append(opts, gourirt.WithState(") {
			optCodeLines = append(optCodeLines, strings.Replace(line, "\t// ", "\t", 1))
		}
	}
	var codeLines []string
	if strings.Contains(mainGo, "// Setup hints from ") {
		hintLines := extractSetupHintLines(t, mainGo)
		needsPayload := false
		for _, l := range hintLines {
			if strings.HasSuffix(l, ":") && !strings.Contains(l, ":=") {
				continue
			}
			if strings.HasPrefix(l, "No hint for:") || strings.HasPrefix(l, "manage:") || strings.HasPrefix(l, "note:") || strings.HasPrefix(l, "port ") || strings.HasPrefix(l, "register ") {
				continue
			}
			if strings.Contains(l, "payload") {
				needsPayload = true
			}
			codeLines = append(codeLines, "\t\t"+l)
		}
		if needsPayload {
			codeLines = append([]string{"\t\tvar payload any\n\t\t_ = payload"}, codeLines...)
		}
	}
	if len(codeLines) == 0 && len(optCodeLines) == 0 {
		t.Fatalf("no executable Go hint lines found in main.go:\n%s", mainGo)
	}
	var injected strings.Builder
	if len(optCodeLines) > 0 {
		injected.WriteString(strings.Join(optCodeLines, "\n") + "\n")
	}
	if len(codeLines) > 0 {
		injected.WriteString("\topts = append(opts, gourirt.WithSetup(func(app core.App) error {\n")
		injected.WriteString(strings.Join(codeLines, "\n") + "\n\t\treturn nil\n\t}))\n")
	}
	target := "\n\tapp, err := gourirt.NewApp(opts...)"
	if !strings.Contains(mainGo, target) {
		t.Fatalf("main.go missing %q anchor", target)
	}
	rewritten := strings.Replace(mainGo, target, "\n"+injected.String()+target, 1)
	formatted, err := format.Source([]byte(rewritten))
	if err != nil {
		t.Fatalf("gofmt rewritten main.go failed: %v\n%s", err, rewritten)
	}
	if err := os.WriteFile(filepath.Join(outDir, "main.go"), formatted, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"vet", "./..."}, {"build", "."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = outDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s failed: %v\n%s\n--- main.go ---\n%s", strings.Join(args, " "), err, string(out), string(formatted))
		}
	}
}

func TestSetupHintsAllFiveClosuresAndNamedFnCompileAndVet(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		libRS     string
		wantSub   []string
		forbidSub []string
	}{
		{
			name: "manage_default",
			libRS: `use tauri::{Manager, State};
#[derive(Default)]
pub struct AppState { pub count: u32 }
#[tauri::command]
pub fn get_count(state: State<'_, AppState>) -> u32 { state.count }
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            app.manage(AppState::default());
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![get_count])
        .run(tauri::generate_context!())
        .expect("error");
}`,
			wantSub:   []string{"opts = append(opts, gourirt.WithState(", "ManagedAppState"},
			forbidSub: []string{"gourirt.WithSetup("},
		},
		{
			name: "window_ops_with_path",
			libRS: `use tauri::Manager;
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let dir = app.path().app_data_dir()?;
            std::fs::create_dir_all(&dir)?;
            if let Some(win) = app.get_webview_window("main") {
                win.show()?;
                win.set_title("Ready")?;
                win.eval("window.__READY = true;")?;
            }
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`,
			wantSub: []string{
				"gourirt.PathFor(app)", "p.AppDataDir()", "os.MkdirAll(dir, 0o755)",
				`gourirt.GetWebviewWindow(app, "main")`, "win.Show()", `win.SetTitle("Ready")`, `win.Eval("window.__READY = true;")`,
				"if !ok", "if err != nil",
			},
			forbidSub: []string{"gourirt.WithSetup("},
		},
		{
			name: "listen_and_once",
			libRS: `use tauri::Listener;
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            app.listen("sync", |event| {
                let _p = event.payload();
            });
            app.once("ready", |event| {
                let _p = event.payload();
            });
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`,
			wantSub: []string{
				"gourirt.EventsFor(app)",
				`ev.Listen("sync", func(e gourirt.Event)`,
				`ev.Once("ready", func(e gourirt.Event)`,
				"if err != nil",
				"_ = id",
			},
			forbidSub: []string{"gourirt.WithSetup("},
		},
		{
			name: "path_app_data_dir",
			libRS: `use tauri::Manager;
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let dir = app.path().app_data_dir()?;
            std::fs::create_dir_all(&dir)?;
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`,
			wantSub: []string{
				"gourirt.PathFor(app)",
				"p.AppDataDir()",
				"os.MkdirAll(dir, 0o755)",
				"if err != nil",
			},
			forbidSub: []string{"gourirt.WithSetup("},
		},
		{
			name: "thread_spawn_emit",
			libRS: `use tauri::{Emitter, Manager};
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let handle = app.handle().clone();
            std::thread::spawn(move || {
                let _ = handle.emit("tick", 1);
            });
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`,
			wantSub: []string{
				"go func() {",
				"gourirt.EventsFor(app)",
				`ev.Emit("tick", 1)`,
				"logger.Error(",
			},
			forbidSub: []string{"gourirt.WithSetup("},
		},
		{
			name: "async_runtime_spawn_emit",
			libRS: `use tauri::{Emitter, Manager};
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let handle = app.handle().clone();
            tauri::async_runtime::spawn(async move {
                let _ = handle.emit("tick", 1);
            });
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`,
			wantSub: []string{
				"go func() {",
				"gourirt.EventsFor(app)",
				`ev.Emit("tick", 1)`,
				"logger.Error(",
			},
			forbidSub: []string{"gourirt.WithSetup("},
		},
		{
			name: "named_setup_fn",
			libRS: `use tauri::{Emitter, Manager};
fn init(app: &mut tauri::App) -> Result<(), Box<dyn std::error::Error>> {
    let dir = app.path().app_data_dir()?;
    std::fs::create_dir_all(&dir)?;
    let handle = app.handle().clone();
    std::thread::spawn(move || {
        let _ = handle.emit("started", dir);
    });
    Ok(())
}
pub fn run() {
    tauri::Builder::default()
        .setup(init)
        .run(tauri::generate_context!())
        .expect("error");
}`,
			wantSub: []string{
				"gourirt.PathFor(app)",
				"p.AppDataDir()",
				"os.MkdirAll(dir, 0o755)",
				"go func() {",
				`ev.Emit("started", payload)`,
				"// Rust: dir",
				"logger.Error(",
			},
			forbidSub: []string{"gourirt.WithSetup("},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outDir, _, mainGo := migrateTempProject(t, repoRoot, tc.libRS)
			for _, w := range tc.wantSub {
				if !strings.Contains(mainGo, w) {
					t.Errorf("main.go missing %q:\n%s", w, mainGo)
				}
			}
			for _, f := range tc.forbidSub {
				if strings.Contains(mainGo, f) {
					t.Errorf("main.go must not contain %q:\n%s", f, mainGo)
				}
			}
			vetAndBuildWithSetupHints(t, outDir, mainGo)
		})
	}
}

func TestSetupHintsReceiversAndNonTauriFiltering(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	// Non-Tauri calls must print zero hints.
	_, _, mainNonTauri := migrateTempProject(t, repoRoot, `
struct Bus;
impl Bus {
    fn listen(&self, _name: &str, _f: impl Fn()) {}
    fn emit(&self, _name: &str, _v: i32) {}
}
pub fn run() {
    tauri::Builder::default()
        .setup(|_app| {
            let bus = Bus;
            bus.listen("local", || {});
            bus.emit("local", 1);
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`)
	if strings.Contains(mainNonTauri, "// Setup hints from ") {
		t.Errorf("non-Tauri setup calls must not print setup hints:\n%s", mainNonTauri)
	}

	// Chained app.handle().listen(...) targets app; window.listen(...) targets WebviewWindow.
	outDir, _, mainRecv := migrateTempProject(t, repoRoot, `use tauri::{Listener, Manager};
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let _ = app.path().app_data_dir()?;
            app.handle().listen("global", |e| { let _ = e.payload(); });
            if let Some(win) = app.get_webview_window("main") {
                win.listen("local", |e| { let _ = e.payload(); });
            }
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`)
	if !regexp.MustCompile(`gourirt\.EventsFor\(app\)`).MatchString(mainRecv) {
		t.Errorf("app.handle().listen must hint EventsFor(app):\n%s", mainRecv)
	}
	if !regexp.MustCompile(`gourirt\.EventsFor\(win\)`).MatchString(mainRecv) {
		t.Errorf("win.listen must hint EventsFor(win):\n%s", mainRecv)
	}
	vetAndBuildWithSetupHints(t, outDir, mainRecv)
}

func TestSetupHintsRealisticOrderedClosure(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	libRS := `use tauri::{Emitter, Listener, Manager, State};
use tauri::path::BaseDirectory;

#[derive(Default)]
pub struct AppState { pub count: u32 }

#[tauri::command]
pub fn get_count(state: State<'_, AppState>) -> u32 { state.count }

pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            app.manage(AppState::default());
            app.listen("progress", |event| {
                let _p = event.payload();
            });
            let res = app.path().resolve("data/words.json", BaseDirectory::Resource)?;
            let win = app.get_webview_window("main").unwrap();
            win.listen("one", |_| {});
            win.listen("two", |_| {});
            let version = "1.0.0";
            win.set_title(&format!("Demo {}", version))?;
            win.eval(&format!("window.V = '{}'", version))?;
            app.emit("progress", res.display().to_string())?;
            let _st = app.state::<AppState>();
            app.emit_to("main", "hello", 1)?;
            let _ = app.package_info();
            let h = app.handle().clone();
            std::thread::spawn(move || {
                let _ = h.emit("started", ());
                std::thread::sleep(std::time::Duration::from_secs(1));
                let _ = h.emit("finished", version);
                let _ = h.package_info();
            });
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![get_count])
        .run(tauri::generate_context!())
        .expect("error");
}`
	outDir, rep, mainGo := migrateTempProject(t, repoRoot, libRS)

	// Point 8: setup warning notes that main.go shows the Go calls.
	allWarnings := strings.Join(rep.Warnings, "\n")
	if !strings.Contains(allWarnings, "port the Rust setup callback") || !strings.Contains(allWarnings, "main.go shows the Go calls") {
		t.Errorf("expected setup warning mentioning 'main.go shows the Go calls', got:\n%s", allWarnings)
	}

	// Point 7: WithState appears in the opts section (before NewApp), not Manage inside setup.
	optsIdx := strings.Index(mainGo, "opts = append(opts, gourirt.WithState(")
	newAppIdx := strings.Index(mainGo, "app, err := gourirt.NewApp(opts...)")
	if optsIdx < 0 || newAppIdx < 0 || optsIdx > newAppIdx {
		t.Fatalf("expected commented WithState line in opts section before NewApp:\n%s", mainGo)
	}

	// Point 1: no "" or nil standing in for non-literal expressions; () becomes nil; Rust expr shown.
	hintLines := extractSetupHintLines(t, mainGo)
	joined := strings.Join(hintLines, "\n")
	for _, want := range []string{
		`p.Resolve("data/words.json", gourirt.BaseDirectoryResource)`,
		`win.SetTitle(title)`,
		`// Rust: &format!("Demo {}", version)`,
		`win.Eval(script)`,
		`// Rust: &format!("window.V = '{}'", version)`,
		`ev.Emit("progress", payload)`,
		`// Rust: res.display().to_string()`,
		`gourirt.TryState[ManagedAppState](app)`,
		`gourirt.EmitTo(app, "main", "hello", 1)`,
		`ev.Emit("started", nil)`,
		`std::thread::sleep(std::time::Duration::from_secs(1))`,
		`ev.Emit("finished", payload)`,
		`// Rust: version`,
		`No hint for: `,
		`app.package_info()`,
		`h.package_info()`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("setup hints missing %q:\n%s", want, joined)
		}
	}
	for _, bad := range []string{
		`SetTitle("")`,
		`Eval("")`,
		`Emit("progress", nil)`,
		`Emit("finished", nil)`,
	} {
		if strings.Contains(joined, bad) {
			t.Errorf("setup hints must not replace non-literal expression with %q:\n%s", bad, joined)
		}
	}

	// Point 2: source order preserved (listen("progress") before resolve before win.listen before emit("progress") before state before emit_to before spawn).
	order := []string{
		`ev.Listen("progress"`,
		`p.Resolve("data/words.json"`,
		`winEv.Listen("one"`,
		`winEv.Listen("two"`,
		`win.SetTitle(title)`,
		`win.Eval(script)`,
		`ev.Emit("progress"`,
		`gourirt.TryState[ManagedAppState](app)`,
		`gourirt.EmitTo(app, "main", "hello", 1)`,
		`go func() {`,
		`ev.Emit("started", nil)`,
		`std::thread::sleep`,
		`ev.Emit("finished", payload)`,
	}
	prev := -1
	for _, tok := range order {
		idx := strings.Index(joined, tok)
		if idx < 0 {
			t.Fatalf("missing ordered token %q:\n%s", tok, joined)
		}
		if idx < prev {
			t.Errorf("out of source order: %q appeared before previous item:\n%s", tok, joined)
		}
		prev = idx
	}

	// Point 3: ONE goroutine for the single spawn block.
	if got := strings.Count(joined, "go func() {"); got != 1 {
		t.Errorf("expected exactly 1 goroutine for single spawn, got %d:\n%s", got, joined)
	}

	// Point 4: EventsFor(win) printed at most once for the two listens on the same window.
	if got := strings.Count(joined, "gourirt.EventsFor(win)"); got != 1 {
		t.Errorf("expected gourirt.EventsFor(win) once, got %d:\n%s", got, joined)
	}

	// Verbatim compile + vet + build with WithState and placeholders declared (like #424 command hint test).
	var optLines []string
	for _, line := range strings.Split(mainGo, "\n") {
		if strings.HasPrefix(line, "\t// var st") || strings.HasPrefix(line, "\t// opts = append(opts, gourirt.WithState(") {
			optLines = append(optLines, strings.Replace(line, "\t// ", "\t", 1))
		}
	}
	var codeLines []string
	codeLines = append(codeLines, "\t\tvar title, script string\n\t\tvar payload any\n\t\t_, _, _ = title, script, payload")
	for _, l := range hintLines {
		if strings.HasPrefix(l, "No hint for:") || strings.HasPrefix(l, "manage:") || strings.HasPrefix(l, "port ") || strings.HasPrefix(l, "register ") || (strings.HasSuffix(l, ":") && !strings.Contains(l, ":=")) {
			continue
		}
		codeLines = append(codeLines, "\t\t"+l)
	}
	setupBlock := strings.Join(optLines, "\n") + "\n\topts = append(opts, gourirt.WithSetup(func(app core.App) error {\n" +
		strings.Join(codeLines, "\n") + "\n\t\treturn nil\n\t}))\n"
	target := "\n\tapp, err := gourirt.NewApp(opts...)"
	rewritten := strings.Replace(mainGo, target, "\n"+setupBlock+target, 1)
	formatted, err := format.Source([]byte(rewritten))
	if err != nil {
		t.Fatalf("gofmt rewritten main.go failed: %v\n%s", err, rewritten)
	}
	if err := os.WriteFile(filepath.Join(outDir, "main.go"), formatted, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"vet", "./..."}, {"build", "."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = outDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s failed: %v\n%s\n--- main.go ---\n%s", strings.Join(args, " "), err, string(out), string(formatted))
		}
	}
}

func TestSetupHintsCallbacksStayInCallback(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	libRS := `use tauri::{Emitter, Listener, Manager};
use tauri::menu::MenuBuilder;
use tauri::tray::TrayIconBuilder;

pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let menu = MenuBuilder::new(app).build()?;
            let h = app.handle().clone();
            app.listen("ask", move |_| { h.emit("answer", 1).unwrap(); });
            TrayIconBuilder::new().menu(&menu).on_menu_event(move |app, event| match event.id().as_ref() {
                "quit" => { let w = app.get_webview_window("main").unwrap(); w.hide().unwrap(); app.exit(0) }
                _ => {}
            }).build(app)?;
            let win = app.get_webview_window("main").unwrap();
            win.on_window_event(move |e| { if let tauri::WindowEvent::CloseRequested { api, .. } = e { api.prevent_close(); win.hide().unwrap(); } });
            let h2 = app.handle().clone();
            std::thread::spawn(move || {
                let items = vec![1, 2];
                let _ = items.into_iter().map(|_| { h2.emit("mapped", 2).unwrap(); });
            });
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`
	outDir, _, mainGo := migrateTempProject(t, repoRoot, libRS)
	hintLines := extractSetupHintLines(t, mainGo)
	joined := strings.Join(hintLines, "\n")

	// 1. No Hide() or Emit() may appear at top level outside a func.
	funcDepth := 0
	for _, line := range hintLines {
		tLine := strings.TrimSpace(line)
		if strings.HasPrefix(tLine, "//") {
			continue
		}
		if strings.Contains(tLine, "func(") || strings.Contains(tLine, "func (") {
			funcDepth++
		}
		if funcDepth == 0 && (strings.Contains(tLine, ".Hide()") || strings.Contains(tLine, ".Emit(")) {
			t.Errorf("callback call hoisted to top level outside func: %q\n%s", tLine, joined)
		}
		opens := strings.Count(tLine, "{")
		closes := strings.Count(tLine, "}")
		if funcDepth > 0 && closes > opens {
			funcDepth -= closes - opens
			if funcDepth < 0 {
				funcDepth = 0
			}
		}
	}

	// 2. listen callback places Emit inside func(e gourirt.Event) and logs errors.
	for _, want := range []string{
		`ev.Listen("ask", func(e gourirt.Event) {`,
		`ev.Emit("answer", 1)`,
		`logger.Error("emit_failed"`,
		`on_menu_event callback, port by hand (runs on the event, not at startup): w.hide(), app.exit()`,
		`on_window_event callback, port by hand (runs on the event, not at startup): win.hide()`,
		`map callback, port by hand (runs on the event, not at startup): h2.emit()`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("setup hints missing %q:\n%s", want, joined)
		}
	}

	// 3. MenuBuilder::new(app) / TrayIconBuilder::new() must NOT show up as app.new().
	if strings.Contains(joined, "app.new()") {
		t.Errorf("setup hints must not list app.new():\n%s", joined)
	}

	// 4. Inside spawn, map callback's Emit must NOT appear as code.
	if strings.Contains(joined, `Emit("mapped"`) {
		t.Errorf("map callback inside spawn must not emit code:\n%s", joined)
	}

	// 5. Block compiles, vets, and builds verbatim.
	vetAndBuildWithSetupHints(t, outDir, mainGo)
}

func TestPathResolveBaseDirectoryCommandAndSetup(t *testing.T) {
	rust := `
use tauri::{AppHandle, Manager};
use tauri::path::BaseDirectory;

#[tauri::command]
pub fn resolve_app_data(app: AppHandle) {
    let _ = app.path().resolve("cfg.json", BaseDirectory::AppData);
}

#[tauri::command]
pub fn resolve_dynamic(app: AppHandle, base_dir: BaseDirectory) {
    let _ = app.path().resolve("cfg.json", base_dir);
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backendBytes, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoWithFallback: %v", err)
	}
	backend := string(backendBytes)

	appDataBody := extractFuncBody(t, backend, "ResolveAppData")
	if !strings.Contains(appDataBody, "gourirt.BaseDirectoryAppData") {
		t.Errorf("ResolveAppData missing BaseDirectoryAppData:\n%s", appDataBody)
	}
	if strings.Contains(appDataBody, "BaseDirectoryResource") {
		t.Errorf("ResolveAppData must not default to BaseDirectoryResource:\n%s", appDataBody)
	}

	dynBody := extractFuncBody(t, backend, "ResolveDynamic")
	if !strings.Contains(dynBody, "baseDir") || !strings.Contains(dynBody, "// Rust: base_dir") {
		t.Errorf("ResolveDynamic missing baseDir placeholder with Rust expr:\n%s", dynBody)
	}
	if strings.Contains(dynBody, "BaseDirectoryResource") {
		t.Errorf("ResolveDynamic must not default to BaseDirectoryResource:\n%s", dynBody)
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	_, _, mainGo := migrateTempProject(t, repoRoot, `
use tauri::Manager;
use tauri::path::BaseDirectory;

pub fn run() {
    let base_dir = BaseDirectory::AppConfig;
    tauri::Builder::default()
        .setup(move |app| {
            let _ = app.path().resolve("a.json", BaseDirectory::AppData);
            let _ = app.path().resolve("b.json", base_dir);
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error");
}`)
	if !strings.Contains(mainGo, `p.Resolve("a.json", gourirt.BaseDirectoryAppData)`) {
		t.Errorf("setup resolve missing BaseDirectoryAppData:\n%s", mainGo)
	}
	if !strings.Contains(mainGo, `p.Resolve("b.json", baseDir)`) || !strings.Contains(mainGo, "// Rust: base_dir") {
		t.Errorf("setup resolve missing baseDir placeholder with Rust expr:\n%s", mainGo)
	}
}

func TestHintClonesAndAliases(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	libRS := `use tauri::{AppHandle, Emitter, Listener, Manager, WebviewWindow};

#[tauri::command]
pub fn cmd_clones(app: AppHandle, window: WebviewWindow, name: String) {
    let a = app.clone();
    let a2 = Clone::clone(&a);
    let a3 = &a2;
    let _ = a3.emit("cmd-evt", 1);

    let w = window.to_owned();
    let w2 = w;
    let _ = w2.menu();

    let s = name.clone();
    let _ = s.show();

    let w2 = String::new();
    let _ = w2.tray_by_id("gone");
}

pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let w = app.get_webview_window("main").unwrap();
            let w2 = w.clone();
            w2.show()?;
            w2.set_focus()?;
            let w3 = w2.to_owned();
            let w4 = Clone::clone(&w3);
            let w5 = &w4;
            let w6 = w5;
            w6.hide()?;

            let a = app.handle().clone();
            let a2 = a.clone();
            a2.emit("x", 1)?;

            w.on_window_event(move |_e| { let _ = w2.hide(); });

            let a_spawn = a2.clone();
            std::thread::spawn(move || {
                let a_in = a_spawn.to_owned();
                let _ = a_in.emit("from-spawn", 2);
            });

            let a_cb = a2.clone();
            app.listen("ping", move |_| {
                let a_in = Clone::clone(&a_cb);
                let _ = a_in.emit("pong", 3);
            });

            let name = String::from("demo");
            let s = name.clone();
            let _ = s.show();

            let mut w_rebound = w.clone();
            w_rebound = String::new();
            let _ = w_rebound.set_title("should-not-hint");

            let w_shadow = w.clone();
            let w_shadow = String::new();
            let _ = w_shadow.eval("should-not-hint");
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![cmd_clones])
        .run(tauri::generate_context!())
        .expect("error");
}`
	outDir, _, mainGo := migrateTempProject(t, repoRoot, libRS)
	hintLines := extractSetupHintLines(t, mainGo)
	joined := strings.Join(hintLines, "\n")

	for _, want := range []string{
		`if err := win.Show(); err != nil { return err }`,
		`if err := win.Hide(); err != nil { return err }`,
		`if err := ev.Emit("x", 1); err != nil { return err }`,
		`on_window_event callback, port by hand (runs on the event, not at startup): w2.hide()`,
		`ev.Emit("from-spawn", 2)`,
		`ev.Emit("pong", 3)`,
		`w2.set_focus()`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("setup hints missing %q:\n%s", want, joined)
		}
	}
	if got := strings.Count(joined, "gourirt.GetWebviewWindow("); got != 1 {
		t.Errorf("expected GetWebviewWindow exactly once (clones reuse win), got %d:\n%s", got, joined)
	}
	for _, forbid := range []string{"should-not-hint", `s.show()`} {
		if strings.Contains(joined, forbid) {
			t.Errorf("setup hints must not contain %q:\n%s", forbid, joined)
		}
	}
	if got := strings.Count(joined, "win.Show()"); got != 1 {
		t.Errorf("unrelated clone s.show() must not emit win.Show(), got %d:\n%s", got, joined)
	}

	// Verify command stub hints follow clones and drop rebound w2.
	backendBytes, err := os.ReadFile(filepath.Join(outDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	cmdBody := extractFuncBody(t, string(backendBytes), "CmdClones")
	for _, want := range []string{
		"ev, err := gourirt.EventsFor(b.app)",
		"m, ok := gourirt.GetWindowMenu(win)",
	} {
		if !strings.Contains(cmdBody, want) {
			t.Errorf("CmdClones missing %q:\n%s", want, cmdBody)
		}
	}
	if strings.Contains(cmdBody, "TrayByID") {
		t.Errorf("rebound w2 must not emit TrayByID hint:\n%s", cmdBody)
	}

	// Verify verbatim compile, vet, and build.
	vetAndBuildWithSetupHints(t, outDir, mainGo)
}

func TestHintBindingsAllBlockForms(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	libRS := `use tauri::{AppHandle, Emitter, Manager, WebviewWindow};

#[tauri::command]
pub fn cmd_blocks(app: AppHandle, window: WebviewWindow, flag: bool, items: Vec<u32>) -> Result<(), String> {
    {
        let h = app.clone();
        let _ = h.emit("cmd-plain-block", 1);
    }
    #[cfg(desktop)]
    {
        let h = window.app_handle().clone();
        let _ = h.emit("cmd-cfg-block", 1);
    }
    #[cfg(debug_assertions)]
    let dbg = app.get_webview_window("cmd-dbg").unwrap();
    let _ = dbg.menu();
    unsafe {
        let h = app.clone();
        let _ = h.emit("cmd-unsafe-block", 1);
    }
    for _item in items {
        let h = window.app_handle();
        let _ = h.emit("cmd-for-block", 1);
    }
    while flag {
        let h = app.clone();
        let _ = h.tray_by_id("cmd-while-tray");
        let _ = h.emit("cmd-while-block", 1);
        break;
    }
    loop {
        let h = app.clone();
        let _ = h.emit("cmd-loop-block", 1);
        break;
    }
    match flag {
        true => {
            let h = app.clone();
            let _ = h.emit("cmd-match-block", 1);
        }
        false => {}
    }
    if flag {
        let _ = 1;
    } else {
        let h = app.clone();
        let _ = h.emit("cmd-else-block", 1);
    }
    let _x = {
        let h = app.clone();
        let _ = h.emit("cmd-let-block", 1);
        1
    };
    let Some(le) = app.get_webview_window("cmd-let-else") else {
        return Ok(());
    };
    let _ = le.menu();
    Ok(())
}

pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let w = app.get_webview_window("main").unwrap();
            let other = app.get_webview_window("other").unwrap();
            {
                let h = app.handle().clone();
                h.emit("plain-block", 1)?;
            }
            #[cfg(desktop)]
            {
                let h = app.handle().clone();
                h.emit("cfg-block", 1)?;
            }
            #[cfg(debug_assertions)]
            let dbg = app.get_webview_window("dbg").unwrap();
            dbg.show()?;
            unsafe {
                let h = app.handle().clone();
                h.emit("unsafe-block", 1)?;
            }
            for _i in 0..1 {
                let h = app.handle().clone();
                h.emit("for-block", 1)?;
            }
            while false {
                let h = app.handle().clone();
                h.emit("while-block", 1)?;
            }
            loop {
                let h = app.handle().clone();
                h.emit("loop-block", 1)?;
                break;
            }
            match true {
                true => {
                    let h = app.handle().clone();
                    h.emit("match-block", 1)?;
                }
                false => {}
            }
            if false {
                let _ = 1;
            } else {
                let h = app.handle().clone();
                h.emit("else-block", 1)?;
            }
            let _x = {
                let h = app.handle().clone();
                h.emit("let-block", 1)?;
                1
            };
            let Some(le) = app.get_webview_window("let-else") else {
                return Ok(());
            };
            le.show()?;
            if let Some(il) = app.get_webview_window("if-let") {
                let il2 = il.clone();
                il2.show()?;
            }
            {
                let w = String::new();
                let _ = w.eval("shadow-non-receiver");
            }
            w.set_title("after-shadow-str")?;
            {
                let w = other.clone();
                let _ = w.hide();
            }
            w.set_title("after-shadow-other")?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![cmd_blocks])
        .run(tauri::generate_context!())
        .expect("error");
}`
	outDir, _, mainGo := migrateTempProject(t, repoRoot, libRS)
	hintLines := extractSetupHintLines(t, mainGo)
	joined := strings.Join(hintLines, "\n")

	for _, want := range []string{
		`ev.Emit("plain-block", 1)`,
		`ev.Emit("cfg-block", 1)`,
		`gourirt.GetWebviewWindow(app, "dbg")`,
		`ev.Emit("unsafe-block", 1)`,
		`ev.Emit("for-block", 1)`,
		`ev.Emit("while-block", 1)`,
		`ev.Emit("loop-block", 1)`,
		`ev.Emit("match-block", 1)`,
		`ev.Emit("else-block", 1)`,
		`ev.Emit("let-block", 1)`,
		`gourirt.GetWebviewWindow(app, "let-else")`,
		`gourirt.GetWebviewWindow(app, "if-let")`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("setup hints missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "shadow-non-receiver") {
		t.Errorf("shadowed non-receiver w.eval must not emit hint:\n%s", joined)
	}
	// Verify after-shadow-str and after-shadow-other target the "main" window variable, not "other".
	mMain := regexp.MustCompile(`(win\d*), ok := gourirt\.GetWebviewWindow\(app, "main"\)`).FindStringSubmatch(joined)
	if mMain == nil {
		t.Fatalf("missing lookup for main window:\n%s", joined)
	}
	mainVar := mMain[1]
	for _, want := range []string{
		mainVar + `.SetTitle("after-shadow-str")`,
		mainVar + `.SetTitle("after-shadow-other")`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected w to be restored to main window (%s), missing %q:\n%s", mainVar, want, joined)
		}
	}

	// Verify command stub hints include bindings from inside blocks and let-else.
	backendBytes, err := os.ReadFile(filepath.Join(outDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	cmdBody := extractFuncBody(t, string(backendBytes), "CmdBlocks")
	for _, want := range []string{
		`gourirt.EventsFor(b.app)`,
		`gourirt.GetWebviewWindow(b.app, "cmd-dbg")`,
		`gourirt.TrayByID(b.app, id)`,
		`gourirt.GetWebviewWindow(b.app, "cmd-let-else")`,
	} {
		if !strings.Contains(cmdBody, want) {
			t.Errorf("CmdBlocks missing %q:\n%s", want, cmdBody)
		}
	}

	vetAndBuildWithSetupHints(t, outDir, mainGo)
}
