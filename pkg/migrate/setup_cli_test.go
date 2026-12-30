package migrate

import (
	"strings"
	"testing"
)

const cliStateCargo = `[package]
name="launch"
version="1.1.0"
[dependencies]
tauri-plugin-cli="=2.5.0"
`

func TestCommandLineState(t *testing.T) {
	const header = `use tauri_plugin_cli::{CliExt,Matches as Args};
use tauri::{Manager,State};
type Saved=Args;
#[tauri::command]
fn launch(saved:State<'_,Saved>){}
fn main(){tauri::Builder::default().plugin(tauri_plugin_cli::init())
 .invoke_handler(tauri::generate_handler![launch]).setup(|app|{`
	const end = `app.get_webview_window("main").unwrap().set_title("Parsed")?;Ok(())}).run(tauri::generate_context!()).unwrap()}`
	for _, tc := range []struct{ name, stmt, call string }{
		{"direct", `app.manage(app.cli().matches()?);`, `tauriplugin.CommandLine(app)`},
		{"handle", `app.handle().manage(app.handle().cli().matches().unwrap());`, `tauriplugin.CommandLine(app)`},
		{"local", `let launch=app.cli().matches().expect("startup");app.manage(launch);`, `tauriplugin.CommandLine(app)`},
		{"arguments", `let args=app.cli().matches_from(vec!["app".into(), String::from("-v"), "편집".to_owned()])?; app.manage(args);`, `tauriplugin.ParseCommandLine(app, []string{"app", "-v", "편집"})`},
		{"ok", `if let Ok(m)=app.cli().matches(){app.manage(m);}`, `tauriplugin.CommandLine(app)`},
		{"shadow", `let launch=app.cli().matches()?;let launch=make();app.manage(launch);`, ""},
		{"unknown", `app.manage(app.cli().matches_from(incoming())?);`, ""},
		{"other receiver", `app.manage(other.cli().matches()?);`, ""},
		{"unhandled result", `app.manage(app.cli().matches());`, ""},
		{"opaque mutation", `let mut parsed=app.cli().matches()?;change(&mut parsed);app.manage(parsed);`, ""},
		{"outside branch", `if let Ok(m)=app.cli().matches(){}app.manage(m);`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, cliStateCargo, header+tc.stmt+end)
			if tc.call == "" {
				if strings.Contains(main, "tauriplugin.CommandLine(app)") || strings.Contains(main, "tauriplugin.ParseCommandLine(app,") {
					t.Fatal("incomplete setup was migrated")
				}
				return
			}
			a, b, c := strings.Index(main, tc.call), strings.Index(main, "gourirt.Manage(app, launchArgs"), strings.Index(main, `.SetTitle("Parsed")`)
			if a < 0 || b <= a || c <= b {
				t.Fatalf("expected %s, registration and title in order, warnings %q", tc.call, r.Warnings)
			}
			if strings.Contains(strings.Join(r.Warnings, " "), "port Rust manage") {
				t.Fatalf("state omitted: %q", r.Warnings)
			}
			if tc.name == "ok" && !strings.Contains(main, "if launchErr") {
				t.Fatal("registration must be conditional")
			}
			vetGenerated(t, r.OutputDir)
		})
	}
}

func TestCommandLineStateScope(t *testing.T) {
	const body = `use tauri::{Manager,State};
use tauri_plugin_cli::CliExt;
#[tauri::command]
fn query(input: String, flags: State<'_, tauri_plugin_cli::Matches>){}
fn main(){tauri::Builder::default().plugin(tauri_plugin_cli::init())
 .invoke_handler(tauri::generate_handler![query])
 .setup(|app|{app.manage(app.cli().matches()?);Ok(())})
 .run(tauri::generate_context!()).unwrap()}`
	r, main := pluginApp(t, setupActionsConfig, cliStateCargo, body)
	if !strings.Contains(main, "tauriplugin.CommandLine(app)") || !strings.Contains(main, "gourirt.Manage(app, launchArgs") {
		t.Fatalf("missing startup args: %q", r.Warnings)
	}
	vetGenerated(t, r.OutputDir)
	_, without := pluginApp(t, setupActionsConfig, cliStateCargo, strings.Replace(body, ".plugin(tauri_plugin_cli::init())", "", 1))
	if strings.Contains(without, "tauriplugin.CommandLine(app)") {
		t.Fatal("unregistered CLI was called")
	}
}
