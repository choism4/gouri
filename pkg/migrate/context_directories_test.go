package migrate

import (
	"strings"
	"testing"
)

func TestDesktopContextDirectories(t *testing.T) {
	const src = `use tauri::utils::config::{AppDirectoriesOverride as Mode,AppDirectoryOverrides as Dirs};
 use std::path::PathBuf;
 fn main(){
    let mut ctx=tauri::generate_context!();
    BODY
    tauri::Builder::default()
     .invoke_handler(tauri::generate_handler![])
     .run(ctx).unwrap();
 }`
	const lhs = `ctx.config_mut().app.app_directories_override`
	const init = `ctx.config_mut().app.windows[0].title="Session".into();`
	for _, tc := range []struct {
		name, statement string
		want            []string
	}{
		{"root", lhs + `=Some(Mode::Root("$HOME/documents".into()));`, []string{"$HOME/documents"}},
		{"root alias", `let app=&mut ctx.config_mut().app;app.app_directories_override=Some(Mode::Root(PathBuf::from("$HOME/내 문서")));`, []string{"$HOME/내 문서"}},
		{"reset", lhs + `=None;`, []string{"AppDirectoriesOverride = nil"}},
		{"partial", lhs + `=Some(Mode::Directories(Dirs{config:Some("$HOME/app".into()),local_data:Some(PathBuf::from("$DATA/local")),..Default::default()}));`, []string{"localData", "$HOME/app", "$DATA/local"}},
		{"guard", `if let Ok(dir)=std::env::var("EXAMPLE_PROFILE"){` + lhs + `=Some(Mode::Root(dir.into()));}`, []string{`os.LookupEnv("EXAMPLE_PROFILE")`, "utf8.ValidString("}},
		{"reader alias", `use std::env::var as read;if let Ok(dir)=read("USER_WORKSPACE"){` + lhs + ` = Some(Mode::Root(PathBuf::from(dir)));}`, []string{`os.LookupEnv("USER_WORKSPACE")`}},
		{"foreign guard", `if let Ok(dir)=other::var("EXAMPLE_PROFILE"){` + lhs + `=Some(Mode::Root(dir.into()));}`, nil},
		{"unknown", lhs + `=Some(Mode::Root(lookup()));`, nil},
		{"extra action", `if let Ok(dir)=std::env::var("EXAMPLE_PROFILE"){log();` + lhs + `=Some(Mode::Root(dir.into()));}`, nil},
		{"other type", lhs + `=Some(other::Mode::Root("$HOME/tmp".into()));`, nil},
		{"duplicate", lhs + `=Some(Mode::Directories(Dirs{data:Some("x".into()),data:None,..Default::default()}));`, nil},
		{"conditional fallback", `if let Ok(dir)=std::env::var("EXAMPLE_PROFILE"){` + lhs + `=Some(Mode::Root(dir.into()));}else{fallback();}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, strings.Replace(src, "BODY", tc.statement+init, 1))
			warn := strings.Contains(strings.Join(r.Warnings, " "), "config_mut")
			edit := strings.Index(main, "cfg.App.AppDirectoriesOverride")
			if warn != (tc.want == nil) || (edit >= 0) == warn || strings.Contains(main, `Title = "Session"`) == warn {
				t.Fatalf("partial context edit: %v", r.Warnings)
			}
			if warn {
				return
			}
			if edit < strings.Index(main, "core.ParseConfigFS") || edit > strings.Index(main, "app.Configure(cfg)") {
				t.Fatal("directory edit in wrong phase")
			}
			for _, want := range tc.want {
				if !strings.Contains(main, want) {
					t.Errorf("missing %q", want)
				}
			}
			if tc.name == "guard" || tc.name == "partial" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
