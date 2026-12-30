package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const windowCargo = `[package]
name = "layouts"
version = "1.0.0"
[dependencies]
tauri-plugin-window-state = "2"
`

func TestWindowStateBuilder(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.layouts"}`, windowCargo, `
        use crate::paths as names;
        mod paths {pub const LAYOUTS:&str="chosen.json";pub const HIDDEN:&str="picker";}
        mod setup {
        use super::*;
        use tauri_plugin_window_state::{Builder as Layouts, StateFlags as Keep};
        fn run() {
            let _ = "tauri_plugin_window_state::Builder::new().build()";
            b.plugin(Layouts::default()
                .with_state_flags(Keep::all() & !Keep::VISIBLE & !Keep::FULLSCREEN)
                .with_denylist(&["note", names::HIDDEN, "작업"])
                .with_filename(names::LAYOUTS)
                .skip_initial_state("preferences")
                .skip_initial_state("detail")
                .build());
        }
        }
    `)
	for _, want := range []string{
		"tauriplugin.SaveOnly(", "tauriplugin.StateVisible", "tauriplugin.StateFullscreen",
		`tauriplugin.StateFilename("chosen.json")`,
		`tauriplugin.WithoutWindows("note", "picker", "작업")`,
		`tauriplugin.SkipInitialState("preferences")`, `tauriplugin.SkipInitialState("detail")`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings %q", want, report.Warnings)
		}
	}
	checkWindowWarnings(t, report, false)
	vetGenerated(t, report.OutputDir)
}

func TestWindowStateTargetOverrides(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src-tauri")
	if err := os.MkdirAll(filepath.Join(src, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		"tauri.conf.json": `{"identifier":"org.example.layouts"}`,
		"Cargo.toml":      windowCargo,
		"src/panels.rs":   `pub const TOOL:&str="tools";`,
		"src/main.rs": `mod panels;
        use tauri_plugin_window_state::StateFlags;
        fn state_mask()->StateFlags {
            let save=StateFlags::MAXIMIZED|StateFlags::POSITION;
            #[cfg(not(target_os="linux"))]
            let save=save|StateFlags::SIZE;
            save
        }
        fn run() {
            let opts=tauri_plugin_window_state::Builder::default()
                .with_state_flags(state_mask())
                .with_denylist(&[panels::TOOL]);
            #[cfg(target_os="linux")]
            let opts=opts.skip_initial_state("main");
            let b=b.plugin(other::init()).plugin(opts.build());
        }`,
	} {
		if err := os.WriteFile(filepath.Join(src, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	report, err := Run(Options{SourcePath: root, OutputDir: filepath.Join(root, "out"), GouriRepoReplace: repo})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	main := string(data)
	for _, want := range []string{`runtime.GOOS == "linux"`, `tauriplugin.SkipInitialState("main")`, `tauriplugin.WithoutWindows("tools")`, "tauriplugin.StateSize", "tauriplugin.StateMaximized", "tauriplugin.StatePosition"} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings %q", want, report.Warnings)
		}
	}
	checkWindowWarnings(t, report, false)
	vetGenerated(t, report.OutputDir)
}

func TestWindowStateBuilderUnresolved(t *testing.T) {
	for _, setup := range []string{
		`use tauri_plugin_window_state::Builder as Layouts;fn run(){Layouts::default().with_filter(|label| valid(label)).build();}`,
		`fn run(){tauri_plugin_window_state::Builder::new().with_state_flags(if popup {StateFlags::SIZE} else {StateFlags::all()}).build();}`,
		`fn run(){tauri_plugin_window_state::Builder::new().with_filename(config.path()).build();}`,
		`fn run(){tauri_plugin_window_state::Builder::new().build();tauri_plugin_window_state::Builder::new().with_filename("other").build();}`,
		`fn run(){let b=tauri_plugin_window_state::Builder::new();let b=adjust(b);use_plugin(b.build());}`,
	} {
		report, main := pluginApp(t, `{"identifier":"org.example.layouts"}`, windowCargo, setup)
		checkWindowWarnings(t, report, true)
		if !strings.Contains(main, "tauriplugin.WindowState()") {
			t.Errorf("expected fallback for %s", setup)
		}
	}
}

func checkWindowWarnings(t *testing.T, report Report, want bool) {
	t.Helper()
	if got := strings.Contains(strings.Join(report.Warnings, "\n"), "tauri_plugin_window_state with a Builder"); got != want {
		t.Errorf("want window state warning %t, got %q", want, report.Warnings)
	}
}

func TestWindowStateLabelCallbacks(t *testing.T) {
	const src = `use tauri_plugin_window_state::{Builder as Layout,StateFlags as Flags};
	const GROUP:&str="editor";
	fn main(){
		tauri::Builder::default().plugin(Layout::default()
			.with_filename("layout.json")
			.with_state_flags(Flags::POSITION|Flags::SIZE)
			.map_label(|label| if label.starts_with("editor-"){ GROUP }else{ label })
			.with_filter(move |key| { (key==GROUP || key.contains("a||b")) && !key.ends_with("-preview") })
			.build()).run(tauri::generate_context!()).unwrap();
	}`
	r, main := pluginApp(t, conf2(""), windowCargo, src)
	checkWindowWarnings(t, r, false)
	for _, want := range []string{`tauriplugin.StateFilename("layout.json")`, `tauriplugin.SaveOnly(`, `tauriplugin.MapLabel(func(label string) string`, `strings.HasPrefix(label, "editor-")`, `return "editor"`, `return label`, `tauriplugin.FilterWindows(func(label string) bool`, `label == "editor"`, `strings.Contains(label, "a||b")`, `strings.HasSuffix(label, "-preview")`} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q in %s", want, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestWindowStateLabelCallbackRejection(t *testing.T) {
	for _, expr := range []string{
		`with_filter(|key| key=="main"||allow(key))`,
		`with_filter(|key| other.starts_with("doc-"))`,
		`with_filter(|key| key.starts_with(prefix()))`,
		`map_label(|label| if label=="main"{"a"}else{custom(label)})`,
		`map_label(|label| if other=="main"{"a"}else{label})`,
		`map_label(|label|{save(label);label})`,
	} {
		r, main := pluginApp(t, conf2(""), windowCargo, `fn main(){tauri::Builder::default().plugin(tauri_plugin_window_state::Builder::default().`+expr+`.build()).run(tauri::generate_context!()).unwrap();}`)
		checkWindowWarnings(t, r, true)
		if strings.Contains(main, "tauriplugin.FilterWindows(") || strings.Contains(main, "tauriplugin.MapLabel(") {
			t.Fatal(expr, main)
		}
	}
}

func TestWindowStateGroupedProfiles(t *testing.T) {
	const prefix = `use tauri_plugin_window_state::Builder as Layout;
const COMMON:&str="document";
fn main(){tauri::Builder::default().plugin(Layout::new().with_filename("layout.json").`
	const end = `.build()).run(tauri::generate_context!()).unwrap();}`
	for _, tc := range []struct {
		name, option string
		want         []string
	}{
		{"first part", `map_label(|key|key.split('-').next().unwrap_or(key))`, []string{`strings.Cut(label, "-")`}},
		{"literal separator", `map_label(|label| label.split("::").next().unwrap())`, []string{`strings.Cut(label, "::")`}},
		{"no suffix", `map_label(|label|label.strip_suffix("-115").unwrap_or(label))`, []string{`strings.CutSuffix(label, "-115")`}},
		{"no prefix", `map_label(|key|key.strip_prefix("editor-").unwrap_or(COMMON))`, []string{`strings.CutPrefix(label, "editor-")`, `return "document"`}},
		{"once", `map_label(|key|key.split_once('-').map(|(group,_)|group).unwrap_or(key))`, []string{`strings.Cut(label, "-")`}},
		{"suffix", `map_label(|key|key.split_once("::").map(|(_,id)| id).unwrap_or("main"))`, []string{`strings.Cut(label, "::")`, `return "main"`}},
		{"trim", `map_label(|k|k.trim_end_matches("-42"))`, []string{`strings.TrimSuffix(label, "-42")`}},
		{"typed", `map_label(move |k: &str|k.trim_start_matches('장'))`, []string{`strings.TrimPrefix(label, "장")`}},
		{"groups", `map_label(|label|match label{"a"|"b"=>COMMON,"c"=>"tools",_=>label,})`, []string{`label == "a"`, `label == "b"`, `return "document"`, `return "tools"`, `return label`}},
		{"allow", `with_filter(|k|matches!(k,"doc"|"edit"))`, []string{`label == "doc"`, `label == "edit"`}},
		{"list", `with_filter(|key| !["preview","splash"].contains(&key))`, []string{`label == "preview"`, `label == "splash"`}},
		{"mixed", `map_label(|l| if l.starts_with("doc-"){l.split('-').next().unwrap()}else{l}).with_filter(|k| !matches!(k, "splash" | "loading") && k!="small")`, []string{`strings.Cut(label, "-")`, `label == "splash"`, `label != "small"`}},
		{"missing fallback", `map_label(|x|x.strip_prefix("doc").unwrap())`, nil},
		{"unknown separator", `map_label(|x|x.split(separator()).next().unwrap())`, nil},
		{"unknown prefix", `map_label(|x|x.strip_prefix("a").unwrap_or(fallback()))`, nil},
		{"empty trim", `map_label(|x|x.trim_end_matches(""))`, nil},
		{"other tuple", `map_label(|x|x.split_once('-').map(|(first,_)|other).unwrap_or(x))`, nil},
		{"side effect", `map_label(|k|match k{"a"=>{log(); "doc"},_=>k})`, nil},
		{"different subject", `with_filter(|key|matches!(other,"main"))`, nil},
		{"guard", `with_filter(|key| matches!(key,"a" if allow()))`, nil},
		{"other entry", `with_filter(|k| ["main",unresolved()].contains(&k))`, nil},
		{"other label", `with_filter(|k| ["main","test"].contains(&other))`, nil},
		{"partial", `map_label(|k|k.split('-').next().unwrap()).with_filter(|k|check(k))`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, conf2(""), windowCargo, prefix+tc.option+end)
			checkWindowWarnings(t, r, tc.want == nil)
			if tc.want == nil {
				for _, s := range []string{"tauriplugin.MapLabel(", "tauriplugin.FilterWindows(", "tauriplugin.StateFilename("} {
					if strings.Contains(main, s) {
						t.Errorf("partial state callback: %s", s)
					}
				}
				return
			}
			for _, s := range append(tc.want, `tauriplugin.StateFilename("layout.json")`) {
				if !strings.Contains(main, s) {
					t.Errorf("missing %q", s)
				}
			}
			switch tc.name {
			case "mixed", "suffix", "trim", "groups":
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}

func TestWindowStateFlagMethods(t *testing.T) {
	const prefix = `use tauri_plugin_window_state::{Builder as Layout,StateFlags as F};
`
	const call = `fn main(){tauri::Builder::default().plugin(Layout::new().with_filename("panes.json").with_state_flags(`
	const end = `).build()).run(tauri::generate_context!()).unwrap();}`
	for _, tc := range []struct{ name, decl, expr, want string }{
		{"difference", "", `F::all().difference(F::VISIBLE|F::MAXIMIZED)`, `StateAll&^(StateVisible|StateMaximized)`},
		{"union", "", `F::SIZE.union(F::POSITION)`, `StateSize|StatePosition`},
		{"intersection", "", `F::default().intersection(F::POSITION)`, `StateAll&StatePosition`},
		{"xor", "", `F::POSITION.symmetric_difference(F::SIZE)`, `StatePosition^StateSize`},
		{"complement", "", `(F::VISIBLE|F::SIZE).complement().intersection(F::POSITION|F::SIZE)`, `(StateAll&^(StateVisible|StateSize))&(StatePosition|StateSize)`},
		{"truncate", "", `F::from_bits_truncate(0x101_u32)`, `StateFlags(257)&StateAll`},
		{"retain", "", `F::from_bits_retain(0b1000_0010)`, `StateFlags(130)`},
		{"unknown bits", "", `!F::from_bits_retain(0100)`, `StateAll&^StateFlags(100)`},
		{"constant", `const KEEP:F=F::POSITION.union(F::SIZE);`, `KEEP`, `StatePosition|StateSize`},
		{"two constants", `const A:F=F::POSITION; const B:F=A.union(F::SIZE);`, `B.difference(F::VISIBLE)`, `(StatePosition|StateSize)&^StateVisible`},
		{"mutable", `fn layout()->F {let mut keep=F::all();keep.remove(F::VISIBLE|F::FULLSCREEN);keep}`, `layout()`, `mask&^=(StateVisible|StateFullscreen)`},
		{"conditional", `fn layout()->F {let mut keep=F::empty();keep.insert(F::SIZE);#[cfg(target_os="linux")]keep.toggle(F::POSITION);keep}`, `layout()`, `ifruntime.GOOS=="linux"{mask^=StatePosition}`},
		{"unresolved", "", `F::SIZE.union(get_flags())`, ""},
		{"legacy", "", `other::StateFlags::all().complement()`, ""},
		{"independent", `fn layout()->F {let mut keep=F::all();other.remove(F::VISIBLE);keep}`, `layout()`, ""},
		{"unresolved bits", "", `F::from_bits_truncate(bits)`, ""},
		{"overflow", "", `F::from_bits_retain(0x100000000)`, ""},
		{"dynamic", `fn layout()->F {let mut keep=F::empty();if active(){keep.insert(F::SIZE);}keep}`, `layout()`, ""},
		{"recursive", `fn layout()->F {layout()}`, `layout()`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, conf2(""), windowCargo, prefix+tc.decl+call+tc.expr+end)
			checkWindowWarnings(t, r, tc.want == "")
			if tc.want == "" {
				if strings.Contains(main, "tauriplugin.SaveOnly(") || strings.Contains(main, "tauriplugin.StateFilename(") {
					t.Error("incomplete layout installed")
				}
				return
			}
			code := strings.ReplaceAll(strings.Join(strings.Fields(main), ""), "tauriplugin.", "")
			if !strings.Contains(code, tc.want) || !strings.Contains(code, `StateFilename("panes.json")`) {
				t.Errorf("want %q in migrated options", tc.want)
			}
			switch tc.name {
			case "conditional", "mutable", "unknown bits", "two constants":
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}

func TestWindowStateInSetup(t *testing.T) {
	const header = `use tauri_plugin_window_state::{AppHandleExt, WindowExt,StateFlags as F};
 fn main(){tauri::Builder::default()`
	const plugin = `.plugin(tauri_plugin_window_state::Builder::default().with_filename("panels.json").skip_initial_state("editor").build())`
	const start = `.setup(|app| {
  let w=app.get_webview_window("editor").unwrap();
 `
	const end = `Ok(())}).run(tauri::generate_context!()).unwrap()}`
	for _, tc := range []struct {
		name, stmt string
		want       []string
	}{
		{"both", `w.restore_state(F::SIZE.union(F::POSITION))?;app.handle().save_window_state(F::POSITION).expect("save");w.set_title(&app.handle().filename())?;`, []string{"if err := tauriplugin.RestoreWindowState(app, window", ".Label()", "if err := tauriplugin.SaveWindowState(app, tauriplugin.StatePosition)", "tauriplugin.WindowStateFilename(app)", ".SetTitle(filename)"}},
		{"discard", `let _=app.handle().save_window_state(F::all());let _=w.restore_state(F::SIZE);`, []string{"_ = tauriplugin.SaveWindowState(app, tauriplugin.StateAll)", "_ = tauriplugin.RestoreWindowState(app, window", ".Label(), tauriplugin.StateSize)"}},
		{"conditional", `if let Some(other)=app.get_webview_window("viewer"){other.restore_state(F::POSITION).unwrap();}`, []string{`"viewer"`, "tauriplugin.RestoreWindowState(app, window", ".Label(), tauriplugin.StatePosition)"}},
		{"lookup", `app.get_webview_window("editor").unwrap().restore_state(F::POSITION)?;`, []string{"tauriplugin.RestoreWindowState(app, window", ".Label(), tauriplugin.StatePosition)"}},
		{"unknown", `w.restore_state(settings())?;`, nil},
		{"nested", `app.handle().save_window_state(F::all()).map_err(transform)?;`, nil},
		{"unrelated", `other.handle().save_window_state(F::SIZE)?;`, nil},
		{"foreign", `w.set_title(&other.filename())?;`, nil},
		{"missing plugin", `w.restore_state(F::SIZE)?;`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := header + plugin + start + tc.stmt + end
			if tc.name == "missing plugin" {
				src = header + start + tc.stmt + end
			}
			r, main := pluginApp(t, setupActionsConfig, windowCargo, src)
			if tc.want == nil {
				if strings.Contains(main, "tauriplugin.SaveWindowState(") || strings.Contains(main, "tauriplugin.RestoreWindowState(") || strings.Contains(main, "tauriplugin.WindowStateFilename(") {
					t.Fatal("unresolved state action migrated")
				}
				return
			}
			rest := main
			for _, want := range tc.want {
				_, after, ok := strings.Cut(rest, want)
				if !ok {
					t.Fatalf("missing %q, warnings %q", want, r.Warnings)
				}
				rest = after
			}
			vetGenerated(t, r.OutputDir)
		})
	}
}

func TestWindowStateLocalFlags(t *testing.T) {
	const header = `use tauri_plugin_window_state::{Builder as Layout,StateFlags as F};
 fn main(){`
	const end = `tauri::Builder::default().plugin(Layout::new().with_filename("local.json").with_state_flags(flags).build()).run(tauri::generate_context!()).unwrap();}`
	for _, tc := range []struct{ name, stmt, want string }{
		{"mask", `let flags=F::SIZE|F::POSITION;`, `StateSize|StatePosition`},
		{"typed", `let flags:F=F::SIZE;`, `StateSize`},
		{"insert", `let mut flags=F::POSITION;flags|=F::SIZE;`, `mask|=StateSize`},
		{"subtract", `let mut flags=F::all();flags-=F::VISIBLE|F::FULLSCREEN;`, `mask&^=(StateVisible|StateFullscreen)`},
		{"alternate", `let mut flags=F::POSITION;flags^=F::SIZE;`, `mask^=StateSize`},
		{"intersect", `let mut flags=F::all();flags&=F::SIZE;`, `mask&=StateSize`},
		{"set", `let mut flags=F::all();flags.set(F::MAXIMIZED,false);`, `mask&^=StateMaximized`},
		{"set multiple", `let mut flags=F::empty();flags.set(F::POSITION|F::SIZE,true);`, `mask|=(StatePosition|StateSize)`},
		{"target", `let flags=F::SIZE;#[cfg(target_os="windows")]let flags=flags|F::POSITION;`, `ifruntime.GOOS=="windows"{mask=(mask|StatePosition)}`},
		{"other local", `let mut flags=F::all();let name="flags";flags.remove(F::VISIBLE);`, `mask&^=StateVisible`},
		{"missing initializer", `#[cfg(target_os="windows")]let flags=F::SIZE;`, ""},
		{"bad update", `let mut flags=F::all();flags-=dynamic();`, ""},
		{"borrowed", `let mut flags=F::all();change(&mut flags);`, ""},
		{"condition", `let mut flags=F::all();flags.set(F::POSITION,enabled());`, ""},
		{"unknown value", `let flags=other::F::all();`, ""},
		{"conditional update", `let mut flags=F::all();if ok(){flags.remove(F::SIZE);}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, windowCargo, header+tc.stmt+end)
			checkWindowWarnings(t, r, tc.want == "")
			if tc.want == "" {
				if strings.Contains(main, "tauriplugin.SaveOnly(") || strings.Contains(main, "tauriplugin.StateFilename(") {
					t.Error("partially resolved layout")
				}
				return
			}
			code := strings.ReplaceAll(strings.Join(strings.Fields(main), ""), "tauriplugin.", "")
			if !strings.Contains(code, tc.want) || !strings.Contains(code, `StateFilename("local.json")`) {
				t.Errorf("missing %q in local flag setup", tc.want)
			}
			switch tc.name {
			case "target", "set", "subtract":
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
