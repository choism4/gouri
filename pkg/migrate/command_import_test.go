package migrate

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestCommandImports(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		want      bool
	}{
		{"direct", "use tauri::command; #[command] fn start() {}", true},
		{"late", "#[command] fn start() {} use tauri::command;", true},
		{"alias", "use tauri::{AppHandle, command as invoke}; #[invoke] fn start() {}", true},
		{"unrelated", "use clap::command; #[command] fn start() {}", false},
		{"renamed", "use tauri::command as invoke; #[command] fn start() {}", false},
		{"comment", "// use tauri::command;\n#[command] fn start() {}", false},
		{"test", "#[cfg(test)] use tauri::command; #[command] fn start() {}", false},
		{"local", "fn helper(){ use tauri::command; } #[command] fn start() {}", false},
		{"child", "mod inner { use tauri::command; } #[command] fn start() {}", false},
		{"parent", "use tauri::command; mod inner { #[command] fn start() {} }", false},
		{"nested", "mod inner { use tauri::command; #[command] fn start() {} }", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, cmds := ParseRustSource("lib.rs", tt.src)
			if (len(cmds) == 1) != tt.want || len(cmds) > 1 {
				t.Fatalf("got %v, want command %t", cmds, tt.want)
			}
		})
	}
	_, cmds := ParseRustSource("lib.rs", `use tauri::{AppHandle,
		command, Manager};
		#[command(rename_all = "snake_case")]
		pub async fn save(app: AppHandle, file_name: String) {}`)
	if len(cmds) != 1 || !cmds[0].IsAsync || len(cmds[0].Params) != 1 || cmds[0].Params[0].JSONName != "file_name" || len(cmds[0].InjectedParams) != 1 || cmds[0].Line != 4 {
		t.Fatalf("grouped import: %+v", cmds)
	}
}

// Tauri dispatches a plain fn on the event loop, unless its attribute
// requests async execution. The exported name controls the binding.
func TestMigratedCommandThreads(t *testing.T) {
	_, cmds := ParseRustSource("lib.rs", `
use tauri::command as invoke;
#[tauri::command] fn plain() {}
#[invoke(rename = "renamed")] fn alternate() {}
#[tauri::command] async fn worker() {}
#[invoke(async, rename = "inPool")] fn deferred() {}
#[tauri::command(rename_all = "snake_case", async)] pub fn slow() {}
`)
	want := map[string]bool{"plain": false, "renamed": false, "worker": true, "inPool": true, "slow": true}
	if len(cmds) != len(want) {
		t.Fatalf("commands: %v", cmds)
	}
	for _, cmd := range cmds {
		if async, ok := want[cmd.Name]; !ok || async != cmd.IsAsync {
			t.Errorf("%q async=%t", cmd.Name, cmd.IsAsync)
		}
	}
	got, err := generateMainGo(core.Config{}, nil, pluginCode{}, cmds)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `gourirt.WithMainThreadCommands("plain", "renamed")`) {
		t.Fatal("main thread commands do not match Tauri")
	}
}

func TestGeneratedRequestCommands(t *testing.T) {
	_, cmds := ParseRustSource("lib.rs", `
#[tauri::command] fn plain(a: Vec<u8>) {}
#[tauri::command(rename = "read")] fn alternate(r: tauri::ipc::Request<'_>) {}
#[tauri::command] async fn upload(r: ipc::Request<'_>) {}
#[tauri::command] fn typed(r: Request) {}
`)
	got, err := generateMainGo(core.Config{}, nil, pluginCode{}, cmds)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `gourirt.WithTauriRequestCommands("plain", "read", "typed", "upload")`) {
		t.Fatal("expected all bindings that call tauricmd.NewRequest under their wire names")
	}
}

// The sync/async split comes from the command declarations in Tauri
// 2.12.7's crates/tauri/src/{app,path,image,resources,menu,tray}/plugin.rs.
func TestGeneratedCoreCommandThreads(t *testing.T) {
	main, err := GenerateMainGo()
	if err != nil {
		t.Fatal(err)
	}
	_, opts, ok := strings.Cut(string(main), "gourirt.WithMainThreadCommands(")
	if !ok {
		t.Fatal("no core command thread assignments")
	}
	body, _, ok := strings.Cut(opts, ")")
	if !ok {
		t.Fatal("incomplete core command list")
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(body, ",") {
		cmd := strings.Trim(strings.TrimSpace(part), `"`)
		if cmd == "" {
			continue
		}
		if seen[cmd] {
			t.Fatalf("duplicate command %q", cmd)
		}
		seen[cmd] = true
	}
	for _, name := range []string{"app|version", "app|default_window_icon", "path|resolve", "path|resolve_external_bin", "resources|close", "image|rgba", "tray|new", "tray|set_icon_templated", "tray|set_native_icon", "tray|set_show_menu_on_right_click", "tray|show_menu", "menu|append", "menu|set_as_windows_menu_for_nsapp"} {
		if !seen["plugin:"+name] {
			t.Errorf("%s should run on the main thread", name)
		}
	}
	for _, name := range []string{"app|set_app_theme", "app|set_dock_visibility", "app|fetch_profile_identifiers", "app|remove_profile", "menu|popup", "menu|set_as_app_menu", "menu|set_as_window_menu", "event|listen", "window|create", "webview|reparent", "dialog|open"} {
		if seen["plugin:"+name] {
			t.Errorf("%s must stay asynchronous", name)
		}
	}
}

func TestCommandHandleImports(t *testing.T) {
	_, cmds := ParseRustSource("main.rs", `
	mod handles {
	    pub use tauri::{AppHandle as Shell,State,WebviewWindow,Window};
	    pub use tauri::webview::Webview;
	}
	use handles::{Shell as App,State as Managed,Webview as Page, WebviewWindow as Frame,Window as Host};
	#[derive(serde::Deserialize)]
	struct Window { caption:String }
	#[tauri::command]
	fn show(app:App, state:Managed<'_,Config>, window:Host, page:Page, frame:Frame, input:Window){}
	`)
	if len(cmds) != 1 || len(cmds[0].InjectedParams) != 5 || len(cmds[0].Params) != 1 {
		t.Fatal(cmds)
	}
	if p := cmds[0].Params[0]; p.JSONName != "input" || p.GoType != "Window" {
		t.Fatal(p)
	}
}

func TestWebviewWindowPosition(t *testing.T) {
	for _, tc := range []struct {
		params string
		index  int
	}{
		{"frame:Host", 0},
		{"view:tauri::Webview, arg:u8, frame:Whole, name:String", 1},
		{"arg:u8, frame:tauri::webview::WebviewWindow", 1},
		{"window:tauri::Window, page:tauri::Webview", -1},
		{"input:WebviewWindow", -1},
	} {
		t.Run(tc.params, func(t *testing.T) {
			structs, cmds := ParseRustSource("main.rs", `
use tauri::WebviewWindow as Whole;
type Host=Whole;
#[derive(serde::Deserialize)]
struct WebviewWindow { title:String }
#[tauri::command]
fn check(`+tc.params+`){}
`)
			if len(cmds) != 1 || cmds[0].webviewWindowIndex() != tc.index {
				t.Fatal(cmds)
			}
			if tc.index < 0 {
				return
			}
			src, _, err := generateBackendGoWithFallback("main", structs, nil, nil, cmds, false, true)
			if err != nil {
				t.Fatal(err)
			}
			before, after, ok := strings.Cut(string(src), "tauricmd.RequireWebviewWindow(ctx)")
			if !ok || !strings.Contains(before, `"github.com/choism4/gouri/pkg/ipc/tauricmd"`) || strings.Count(before, "in.Decode(") != tc.index || strings.Count(after, "in.Decode(") != len(cmds[0].Params)-tc.index || !strings.Contains(after, "backend.Check(") {
				t.Fatalf("incorrect WebviewWindow argument order:\n%s", src)
			}
		})
	}
}

func TestApplicationTypeNames(t *testing.T) {
	_, cmds := ParseRustSource("main.rs", `
	mod application {
	    #[derive(serde::Deserialize)]
	    pub struct State { title:String }
	    #[derive(serde::Deserialize)]
	    pub struct Window { title:String }
	}
	use application::State as Screen;
	#[tauri::command]
	fn show(window:tauri::Window,input:application::Window,screen:Screen,other:application::State) {}
	`)
	if len(cmds) != 1 || len(cmds[0].InjectedParams) != 1 || len(cmds[0].Params) != 3 || cmds[0].InjectedParams[0].RustName != "window" {
		t.Fatal(cmds)
	}
}

// Type aliases, imports and re-exports can all be part of the same path.
func TestCommandTypeAliases(t *testing.T) {
	s := ParseRustSourceWithOptions("lib.rs", `
	use transport::{Upload as Packet, Reply as Payload, Notify as Events};
	type Body<'a> = Packet<'a>;
	type WindowInput = Window;
	mod transport {
	    use tauri::{ipc::{Channel as Sink, JavaScriptChannelId, Request, Response}, Window as Parent};
	    pub type Upload<'a> = Request<'a>;
	    pub type Reply = Response;
	    pub type Notify = Sink<String>;
	    pub type Callback = JavaScriptChannelId;
	    pub type Host = Parent;
	}
	#[derive(serde::Deserialize)]
	struct Window { caption:String, id:transport::Callback }
	#[tauri::command] fn transfer(body: Body<'_>) -> Result<Payload, String> {}
	#[tauri::command] fn watch(host: transport::Host, events: Events, input: WindowInput) {}
	`, false)
	if len(s.Commands) != 2 || !s.Commands[0].takesRequest() || len(s.Commands[0].Params) != 0 ||
		!s.Commands[0].ReturnsIPCResponse || s.Commands[0].GoReturn != "any" {
		t.Fatalf("request/response: %+v", s.Commands)
	}
	watch := s.Commands[1]
	if len(watch.InjectedParams) != 1 || watch.InjectedParams[0].RustName != "host" ||
		len(watch.Params) != 2 || !watch.Params[0].isChannel() || watch.Params[1].GoType != "WindowInput" {
		t.Fatalf("handles and data: %+v", watch)
	}
	if got := s.Structs[0].Fields[1].GoType; got != "JavaScriptChannelId" {
		t.Fatalf("callback ID mapped to %s", got)
	}
}

func TestAliasScope(t *testing.T) {
	_, cmds := ParseRustSource("lib.rs", `
	mod ui {
		pub type Active = tauri::Window;
		#[tauri::command] fn first(input: Active) {}
	}
	mod data {
		#[derive(serde::Deserialize)]
		pub enum Window { First, Second }
		pub type Active = Window;
		#[tauri::command] fn second(input: Active, window: Window) {}
	}
	`)
	if len(cmds) != 2 || len(cmds[0].InjectedParams) != 1 || len(cmds[1].Params) != 2 {
		t.Fatalf("type resolution crossed module boundaries: %+v", cmds)
	}
}
