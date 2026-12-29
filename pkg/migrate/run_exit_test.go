package migrate

import (
	"strings"
	"testing"
)

func TestDesktopRunExitStatus(t *testing.T) {
	const builder = `tauri::Builder::default().setup(|app|{app.get_webview_window("main").unwrap().set_title("Built")?;Ok(())}).build(tauri::generate_context!()).expect("build app")`
	const callback = `|a,e|if let tauri::RunEvent::Ready=e {if let Some(w)=a.get_webview_window("main"){w.set_title("Ready") .unwrap();}}`
	for _, tc := range []struct {
		name, code   string
		exit, manual bool
	}{
		{"local", `let app=BUILD; let status=app.run_return(CB); std::process::exit(status);`, true, false},
		{"typed", `let app=BUILD;let status: i32 = app.run_return(CB);std::process::exit(status);`, true, false},
		{"chained", `let status=BUILD.run_return(CB); std::process::exit(status)`, true, false},
		{"nested", `let app=BUILD;std::process::exit(app.run_return(CB));`, true, false},
		{"inline", `std::process::exit(BUILD.run_return(CB))`, true, false},
		{"import", `use std::process::exit as quit;let a=BUILD;let rc=a.run_return(CB);quit(rc,);`, true, false},
		{"discard", `let app=BUILD; let _=app.run_return(CB);`, false, false},
		{"discard inline", `let _=BUILD.run_return(CB);`, false, false},
		{"dropped variable", `let _code=BUILD.run_return(CB);`, false, false},
		{"wrong status", `let status=BUILD.run_return(CB); std::process::exit(other);`, false, true},
		{"modified status", `let app=BUILD;let status=app.run_return(CB);std::process::exit(status+1);`, false, true},
		{"custom function", `let app=BUILD;other::exit(app.run_return(CB));`, false, true},
		{"unknown side effect", `let app=BUILD;let status=app.run_return(CB);save();std::process::exit(status);`, false, true},
		{"unrelated receiver", `let app=BUILD;std::process::exit(other.run_return(CB));`, false, true},
		{"shadow", `use std::process::exit as quit; let quit=custom;let app=BUILD; quit(app.run_return(CB));`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "use tauri::Manager; fn main(){" + strings.NewReplacer("BUILD", builder, "CB", callback).Replace(tc.code) + "}"
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
			warns := strings.Contains(strings.Join(r.Warnings, " "), "WithRunEvent")
			if warns != tc.manual || strings.Contains(main, "gourirt.WithRunEvent(") == tc.manual || strings.Contains(main, "os.Exit(int(appStatus))") != tc.exit {
				t.Fatalf("exit or callback mismatch %s: %v", tc.code, r.Warnings)
			}
			if tc.manual {
				return
			}
			for _, want := range []string{`.SetTitle("Built")`, `.SetTitle("Ready")`, `gourirt.RunReturn(app)`} {
				if !strings.Contains(main, want) {
					t.Errorf("missing %q, warnings %v", want, r.Warnings)
				}
			}
			if tc.name == "local" || tc.name == "discard" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
