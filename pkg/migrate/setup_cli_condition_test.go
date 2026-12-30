package migrate

import (
	"strings"
	"testing"
)

func TestCommandLineConditions(t *testing.T) {
	const header = `use tauri_plugin_cli::CliExt;
use tauri::Manager;
fn main(){tauri::Builder::default().plugin(tauri_plugin_cli::init()).setup(|app|{
let result=app.cli().matches()?;
let main=app.get_webview_window("main").unwrap();
if `
	const end = `{main.set_title("Selected")?;}else{main.set_title("Other")?;}app.manage(result);Ok(())}).run(tauri::generate_context!()).unwrap()}`
	for _, tc := range []struct{ name, predicate, guard string }{
		{"flag", `result.args["verbose"].value.as_bool().unwrap_or(false)`, ".Value == true"},
		{"default true", `result.args["v"].value.as_bool().unwrap_or(true)`, ".Value != false"},
		{"inverse", `!result.args["v"].value.as_bool().unwrap_or_default()`, "!(launchArg"},
		{"present", `result.args.contains_key("help")`, "if launchFound"},
		{"string", `result.args["theme"].value.as_str()==Some("dark")`, `.Value == "dark"`},
		{"null", `result.args["theme"].value.is_null()`, ".Value == nil"},
		{"repeated", `result.args["tag"].occurrences >= 2u8`, ".Occurrences >= 2"},
		{"none", `result.subcommand.is_none()`, ".Subcommand == nil"},
		{"some", `result.subcommand.is_some()`, ".Subcommand != nil"},
		{"safe bool", `result.args.get("v").and_then(|a|a.value.as_bool()).unwrap_or(false)`, ".Value == true"},
		{"safe string", `result.args.get("theme").and_then(|a| a.value.as_str()) != Some("")`, `.Value != ""`},
		{"is_some_and", `result.args.get("v").is_some_and(|a|a.occurrences > 0)`, ".Occurrences > 0"},
		{"map", `result.args.get("v").map(|n|n.occurrences == 0).unwrap_or(true)`, "!launchFound"},
		{"unrelated", `other.args["v"].value.is_null()`, ""},
		{"computed", `result.args[key()].value.is_null()`, ""},
		{"incomplete", `result.args["v"].value.is_null() && active()`, ""},
		{"closure", `result.args.get("v").and_then(|a|x.value.as_bool()).unwrap_or(false)`, ""},
		{"unsupported type", `result.args["v"].value.as_str()==Some(get_value())`, ""},
		{"bitwise", `!result.args["v"].occurrences > 0`, ""},
		{"unguarded", `result.args["v"].value.as_bool().unwrap()`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, cliStateCargo, header+tc.predicate+end)
			if tc.guard == "" {
				if strings.Contains(main, "tauriplugin.CommandLine(app)") || strings.Contains(main, `.SetTitle("Selected")`) {
					t.Fatal("partially migrated a condition")
				}
				return
			}
			g, a, b, m := strings.Index(main, tc.guard), strings.Index(main, `.SetTitle("Selected")`), strings.Index(main, `.SetTitle("Other")`), strings.Index(main, "gourirt.Manage(app, launchArgs")
			if g < 0 || a <= g || b <= a || m <= b {
				t.Fatalf("want %s and both arms in order, warnings %q", tc.guard, r.Warnings)
			}
			if strings.Contains(tc.predicate, "args[") && !strings.Contains(main, "if !launchFound") {
				t.Fatal("missing key treated as zero value")
			}
			vetGenerated(t, r.OutputDir)
		})
	}
}
