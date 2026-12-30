package migrate

import (
	"strings"
	"testing"
)

func TestStartupEventFilters(t *testing.T) {
	source := `use tauri::EventTarget as Dest;
 const MAIN:&str="main";
 ` + desktopSetupSource(`
 state.emit_filter("tick",true,|_| false)?;
 let h=state.handle().clone();
 state.listen("select",move|e|{
   h.emit_str_filter("chosen",e.payload().to_owned(),|t|match t{
    Dest::WebviewWindow{label} => label==MAIN,
    Dest::Window{label:name} | Dest::Webview{label:name} if name!="tools" => true,
    _=>false,
   }).unwrap();
   let _=h.emit_filter("text",e.payload(),move|t:&Dest| matches!(t,Dest::App | Dest::AnyLabel{..}));
   let _=h.emit_filter("specific",e.id(),|t|*t==Dest::labeled("editor"));
   let _=h.emit_filter("exclude",(),|t|t!=&Dest::window("tools"));
   let _=h.emit_str_filter("all","true".to_string(),|t|!matches!(t,Dest::Webview{label} if label.as_str()=="tools"));
 });
 `)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`events.EmitFilter("tick", true, func(target gourirt.EventTarget) bool { return false })`,
		`events.Listen("select"`,
		`events.EmitStrFilter("chosen", event.Payload(), func(target gourirt.EventTarget) bool`,
		`if target.Kind == gourirt.TargetWebviewWindow`,
		`return target.Label == "main"`,
		`if (target.Kind == gourirt.TargetWindow || target.Kind == gourirt.TargetWebview) && target.Label != "tools"`,
		`events.EmitFilter("text", event.Payload()`,
		`target.Kind == gourirt.TargetApp || target.Kind == gourirt.TargetAnyLabel`,
		`events.EmitFilter("specific", event.ID()`,
		`target == (gourirt.EventTarget{Kind: gourirt.TargetAnyLabel, Label: "editor"})`,
		`events.EmitFilter("exclude", nil`,
		`target != (gourirt.EventTarget{Kind: gourirt.TargetWindow, Label: "tools"})`,
		`events.EmitStrFilter("all", "true"`,
		`!((target.Kind == gourirt.TargetWebview) && target.Label == "tools")`,
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q in %s (%v)", want, main, r.Warnings)
		}
		main = rest
	}
}

func TestUnknownEventFilterKeepsWholeSetupManual(t *testing.T) {
	for _, bad := range []string{
		`other`, `|t| enabled(t)`, `|_|{log();true}`,
		`|t| match t {Dest::Window{label}=>label=="x",_=>policy()}`,
		`|t| match t {Dest::Window{label}=>other=="main",_=>false}`,
		`|t| match v {Dest::Window{..}=>true,_=>false}`,
		`|t| match t {_=>true,Dest::App=>false}`,
		`|t| matches!(t,foreign::EventTarget::App)`,
		`|t| matches!(other,Dest::App)`,
		`|t| matches!(t,Dest::Window {label} if label==lookup())`,
		`|t| matches!(t,Dest::Window {label} | Dest::Webview{label:other} if label=="main")`,
		`|t| *t == Dest::webview(variable)`,
		`|t| *t != Dest::window("x") && allowed()`,
		`|t| *t == Dest::app() || t == &Dest::any()`,
		`|t:&other::EventTarget| true`,
	} {
		source := "use tauri::EventTarget as Dest;\n" + desktopSetupSource(`state.emit("start", true)?;let h=state.handle().clone();state.listen("go",move |e|{let _=h.emit_filter("out",e.payload(),`+bad+`);});`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
		if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "gourirt.EventsFor") {
			t.Errorf("incomplete migration %s: %v", bad, r.Warnings)
		}
	}
}

func TestFilteredDesktopCallbacks(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         []string
	}{
		{"application", `use tauri::{Manager, Emitter};
 fn main(){
 let app=tauri::Builder::default().build(tauri::generate_context!()).unwrap();
 app.run(move|h,event|match event{
   tauri::RunEvent::Ready=>{
     let _=h.emit_filter("ready",true,|t|matches!(t,tauri::EventTarget::App));
     if let Some(win)=h.get_webview_window("main"){
       win.emit_str_to("main","resume","true".into()).unwrap();
     }
   },_=>{}
 });
 }`, []string{`gourirt.EventsFor(app)`, `events.EmitFilter("ready", true`, `target.Kind == gourirt.TargetApp`, `gourirt.EventsFor(window)`, `events.EmitStrTo(gourirt.EventTarget{Kind: gourirt.TargetAnyLabel, Label: "main"}, "resume", "true")`}},
		{"menu", menuHandlersSource(`.on_menu_event(|app,e|{
    let _=app.emit_filter("picked",e.id().as_ref(),|t|matches!(t,tauri::EventTarget::Window{label} if label=="main"));
    app.emit_str_filter("chosen",r#"{"pick":1}"#.into(),|_|true).unwrap();
  })`), []string{`gourirt.EventsFor(app)`, `events.EmitFilter("picked", id`, `target.Label == "main"`, `events.EmitStrFilter("chosen", "{\"pick\":1}"`}},
		{"close", withWindowEvents(`.on_window_event(|w,e|{
   if let Event::CloseRequested{api,..}=e{
    api.prevent_close();
    let _=w.emit_filter("closing",w.label(),|t|*t==tauri::EventTarget::window("main"));
   }
  })`), []string{`request.PreventClose()`, `events.EmitFilter("closing", window.Label()`, `gourirt.TargetWindow`}},
		{"download", strings.Replace(downloadSetup, `view.emit("finished", success)`, `view.emit_filter("finished",success,|t|matches!(t,tauri::EventTarget::WebviewWindow{..}))`, 1), []string{`events.EmitFilter("finished", e.Success`, `target.Kind == gourirt.TargetWebviewWindow`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, tc.source)
			for _, want := range tc.want {
				if !strings.Contains(main, want) {
					t.Fatalf("missing %q: %v\n%s", want, r.Warnings, main)
				}
			}
		})
	}
}

func TestTargetedPageAndTitleEvents(t *testing.T) {
	source := `use tauri::{Manager,Emitter,EventTarget as Target};
 fn main(){tauri::Builder::default()
 .on_page_load(|v,p|{
    if let tauri::webview::PageLoadEvent::Finished=p.event(){
        let _=v.emit_filter("loaded",p.url().as_str(),|t|matches!(t,Target::App));
        let _=v.emit_to(v.label(),"ready",p.url().to_string());
    }
 })
 .setup(|state|{
   tauri::WebviewWindowBuilder::from_config(state,&state.config().app.windows[1])?
    .on_document_title_changed(|win,title|{
     win.emit_filter("picked",title,|t|*t==Target::window("preview")).unwrap();
     let _=win.emit_to(Target::App,"title",&title);
    }).build()?;
   Ok(())
 }).run(tauri::generate_context!()).unwrap();}`
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`events.EmitFilter("loaded", page.URL`, `gourirt.EmitTo(view, view.Label(), "ready", page.URL)`,
		`events.EmitFilter("picked", title`, `gourirt.EmitTo(view, gourirt.EventTarget{Kind: gourirt.TargetApp}, "title", title)`,
	} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q: %v\n%s", want, r.Warnings, main)
		}
	}
}
