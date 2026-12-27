package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestBackendUsesRegisteredCommands(t *testing.T) {
	root := filepath.Join(t.TempDir(), "src-tauri")
	if err := os.MkdirAll(filepath.Join(root, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"tauri.conf.json": `{"identifier":"com.example.handlers"}`,
		"src/lib.rs": `
            mod private;
            mod public;
            mod api { pub use crate::public::*; }
            fn run() {
                let _ = r##".invoke_handler(tauri::generate_handler![private::internal])"##;
                // .invoke_handler(tauri::generate_handler![private::internal])
                app.invoke_handler (
                    handlers![
                        api :: list_items, api::read,
                    ],
                );
            }
            use tauri::generate_handler as handlers;
            #[cfg(test)]
            mod tests {
                fn test_app() { app.invoke_handler(tauri::generate_handler![private::internal]); }
            }
        `,
		"src/private.rs": `
            #[tauri::command] pub fn read(wrong: String) {}
            #[tauri::command] pub fn internal() {}
        `,
		"src/public.rs": `
            #[tauri::command] pub fn read(selected: i32) {}
            #[tauri::command] pub fn list_items() {}
        `,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	all, err := ScanRustProject(root, false)
	if err != nil || len(all.Commands) != 3 {
		t.Fatalf("annotation inventory: %+v %v", all.Commands, err)
	}
	out := t.TempDir()
	report, err := Run(Options{SourcePath: root, OutputDir: out, PackageName: "migrated", NoCompat: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Commands) != 2 || report.Commands[0].Name != "list_items" || report.Commands[1].SourceFile != "src/public.rs" {
		t.Fatalf("generated commands: %+v, warnings %v", report.Commands, report.Warnings)
	}
	if warnings := strings.Join(report.Warnings, "\n"); !strings.Contains(warnings, `command "internal" omitted`) || !strings.Contains(warnings, `command "read" omitted`) {
		t.Fatalf("missing omissions: %s", warnings)
	}
	b, err := os.ReadFile(filepath.Join(out, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, " Internal(") || strings.Contains(s, "Wrong ") || !strings.Contains(s, "Selected ") || !strings.Contains(s, `"list_items"`) {
		t.Fatalf("wrong bindings:\n%s", s)
	}
}

func TestHandlerRecognition(t *testing.T) {
	const prelude = `
      #[tauri::command] fn public() {}
      #[tauri::command] fn other() {}
    `
	for _, tc := range []struct {
		name, code string
		want       int
		uncertain  bool
	}{
		{"source only", `fn run() {}`, 2, false},
		{"literal only", `fn run() { let s = ".invoke_handler(tauri::generate_handler![])"; }`, 2, false},
		{"handler", `fn run() { app.invoke_handler(tauri::generate_handler![public]); }`, 1, false},
		{"empty", `fn run() { app.invoke_handler(tauri::generate_handler![]); }`, 0, false},
		{"qualified", `fn run() { app . invoke_handler (::tauri :: generate_handler ! { self::public, }); }`, 1, false},
		{"re-export", `mod api { pub use crate::public; } fn run(){app.invoke_handler(tauri::generate_handler![api::public]);}`, 1, false},
		{"unresolved alias", `mod api { pub use crate::unknown::*; } fn run(){app.invoke_handler(tauri::generate_handler![api::public]);}`, 2, true},
		{"nested module", `mod a { use super::*; fn run() { app.invoke_handler(tauri::generate_handler!(public)); } }`, 1, false},
		{"conditional function", `#[cfg(desktop)] fn run(){app.invoke_handler(tauri::generate_handler![public]);}`, 2, true},
		{"conditional command", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg(desktop)] public]);}`, 1, false},
		{"absent test command", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg(test)] missing,public]);}`, 1, false},
		{"feature command", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg(feature="pro")] public]);}`, 2, true},
		{"generated", `fn run(){app.invoke_handler(my_handler![]);}`, 2, true},
		{"variable", `fn run(){app.invoke_handler(commands);}`, 2, true},
		{"unknown", `fn run(){app.invoke_handler(tauri::generate_handler![public, missing]);}`, 2, true},
		{"ambiguous", `fn run(){app.invoke_handler(tauri::generate_handler![public]);app.invoke_handler(tauri::generate_handler![other]);}`, 2, true},
		{"test", `#[cfg(test)] fn run(){app.invoke_handler(tauri::generate_handler![public]);}`, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := parseRustSourceRaw("src/lib.rs", prelude+tc.code, false)
			selectRegisteredCommands(&raw)
			if len(raw.commands) != tc.want || strings.Contains(strings.Join(raw.warnings, "\n"), "invoke_handler:") != tc.uncertain {
				t.Fatalf("commands=%v warnings=%v", raw.commands, raw.warnings)
			}
		})
	}
}

func TestTargetSpecificCommandRegistration(t *testing.T) {
	raw := parseRustSourceRaw("src/lib.rs", `
		#[tauri::command] fn text() {}
		#[tauri::command] fn on_apple() {}
		#[tauri::command] fn on_linux() {}
		#[tauri::command] fn home() {}
		#[tauri::command] fn not_registered() {}
		fn run(){
			app.invoke_handler(tauri::generate_handler![
				#[cfg(desktop)] text,
				#[cfg(any(target_os="macos",target_os="ios"))] on_apple,
				#[cfg(unix)] #[cfg(target_os="linux")] on_linux,
				#[cfg(windows)] home, #[cfg(unix)] home
			]);
		}
	`, false)
	selectRegisteredCommands(&raw)
	scan := finalizeRustScan(raw)
	if len(scan.Commands) != 4 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	src, _, err := generateBackendGoWithFallback("main", nil, nil, nil, scan.Commands, false, true)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.Join(strings.Fields(string(src)), " ")
	for _, part := range []string{
		`"runtime"`,
		`if runtime.GOOS != "android" && runtime.GOOS != "ios" { target.Bind("text",`,
		`if runtime.GOOS == "darwin" || runtime.GOOS == "ios" { target.Bind("on_apple",`,
		`if runtime.GOOS != "windows" && runtime.GOOS == "linux" { target.Bind("on_linux",`,
		`if runtime.GOOS == "windows" || runtime.GOOS != "windows" { target.Bind("home",`,
	} {
		if !strings.Contains(code, part) {
			t.Errorf("missing %q", part)
		}
	}
	if strings.Contains(code, "not_registered") || strings.Count(code, "target.Bind(") != 4 {
		t.Error("wrong registration set")
	}
}

func TestRegisteredCommandPrecedence(t *testing.T) {
	raw := parseRustSourceRaw("src/lib.rs", `
		#[tauri::command(rename="read")] fn old(number:u8) {}
		#[tauri::command(rename="read")] fn current(name:String) {}
		mod other { #[tauri::command] pub fn show(code:u8) {} }
		mod mac { #[tauri::command] pub async fn show() {} }
		fn run() {
			app.invoke_handler(tauri::generate_handler![
				current, old, #[cfg(target_os="macos")] mac::show, other::show
			]);
		}
	`, false)
	selectRegisteredCommands(&raw)
	scan := finalizeRustScan(raw)
	if len(scan.Commands) != 3 || scan.Commands[0].RustFunction != "current" || !strings.Contains(strings.Join(scan.Warnings, "\n"), "shadowed") {
		t.Fatalf("commands %+v warnings %v", scan.Commands, scan.Warnings)
	}
	src, _, err := generateBackendGoWithFallback("main", nil, nil, nil, scan.Commands, false, true)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.Join(strings.Fields(string(src)), " ")
	for _, fragment := range []string{
		`if runtime.GOOS == "darwin" { target.Bind("show",`,
		`if !(runtime.GOOS == "darwin") { target.Bind("show",`,
		`target.Bind("read",`,
	} {
		if !strings.Contains(code, fragment) {
			t.Errorf("missing %s", fragment)
		}
	}
	if strings.Count(code, `target.Bind("show",`) != 2 || strings.Count(code, `target.Bind("read",`) != 1 {
		t.Fatal("lost or duplicated a binding")
	}
	main, err := generateMainGo(core.Config{}, nil, pluginCode{}, scan.Commands)
	if err != nil {
		t.Fatal(err)
	}
	options := strings.Join(strings.Fields(string(main)), " ")
	if !strings.Contains(options, `if !(runtime.GOOS == "darwin") { opts = append(opts, gourirt.WithMainThreadCommands("show"), gourirt.WithTauriRequestCommands("show")) }`) {
		t.Fatal("synchronous and request options did not follow the active registration")
	}
}
