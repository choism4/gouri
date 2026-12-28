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
		{"app without handler", `fn main(){tauri::Builder::default().run(tauri::generate_context!()).unwrap();}`, 0, false},
		{"no registration through alias", `use tauri::Builder as Desktop;fn run(){Desktop::default().build(tauri::generate_context!()).unwrap().run(|_,_|{});}`, 0, false},
		{"app with dynamic handler", `fn main(){tauri::Builder::default().invoke_handler(make_handler()).run(tauri::generate_context!()).unwrap();}`, 2, true},
		{"unrelated builder", `fn main(){other::Builder::default().run(tauri::generate_context!());}`, 2, false},
		{"literal only", `fn run() { let s = ".invoke_handler(tauri::generate_handler![])"; }`, 2, false},
		{"handler", `fn run() { app.invoke_handler(tauri::generate_handler![public]); }`, 1, false},
		{"named pointer", `fn run(){let routes: fn(tauri::ipc::Invoke<tauri::Wry>)->bool=tauri::generate_handler![public]; app.invoke_handler(routes); }`, 1, false},
		{"named at declaration", `fn run(){use tauri::generate_handler as make;
 let routes: Handler=make!(public); {use another::make; app.invoke_handler(routes);} }`, 1, false},
		{"named with closed sibling", `fn run(){ {let routes=other();} {let routes: Handler=tauri::generate_handler![public]; app.invoke_handler(routes);} }`, 1, false},
		{"inner import", `fn run(){app.invoke_handler({ use tauri::{generate_handler as make}; (make![public]) },);}`, 1, false},
		{"named computed", `fn run(){let routes=choose();app.invoke_handler(routes);}`, 2, true},
		{"named mutable", `fn run(){let mut routes: Handler=tauri::generate_handler![public]; routes=other();app.invoke_handler(routes);}`, 2, true},
		{"named shadow", `fn run(){let routes: Handler=tauri::generate_handler![public]; let routes=wrap(routes); app.invoke_handler(routes);}`, 2, true},
		{"named alternatives", `fn run(){#[cfg(unix)] let routes: Handler=tauri::generate_handler![public]; #[cfg(windows)] let routes: Handler=tauri::generate_handler![other]; app.invoke_handler(routes);}`, 2, true},
		{"empty", `fn run() { app.invoke_handler(tauri::generate_handler![]); }`, 0, false},
		{"qualified", `fn run() { app . invoke_handler (::tauri :: generate_handler ! { self::public, }); }`, 1, false},
		{"re-export", `mod api { pub use crate::public; } fn run(){app.invoke_handler(tauri::generate_handler![api::public]);}`, 1, false},
		{"unresolved alias", `mod api { pub use crate::unknown::*; } fn run(){app.invoke_handler(tauri::generate_handler![api::public]);}`, 2, true},
		{"nested module", `mod a { use super::*; fn run() { app.invoke_handler(tauri::generate_handler!(public)); } }`, 1, false},
		{"conditional function", `#[cfg(desktop)] fn run(){app.invoke_handler(tauri::generate_handler![public]);}`, 1, false},
		{"feature function", `#[cfg(feature="pro")] fn run(){app.invoke_handler(tauri::generate_handler![public]);}`, 2, true},
		{"conditional command", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg(desktop)] public]);}`, 1, false},
		{"cfg_attr statement", `fn run(){ #[cfg_attr(not(test),cfg(test))] app.invoke_handler(no_handler()); app.invoke_handler(tauri::generate_handler![public]); }`, 1, false},
		{"cfg_attr list", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg_attr(not(test),cfg(test))] absent,public]);}`, 1, false},
		{"cfg_attr unknown", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg_attr(local,cfg(unix))] public]);}`, 2, true},
		{"absent test command", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg(test)] missing,public]);}`, 1, false},
		{"feature command", `fn run(){app.invoke_handler(tauri::generate_handler![#[cfg(feature="pro")] public]);}`, 2, true},
		{"generated", `fn run(){app.invoke_handler(my_handler![]);}`, 2, true},
		{"variable", `fn run(){app.invoke_handler(commands);}`, 2, true},
		{"unknown", `fn run(){app.invoke_handler(tauri::generate_handler![public, missing]);}`, 2, true},
		{"mutable builder", `fn run(){let mut a=builder.invoke_handler(tauri::generate_handler![other]); a=a.invoke_handler(tauri::generate_handler![public]);}`, 1, false},
		{"local shadow", `fn run(){let a=builder.invoke_handler(tauri::generate_handler![public]); let a={let a=other; a.invoke_handler(tauri::generate_handler![other])};}`, 2, true},
		{"independent builders", `fn run(){let a=builder.invoke_handler(tauri::generate_handler![public]); let a=other.invoke_handler(tauri::generate_handler![other]);}`, 2, true},
		{"shadowed builder", `fn run(){let a=builder.invoke_handler(tauri::generate_handler![public]); let a=other; let a=a.invoke_handler(tauri::generate_handler![other]);}`, 2, true},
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

func TestCfgBranchRegistrations(t *testing.T) {
	const src = `run(){
 let _=r#"if cfg!(windows) { } else { app.plugin() }"#;
 if cfg!(windows) {
    app.plugin(windows_only());
 } else if cfg!(feature="layout") {
    if !cfg!(target_arch="x86_64") {app.plugin(layout());}
 } else {
    app.plugin(fallback());
 }
 if cfg!(windows) && user_option() {app.plugin(dynamic());}
 app.plugin(shared());
 }`
	masked := maskRustLiterals(src)
	features := rustFeatures{flags: map[string]map[string]bool{"darwin": {"layout": true}, "windows": {"layout": true}}}
	for _, tc := range []struct{ os, arch, want string }{
		{"linux", "arm64", "fallback dynamic shared"},
		{"windows", "amd64", "windows_only dynamic shared"},
		{"darwin", "arm64", "layout dynamic shared"},
		{"darwin", "amd64", "dynamic shared"},
	} {
		var got []string
		for _, name := range []string{"windows_only", "layout", "fallback", "dynamic", "shared"} {
			pos := strings.Index(masked, ".plugin("+name)
			if pos < 0 {
				t.Fatal(name)
			}
			target := commandTarget{features: features}.atRegistration(src, masked[:pos])
			if target.unknown {
				t.Fatalf("unresolved %s on %s", name, tc.os)
			}
			if target.active(cargoTarget{platform: tc.os, arch: tc.arch}, false) {
				got = append(got, name)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s/%s got %v, want %s", tc.os, tc.arch, got, tc.want)
		}
	}
}

func TestCompoundCfgBranchRegistrations(t *testing.T) {
	const src = `run() {
	  if cfg! [windows] || cfg! {unix} && cfg!(feature="layout") {
	    app.plugin(main_view());
	  } else if !(cfg!(windows) || cfg!(target_os="linux")) {
	    app.plugin(alternate());
	  } else {
	    app.plugin(fallback());
	  }
	  if (cfg!(windows) || cfg!(unix)) && !cfg!{feature="layout"} { app.plugin(extra()); }
	  if cfg!(unix) && user_option() { app.plugin(dynamic()); }
	  if !cfg!(windows) || (cfg!(unix) && user_option()) {} else { app.plugin(unknown()); }
	  if false || !!cfg!(debug_assertions) { app.plugin(dev()); }
	  if true && false { app.plugin(unused()); }
	  app.plugin(shared());
	}`
	masked := maskRustLiterals(src)
	features := rustFeatures{flags: map[string]map[string]bool{"darwin": {"layout": true}}}
	for _, tc := range []struct {
		os   string
		dev  bool
		want string
	}{
		{"windows", false, "main_view extra dynamic unknown shared"},
		{"darwin", true, "main_view dynamic unknown dev shared"},
		{"linux", false, "fallback extra dynamic unknown shared"},
		{"android", true, "alternate extra dynamic unknown dev shared"},
	} {
		var got []string
		for _, name := range strings.Fields("main_view alternate fallback extra dynamic unknown dev unused shared") {
			pos := strings.Index(masked, ".plugin("+name+"(")
			if pos < 0 {
				t.Fatal(name)
			}
			target := commandTarget{features: features}.atRegistration(src, masked[:pos])
			if target.unknown {
				t.Errorf("unresolved %s on %s", name, tc.os)
			}
			if target.active(cargoTarget{platform: tc.os, arch: "arm64"}, tc.dev) {
				got = append(got, name)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s got %v, want %s", tc.os, got, tc.want)
		}
	}
}

func TestCommandAttributeImportChains(t *testing.T) {
	raw := parseRustSourceRaw("src/main.rs", `
 use host::{command as expose, generate_handler as register};
 use tauri as host;
 #[host::command] fn first(){}
 #[expose(rename="show")] fn second(){}
 #[::tauri::command] fn third(){}
 mod ignored {
   use another::command as expose;
   #[expose] fn private(){}
 }
 fn main(){app.invoke_handler(register![first,second,third]);}
 `, false)
	selectRegisteredCommands(&raw)
	var got []string
	for _, c := range raw.commands {
		got = append(got, c.cmd.Name)
	}
	if strings.Join(got, ",") != "first,show,third" || len(raw.warnings) > 0 {
		t.Fatal(got, raw.warnings)
	}
}

func TestHandlerLocalImports(t *testing.T) {
	raw := parseRustSourceRaw("src/lib.rs", `
 mod commands {
   #[tauri::command] pub fn first(){}
   #[tauri::command] pub fn second(){}
   #[tauri::command] pub fn third(){}
 }
 fn run(){
   let _message = r#"use tauri::bad as register;"#;
   {
     use crate::commands::third as send;
   }
   {
     use crate::commands::first as send;
     app.invoke_handler(register![send, second]);
   }
   use host::{generate_handler as register};
   use tauri as host;
   use crate::commands::third as send;
 }
 use crate::commands::second;
 `, false)
	selectRegisteredCommands(&raw)
	if len(raw.commands) != 2 || raw.commands[0].cmd.Name != "first" || raw.commands[1].cmd.Name != "second" {
		t.Fatalf("commands=%v warnings=%v", raw.commands, raw.warnings)
	}
}

func TestHandlerInCfgBranches(t *testing.T) {
	raw := parseRustSourceRaw("src/main.rs", `
 #[tauri::command] fn first(){}
 #[tauri::command] fn second(){}
 #[tauri::command] fn both(){}
 fn main() {
  let app=if cfg!(windows){
    app.invoke_handler(tauri::generate_handler![both,first])
  }else{
    app.invoke_handler(tauri::generate_handler![both,second])
  };
 }`, false)
	selectRegisteredCommands(&raw)
	if len(raw.warnings) != 0 || len(raw.commands) != 3 {
		t.Fatal(raw.warnings, raw.commands)
	}
	byName := map[string]string{}
	for _, c := range raw.commands {
		byName[c.cmd.Name] = c.cmd.platform
	}
	if byName["first"] != `runtime.GOOS == "windows"` || byName["second"] != `!(runtime.GOOS == "windows")` {
		t.Fatal(byName)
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

func TestConditionalHandlerDefinitions(t *testing.T) {
	raw := parseRustSourceRaw("lib.rs", `
		#[cfg(mobile)] #[tauri::command] async fn profile(id:u32) {}
		#[cfg(desktop)] #[tauri::command] fn profile(label:String){}
		#[tauri::command] fn restore() {}
		#[tauri::command] fn unused() {}
		#[cfg(desktop)] mod ui {
			use super::*;
			#[cfg(unix)] fn start(){app.invoke_handler(tauri::generate_handler![profile, restore]);}
			#[cfg(windows)] fn start(){app.invoke_handler(tauri::generate_handler![profile]);}
		}
		#[cfg(mobile)] fn start(){app.invoke_handler(tauri::generate_handler![profile]);}
	`, false)
	selectRegisteredCommands(&raw)
	scan := finalizeRustScan(raw)
	if len(scan.Commands) != 3 || len(scan.Warnings) != 1 || !strings.Contains(scan.Warnings[0], "unused") {
		t.Fatalf("commands %+v warnings %v", scan.Commands, scan.Warnings)
	}
	mobile, desktop, restore := scan.Commands[0], scan.Commands[1], scan.Commands[2]
	if !mobile.IsAsync || mobile.Params[0].JSONName != "id" || desktop.IsAsync || desktop.Params[0].JSONName != "label" ||
		!strings.Contains(restore.platform, `runtime.GOOS != "windows"`) ||
		!strings.Contains(restore.platform, `runtime.GOOS != "android"`) {
		t.Fatalf("lost target selection: %+v", scan.Commands)
	}
	plain, conditional := commandDispatchOptions(scan.Commands)
	if plain != "" || strings.Count(conditional, `WithMainThreadCommands("profile")`) != 1 ||
		strings.Count(conditional, `WithTauriRequestCommands("profile")`) != 2 {
		t.Fatalf("wrong dispatch options %s %s", plain, conditional)
	}
}

func TestAmbiguousHandlerTargets(t *testing.T) {
	for _, source := range []string{
		`#[tauri::command] fn load() {}
		#[cfg(unix)] fn a(){app.invoke_handler(tauri::generate_handler![load]);}
		#[cfg(desktop)] fn b(){app.invoke_handler(tauri::generate_handler![load]);}`,
		`#[cfg(unix)] #[tauri::command] fn load(){}
		#[cfg(mobile)] #[tauri::command] fn load(){}
		fn start(){app.invoke_handler(tauri::generate_handler![load]);}`,
		`#[cfg(feature="proxy")] #[tauri::command] fn load(){}
		fn start(){app.invoke_handler(tauri::generate_handler![load]);}`,
	} {
		raw := parseRustSourceRaw("lib.rs", source, false)
		selectRegisteredCommands(&raw)
		if !strings.Contains(strings.Join(raw.warnings, " "), "invoke_handler:") {
			t.Fatalf("missing warning for %s", source)
		}
	}
}

func TestTauriBuildFlagsOnlyApplyToRustItems(t *testing.T) {
	for _, p := range tauriPlatforms {
		target := cargoTarget{platform: p, arch: "arm64"}
		mobile := p == "ios" || p == "android"
		if target.cfg("desktop") || target.cfg("mobile") ||
			target.matchCfg("all(desktop, not(mobile))", true) == mobile ||
			target.matchCfg("any(mobile, false)", true) != mobile {
			t.Errorf("wrong cfg context for %s", p)
		}
	}
}

func TestTargetSpecificBuilderStatements(t *testing.T) {
	raw := parseRustSourceRaw("src/lib.rs", `
		#[tauri::command] fn archive() {}
		#[tauri::command] fn edit() {}
		#[tauri::command] fn helper() {}
		fn main() {
			let app = tauri::Builder::default();
			#[cfg(test)] let _unused = app.invoke_handler(test_handler());
			#[cfg(windows)]
			let app = app.invoke_handler(tauri::generate_handler![archive]);
			#[cfg(not(windows))]
			let app = {
				let _text = r#"};{"#;
				app.invoke_handler(tauri::generate_handler![edit])
			};
			app.run();
		}
	`, false)
	selectRegisteredCommands(&raw)
	scan := finalizeRustScan(raw)
	if len(scan.Commands) != 2 || len(scan.Warnings) != 1 || !strings.Contains(scan.Warnings[0], `command "helper" omitted`) {
		t.Fatalf("commands: %v warnings: %v", scan.Commands, scan.Warnings)
	}
	src, _, err := generateBackendGoWithFallback("main", nil, nil, nil, scan.Commands, false, true)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.Join(strings.Fields(string(src)), " ")
	for _, part := range []string{
		`if runtime.GOOS == "windows" { target.Bind("archive",`,
		`if !(runtime.GOOS == "windows") { target.Bind("edit",`,
	} {
		if !strings.Contains(code, part) {
			t.Errorf("missing %s", part)
		}
	}
}

func TestBuilderReplacesInvokeHandler(t *testing.T) {
	raw := parseRustSourceRaw("src/lib.rs", `
		#[tauri::command] fn first() {}
		#[tauri::command] fn fallback() {}
		#[tauri::command] fn desktop() {}
		#[tauri::command] fn windows() {}
		fn run() {
			let app = tauri::Builder::default()
				.invoke_handler(tauri::generate_handler![first])
				.invoke_handler(tauri::generate_handler![fallback]);
			#[cfg(desktop)]
			let app = app.invoke_handler(tauri::generate_handler![desktop]);
			#[cfg(windows)]
			let app = {
				let _note = "ignore } and ;";
				app.invoke_handler(tauri::generate_handler![windows])
			};
			app.run();
		}
	`, false)
	for _, tcase := range []struct{ platform, want string }{{"macos", "desktop"}, {"windows", "windows"}, {"android", "fallback"}} {
		var active []string
		for _, h := range raw.handlers {
			if h.target.active(cargoTarget{platform: tcase.platform, arch: "arm64"}, false) {
				paths, ok := h.commandPaths()
				if !ok || len(paths) != 1 {
					t.Fatalf("%+v", h)
				}
				active = append(active, paths[0].path)
			}
		}
		if len(active) != 1 || active[0] != tcase.want {
			t.Errorf("%s: %v", tcase.platform, active)
		}
	}
	selectRegisteredCommands(&raw)
	if len(raw.commands) != 3 || strings.Contains(strings.Join(raw.warnings, " "), "invoke_handler:") {
		t.Fatalf("commands: %+v warnings: %v", raw.commands, raw.warnings)
	}
}
