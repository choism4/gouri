package migrate

import (
	"bytes"
	"strings"
	"testing"
)

func TestConfigArgumentBinding(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
	use tauri::Config as Settings;
	#[tauri::command] fn roundtrip(value:Vec<Settings>)->Vec<Settings>{value}
	`, false)
	if len(scan.Commands) != 1 {
		t.Fatal(scan.Warnings)
	}
	scan.Commands[0].windowVersion = "2.8.2"
	scan.Commands[0].uuidHint = "Uuid1230"
	for visitor, hint := range map[string]string{"": "2.8.2", "Uuid": "2.8.2", "UuidBefore120": "2.8.2|UuidBefore120"} {
		scan.Commands[0].configUUIDHint = visitor
		src, _, err := generateBackendGoWithFallback("main", scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, false, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), "[]tauricmd.Config") || !strings.Contains(string(src), `in.Decode("value", "`+hint+`", &args.Value)`) {
			t.Fatalf("wrong config binding:\n%s", src)
		}
	}
}

func TestConfigArgumentSample(t *testing.T) {
	var b bytes.Buffer
	commandTestSample(&b, "cfg", "tauricmd.Config", "2.9.2|UuidBefore120")
	if got := strings.TrimSpace(b.String()); got != `cfg=tauricmd.DefaultConfig("2.9.2")` {
		t.Fatal(got)
	}
}

func TestConfigResultBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 mod api { pub use tauri::Config as Settings; }
 use api::Settings;
 #[derive(serde::Serialize)] struct Config { key: String }
 #[tauri::command] fn program(app: tauri::AppHandle)->Result<Settings, String>{todo!()}
 #[tauri::command] fn optional()->Option<tauri::utils::config::Config>{todo!()}
 #[tauri::command] fn all()->Vec<tauri_utils::config::Config>{todo!()}
 #[tauri::command] fn local()->Config{todo!()}
 `, false)
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	want := map[string]string{
		"program":  "tauricmd.Config",
		"optional": "*tauricmd.Config",
		"all":      "[]tauricmd.Config",
		"local":    "Config",
	}
	if !plan.useSequenceTypes() || len(plan.commands) != len(want) || len(plan.unresolved) != 0 {
		t.Fatalf("got %d commands, unresolved %v, warnings %v", len(plan.commands), plan.unresolved, plan.warnings)
	}
	for _, cmd := range plan.commands {
		if cmd.GoReturn != want[cmd.Name] {
			t.Errorf("%s -> %s, want %s", cmd.Name, cmd.GoReturn, want[cmd.Name])
		}
	}
}

func TestMonitorResultBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 mod common {pub use tauri::{Monitor as Screen, LogicalRect as Region};}
 use common::{Region, Screen};
 type Coordinate = i32;
 #[derive(serde::Serialize)] struct Monitor { title: String }
 #[tauri::command] fn here(w: tauri::Window)->Result<Option<Screen>,String>{todo!()}
 #[tauri::command] fn all()->Vec<tauri::window::Monitor>{todo!()}
 #[tauri::command] fn local()->Monitor{todo!()}
 #[tauri::command] fn rect()->tauri::Rect{todo!()}
 #[tauri::command] fn area()->Vec<Region<f64, std::primitive::f32>>{todo!()}
 #[tauri::command] fn work()->tauri::PhysicalRect<Coordinate,u32>{todo!()}
 `, false)
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	if !plan.useSequenceTypes() {
		t.Fatal("generated code would omit the tauricmd import")
	}
	want := map[string]string{
		"here":  "*tauricmd.Monitor",
		"all":   "[]tauricmd.Monitor",
		"local": "Monitor",
		"rect":  "tauricmd.Rect",
		"area":  "[]tauricmd.LogicalRect[float64, float32]",
		"work":  "tauricmd.PhysicalRect[int32, uint32]",
	}
	if len(plan.commands) != len(want) || len(plan.unresolved) != 0 {
		t.Errorf("got %d commands, unresolved %v, warnings %v", len(plan.commands), plan.unresolved, plan.warnings)
	}
	for _, cmd := range plan.commands {
		if cmd.GoReturn != want[cmd.Name] {
			t.Errorf("%s -> %s, want %s", cmd.Name, cmd.GoReturn, want[cmd.Name])
		}
	}
	for _, path := range []string{"dpi::PhysicalRect", "crate::Rect", "tauri::other::Monitor"} {
		if got := tauriWindowName(path); got != "" {
			t.Errorf("claimed %s as %s", path, got)
		}
	}
	for _, ty := range []string{"tauri::LogicalRect<i32>", "tauri::PhysicalRect<usize, u32>", "tauri::PhysicalRect<i32,u32,u8>"} {
		if got := windowBinding(ty, nil); got != "any" {
			t.Errorf("%s -> %s", ty, got)
		}
	}
}

func TestNativeBindingReexports(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 mod shared {
   pub use tauri::{Position as Point, PhysicalPosition as DevicePoint, LogicalSize as Extent, WebviewUrl as Page, Theme as Mode};
   pub use tauri::window::{Effect,Color};
   pub use tauri::path::{BaseDirectory as Root,SafePathBuf as Safe};
   pub use std::collections::BTreeMap as Lookup;
   pub use std::primitive::u16 as Port;
   pub use std::net::IpAddr as Host;
 }
 use shared::{Point,DevicePoint,Mode,Page,Root,Host};
 type Px=i32;
 type Width=f64;
 type Map=shared::Lookup<shared::Port,Host>;
 #[derive(serde::Serialize,serde::Deserialize)]
 struct Size { label:String }
 #[tauri::command] fn point(v: Point)->Point{v}
 #[tauri::command] fn pixel(v: DevicePoint<Px>)->DevicePoint<Px>{v}
 #[tauri::command] fn dims(v: Vec<shared::Extent<Width>>)->Vec<shared::Extent<Width>>{v}
 #[tauri::command] fn page(v: Page)->Page{v}
 #[tauri::command] fn base(v: Root)->Root{v}
 #[tauri::command] fn path(v: Option<shared::Safe>)->Option<shared::Safe>{v}
 #[tauri::command] fn theme(v: Mode)->Mode{v}
 #[tauri::command] fn tint(v: shared::Color)->shared::Color{v}
 #[tauri::command] fn effect(v: shared::Effect)->shared::Effect{v}
 #[tauri::command] fn windows(v: Map)->Map{v}
 #[tauri::command] fn sizes(v: Size)->Size{v}
 #[tauri::command] fn ids(v: shared::Lookup<tauri::ResourceId,tauri::EventId>)->shared::Lookup<tauri::ResourceId,tauri::EventId>{v}
 #[tauri::command] fn widths(v: Vec<tauri::LogicalUnit<u8>>)->Vec<tauri::LogicalUnit<u8>>{v}
 `, false)
	for i := range scan.Commands {
		scan.Commands[i].colorHint, scan.Commands[i].classicEffects = windowVisitors("2.0.2")
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	want := map[string][2]string{
		"point":   {"tauricmd.Position", ""},
		"pixel":   {"tauricmd.PhysicalPosition[int32]", ""},
		"dims":    {"[]tauricmd.LogicalSize[float64]", ""},
		"page":    {"string", "WebviewUrl"},
		"base":    {"tauricmd.BaseDirectory", ""},
		"path":    {"*string", "SafePathBuf"},
		"theme":   {"string", "Theme"},
		"tint":    {"tauricmd.Color", "ColorTuple"},
		"effect":  {"string", "ClassicWindowEffect"},
		"windows": {"Map", "u16:IpAddr"},
		"sizes":   {"Size", ""},
		"ids":     {"tauricmd.BTreeMap[uint,uint]", "u32:u32"},
		"widths":  {"tauricmd.Bytes", ""},
	}
	if !plan.useSequenceTypes() || len(plan.commands) != len(want) || len(plan.unresolved) > 0 {
		t.Fatalf("commands %d, unresolved %v, warnings %v", len(plan.commands), plan.unresolved, plan.warnings)
	}
	for _, c := range plan.commands {
		p := c.Params[0]
		expected := want[c.Name]
		hint := plan.scalarHint(p.RustType, p.GoType)
		if p.GoType != expected[0] || c.GoReturn != expected[0] || hint != expected[1] {
			t.Errorf("%s: %s => %s -> %s, hint %q, want %v", c.Name, p.RustType, p.GoType, c.GoReturn, hint, expected)
		}
	}
}

func TestWindowBindingPixelWidths(t *testing.T) {
	for _, base := range []string{"PhysicalSize", "LogicalSize", "PhysicalPosition", "LogicalPosition", "PhysicalUnit", "LogicalUnit"} {
		for r, g := range map[string]string{"i8": "int8", "i16": "int16", "i32": "int32", "u8": "uint8", "u16": "uint16", "u32": "uint32", "f32": "float32", "f64": "float64"} {
			for _, prefix := range []string{"tauri::", "dpi::", "tauri_runtime::dpi::"} {
				name := prefix + base + "<" + r + ">"
				want := "tauricmd." + base + "[" + g + "]"
				if strings.HasSuffix(base, "Unit") {
					want = g
				}
				if got := windowBinding(name, nil); got != want {
					t.Errorf("%s: %q, want %q", name, got, want)
				}
			}
		}
	}
	for _, tc := range []struct {
		version, hint string
		classic       bool
	}{
		{"2.0.2", "ColorTuple", true}, {"2.1.0", "ColorRadix", true}, {"2.9.4", "ColorRadix", true},
		{"2.10.0", "ColorRadix", false}, {"2.10.2", "ColorRadix", false}, {"2.10.3", "", false}, {"", "", false},
	} {
		if hint, classic := windowVisitors(tc.version); hint != tc.hint || classic != tc.classic {
			t.Errorf("%s: %s, %v", tc.version, hint, classic)
		}
	}
}

func TestNativeBindingGlobAndShadow(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 use tauri::*;
 #[derive(serde::Serialize,serde::Deserialize)]
 struct Position{x:u8}
 #[tauri::command] fn local(v: Position)->Position{v}
 #[tauri::command] fn win(v: Size)->Size{v}
 #[tauri::command] fn old(v: EventTarget)->EventTarget{v}
 mod common { pub use tauri as desktop; }
 #[tauri::command] fn other(v: common::desktop::Position)->common::desktop::Position{v}
 `, false)
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	if !plan.useSequenceTypes() || len(plan.commands) != 4 {
		t.Fatal(scan.Warnings, plan.unresolved)
	}
	for _, c := range plan.commands {
		want := map[string]string{"local": "Position", "win": "tauricmd.Size", "old": "tauricmd.EventTarget", "other": "tauricmd.Position"}[c.Name]
		if c.GoReturn != want || c.Params[0].GoType != want {
			t.Errorf("%s: %s -> %s, want %s", c.Name, c.Params[0].GoType, c.GoReturn, want)
		}
	}
}

func TestVisualCommandBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        mod shared {
            pub use tauri::utils::config::WindowEffectsConfig as Effects;
            pub use tauri::image::JsImage as Bitmap;
            pub use tauri::window::{ProgressBarStatus as Phase,ProgressBarState as Task};
        }
        use shared::{Bitmap,Effects};
        #[tauri::command] fn load(v:Option<Bitmap>){}
        #[tauri::command] fn phase(v:shared::Phase){}
        #[tauri::command] fn task(v:shared::Task){}
        #[tauri::command] fn effects(v:Vec<Effects>)->Vec<Effects>{v}
    `, false)
	for _, tc := range []struct{ version, typ, hint string }{
		{"2.0.2", "[]tauricmd.ClassicWindowEffectsConfig", "ColorTuple"},
		{"2.9.0", "[]tauricmd.ClassicWindowEffectsConfig", "ColorRadix"},
		{"2.10.2", "[]tauricmd.WindowEffectsConfig", "ColorRadix"},
		{"2.10.3", "[]tauricmd.WindowEffectsConfig", ""},
	} {
		for i := range scan.Commands {
			scan.Commands[i].colorHint, scan.Commands[i].classicEffects = windowVisitors(tc.version)
		}
		p := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
		want := map[string][2]string{"load": {"*tauricmd.JSImage", ""}, "phase": {"string", "ProgressBarStatus"}, "task": {"tauricmd.ProgressBarState", ""}, "effects": {tc.typ, tc.hint}}
		if !p.useSequenceTypes() || len(p.commands) != len(want) || len(p.unresolved) != 0 {
			t.Fatalf("%s: %v", tc.version, p.warnings)
		}
		for _, c := range p.commands {
			f := c.Params[0]
			got := [2]string{f.GoType, p.scalarHint(f.RustType, f.GoType)}
			if got != want[c.Name] || c.Name == "effects" && c.GoReturn != tc.typ {
				t.Errorf("%s %s: input %v, return %s, want %v", tc.version, c.Name, got, c.GoReturn, want[c.Name])
			}
		}
	}
}

func TestVersionedWindowConfigArgument(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        mod api { pub use tauri::utils::config::WindowConfig as Options; }
        use api::Options;
        #[tauri::command] fn open(options: Options) -> Options { options }
        #[derive(serde::Deserialize,serde::Serialize)]
        struct OptionsList { entries: Vec<api::Options> }
    `, false)
	if len(scan.Commands) != 1 {
		t.Fatal(scan.Warnings)
	}
	for _, tc := range []struct{ utils, core, version string }{
		{"2.9.2", "2.11.2", "2.9.2"},
		{"2.10.3", "2.12.7", "2.10.3"},
		{"2.11.1", "2.13.1", "2.11.1"},
		{"", "2.13.1", "2.11.0"},
		{"", "2.12.7", ""},
	} {
		version := windowVisitorVersion(tc.utils, tc.core)
		if version != tc.version {
			t.Errorf("%v: %q", tc, version)
		}
		scan.Commands[0].windowVersion = version
		src, _, err := generateBackendGoWithFallback("main", scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, false, true)
		if err != nil {
			t.Fatal(err)
		}
		s := string(src)
		if !strings.Contains(s, "Options tauricmd.WindowConfig") || !strings.Contains(s, "[]tauricmd.WindowConfig") || !strings.Contains(s, `in.Decode("options", "`+tc.version+`", &args.Options)`) {
			t.Fatalf("missing binding %q: %s", tc.version, s)
		}
		if tc.version != "" && strings.Count(s, `tauriInt:"`+tc.version+`"`) != 2 {
			t.Fatalf("lost argument or record hint for %v", tc)
		}
	}
}

func TestConfigSectionBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
	mod types {pub use tauri::utils::config::{AppConfig as Application,BuildConfig,BundleConfig,SecurityConfig};}
	use types::{Application,BuildConfig,BundleConfig,SecurityConfig};
	#[derive(serde::Deserialize,serde::Serialize)] struct AppConfig { name: String }
	#[tauri::command] fn sections(app: Application, build: BuildConfig, bundle: Option<BundleConfig>, security: SecurityConfig, extras: Vec<tauri_utils::config::PluginConfig>, local: AppConfig) -> BuildConfig { build }
	`, false)
	if len(scan.Commands) != 1 {
		t.Fatal(scan.Warnings)
	}
	scan.Commands[0].windowVersion = "2.9.2"
	scan.Commands[0].configUUIDHint = "UuidBefore120"
	src, _, err := generateBackendGoWithFallback("main", scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"tauricmd.AppConfig", "tauricmd.BuildConfig", "*tauricmd.BundleConfig", "tauricmd.SecurityConfig", "[]tauricmd.PluginConfig", `in.Decode("bundle", "2.9.2|UuidBefore120"`, `in.Decode("app", "2.9.2"`, `in.Decode("local", ""`} {
		if !strings.Contains(string(src), s) {
			t.Errorf("missing %s in binding:\n%s", s, src)
		}
	}
}
