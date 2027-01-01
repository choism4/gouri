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
	hintLines := extractSetupHintLines(t, mainGo)
	var codeLines []string
	for _, l := range hintLines {
		// Skip descriptive prose lines that are not Go statements.
		if strings.HasSuffix(l, ":") && !strings.Contains(l, ":=") {
			continue
		}
		if strings.HasPrefix(l, "manage:") || strings.HasPrefix(l, "note:") || strings.HasPrefix(l, "port ") || strings.HasPrefix(l, "register ") {
			continue
		}
		codeLines = append(codeLines, "\t\t"+l)
	}
	if len(codeLines) == 0 {
		t.Fatalf("no executable Go hint lines found in:\n%s", strings.Join(hintLines, "\n"))
	}
	setupBlock := "\topts = append(opts, gourirt.WithSetup(func(app core.App) error {\n" +
		strings.Join(codeLines, "\n") + "\n\t\treturn nil\n\t}))\n"
	target := "\n\tapp, err := gourirt.NewApp(opts...)"
	if !strings.Contains(mainGo, target) {
		t.Fatalf("main.go missing %q anchor", target)
	}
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
			wantSub:   []string{"WithState", "gourirt.Manage(app,", "AppState", "return fmt.Errorf("},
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
				`ev.Emit("started", dir)`,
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
