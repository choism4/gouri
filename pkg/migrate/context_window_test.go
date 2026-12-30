package migrate

import (
	"strings"
	"testing"
)

func TestDesktopContextWindows(t *testing.T) {
	const source = `use tauri::Manager;
 const WIDTH:f64=612.25;
 const TITLE:&str="Final";
 fn main(){
    let mut ctx=tauri::generate_context!();
    BODY
    tauri::Builder::default()
      .setup(|a|{a.get_webview_window("main").unwrap().set_title("Later")?;Ok(())})
      .run(ctx).expect("failed");
 }`
	const start = `ctx.config_mut().app.windows[0].title="Start".into();`
	for _, tc := range []struct {
		name, code string
		want       []string
	}{
		{"literal", start, []string{`Title = "Start"`}},
		{"aliases", `let cfg=ctx.config_mut();
      let app=&mut cfg.app;
      let win=&mut app.windows[0];
      win.title=TITLE.into();
      win.width=WIDTH; win.resizable=false;
      win.height=412.;win.min_width=Some(455.5);win.max_height=None;
      app.windows[1].title="Next".to_owned();
      app.windows[1].visible=false;`,
			[]string{`Title = "Final"`, "612.25", "Resizable = false", "455.5", "MaxHeight = nil", "cfg.App.Windows[1]", `Title = "Next"`, "Visible = &"}},
		{"ordering", start + `ctx.config_mut().app.windows[0].title="Second".into();`, []string{`Title = "Start"`, `Title = "Second"`}},
		{"flags", `let w=&mut ctx.config_mut().app.windows[0];
                w.center=true;w.focus=true;w.focusable=false;w.fullscreen=false;w.maximized=false;
                w.skip_taskbar=true;w.visible_on_all_workspaces=true;w.closable=false;
                w.always_on_top=false;w.always_on_bottom=false;w.decorations=true;
                w.minimizable=true;w.maximizable=true;w.content_protected=false;w.shadow=true;
                w.hidden_title=true;w.transparent=false;w.drag_drop_enabled=true;
                w.create=true;w.incognito=true;w.accept_first_mouse=true;w.x=Some(-10.);w.y=None;`,
			[]string{"Center = true", "VisibleOnAllWorkspaces = true", "Closable = &", "DragDropEnabled = &", "Y = nil"}},
		{"optional first", start + `if let Some(w)=ctx.config_mut().app.windows.first_mut(){w.title="Front".into();w.width=822.;w.height=510.;}`, []string{`Title = "Start"`, "if len(cfg.App.Windows) > 0", "&cfg.App.Windows[0]", `Title = "Front"`, "822", "510"}},
		{"optional next", `let cfg=ctx.config_mut();if let Some(win)=cfg.app.windows.get_mut(1_usize) {win.title="Child".into();win.resizable=false}` + start, []string{"if len(cfg.App.Windows) > 1", "&cfg.App.Windows[1]", `Title = "Child"`, `Title = "Start"`}},
		{"optional last", `let list=&mut ctx.config_mut().app.windows; if let Some(w)=list.last_mut(){w.title="Notes".into();}`, []string{"if len(cfg.App.Windows) > 0", "&cfg.App.Windows[len(cfg.App.Windows)-1]", `Title = "Notes"`}},
		{"optional label", `let app=&mut ctx.config_mut().app;
         if let Some(active)=app.windows.iter_mut()
             .find(|item| item.label=="secondary") {
              active.title="Tools".into();active.min_width=Some(440.);
         }`, []string{"range cfg.App.Windows", `window.Label != "secondary"`, `Title = "Tools"`, "440", "break"}},
		{"reversed label", `if let Some(win)=ctx.config_mut().app.windows.iter_mut().find(|view| "notes" == view.label){win.title="Notes".into();}`, []string{`window.Label != "notes"`, `Title = "Notes"`}},
		{"other search", start + `if let Some(w)=ctx.config_mut().app.windows.iter_mut().find(|it| other.label == "main"){w.title="First".into();}`, nil},
		{"predicate", start + `if let Some(w)=ctx.config_mut().app.windows.iter_mut().find(|it| it.label != "main"){w.title="First".into();}`, nil},
		{"fallback branch", start + `if let Some(w)=ctx.config_mut().app.windows.get_mut(0){w.visible=false;} else { recover(); }`, nil},
		{"side effect", start + `if let Some(w)=ctx.config_mut().app.windows.first_mut(){w.title="Notes".into();launch(w);}`, nil},
		{"wrong receiver", start + `if let Some(w)=ctx.config_mut().app.windows.first_mut(){other.title="Notes".into();}`, nil},
		{"dynamic slot", start + `if let Some(w)=ctx.config_mut().app.windows.get_mut(which){w.visible=false;}`, nil},
		{"unsupported guarded field", start + `if let Some(w)=ctx.config_mut().app.windows.first_mut(){w.title=get_title();}`, nil},
		{"unknown value", start + `ctx.config_mut().app.windows[0].title=calculate();`, nil},
		{"unknown index", start + `ctx.config_mut().app.windows[index].visible=true;`, nil},
		{"unknown setting", start + `ctx.config_mut().app.security.csp=None;`, nil},
		{"mutable escape", start + `prepare(&mut ctx);`, nil},
		{"alias escape", start + `let cfg=ctx.config_mut();prepare(cfg);`, nil},
		{"conditional", start + `if show {ctx.config_mut().app.windows[0].visible=true;}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, strings.Replace(source, "BODY", tc.code, 1))
			warns := strings.Contains(strings.Join(r.Warnings, " "), "config_mut")
			if tc.want == nil {
				if !warns || strings.Contains(main, `Title = "Start"`) {
					t.Fatalf("partial context port: %v", r.Warnings)
				}
				return
			}
			pos := strings.Index(main, "core.ParseConfigFS(")
			for _, s := range append(tc.want, "app.Configure(cfg)", `.SetTitle("Later")`) {
				if s == `.SetTitle("Later")` {
					pos = 0
				}
				i := strings.Index(main[pos:], s)
				if i < 0 || warns {
					t.Fatalf("order or missing %q: %v", s, r.Warnings)
				}
				pos += i + len(s)
			}
			if tc.name == "aliases" || tc.name == "flags" || tc.name == "optional label" || tc.name == "optional first" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
