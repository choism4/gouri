package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withWindowEvents(body string) string {
	return `use tauri::{WindowEvent as Event, Manager, WebviewWindowBuilder as View};
fn main(){tauri::Builder::default()` + body + `.run(tauri::generate_context!()).unwrap();}`
}

func TestMigrateCloseRequests(t *testing.T) {
	src := withWindowEvents(`.on_window_event(move |win, e|{
    if let Event::CloseRequested { api: close, .. }=e {
      if win.label()=="panel" {
        close.prevent_close();
        win.set_title("Waiting").unwrap();
        let _=win.hide();
      }
    }
 }).setup(|app| {
    let panel=View::from_config(app,&app.config().app.windows[1])?.build()?;
    panel.on_window_event(move |event|{
       if let tauri::WindowEvent::CloseRequested{api,..}=event { api.prevent_close(); }
    });
    Ok(())
 }).on_window_event(|other,evt| match evt {
     tauri::WindowEvent::CloseRequested { .. } => { let _=other.set_title("Done"); }
     _ => {}
 })`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	for _, want := range []string{
		`gourirt.WithOnWindowEvent(func(window gourirt.EventWindow, event gourirt.WindowEvent)`,
		`request, ok := event.(gourirt.WindowEventCloseRequested)`,
		`window.Label() == "panel"`,
		`request.PreventClose()`,
		`window.SetTitle("Waiting")`,
		`_ = window.Hide()`,
		`gourirt.WithOnWindowEvent(func(window gourirt.EventWindow, event gourirt.WindowEvent)`,
		`_, ok := event.(gourirt.WindowEventCloseRequested)`,
		`_ = window.SetTitle("Done")`,
		`gourirt.WithSlimSetup(`, `.OnWindowEvent(func(event gourirt.WindowEvent)`, `request.PreventClose()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	if strings.Contains(strings.Join(r.Warnings, " "), "on_window_event") {
		t.Fatal(r.Warnings)
	}
	vetGenerated(t, r.OutputDir)
}

func TestMigrateCloseRequestsRejectsPartialHandler(t *testing.T) {
	const recognized = `.on_window_event(|_,e| { if let Event::CloseRequested{api,..}=e {api.prevent_close();} })`
	for _, body := range []string{
		`.on_window_event(custom_handler)`,
		`.on_window_event(|w,e| if let other::WindowEvent::CloseRequested{api,..}=e {api.prevent_close();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=other {api.prevent_close();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {api.prevent_close(); custom();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {other.prevent_close();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {other.hide().unwrap();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {api.prevent_close();}else{notify();})`,
		`.on_window_event(|w,e| match e { Event::CloseRequested{api,..}=>{api.prevent_close();} _=>notify() })`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {if can_hide(){let _=w.hide();}})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {if w.label()==custom(){let _=w.hide();}})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {w.set_title(dynamic()).unwrap();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {w.reload().unwrap();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {if w.label()=="main"{let _=w.hide();} api.prevent_close();})`,
		`.on_window_event(|w,e| if let Event::CloseRequested{api,..}=e {let x=w.hide();})`,
	} {
		t.Run(body, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, withWindowEvents(recognized+body))
			if strings.Contains(main, "gourirt.WithOnWindowEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_window_event") {
				t.Fatalf("partial callback or missing warning: %v", r.Warnings)
			}
		})
	}
}

func TestBoundCloseHandlersRetainWindow(t *testing.T) {
	src := desktopSetupSource(`let p=state.get_webview_window("main").unwrap();
let copy=p.clone();
let alias=copy.clone();
if let Some(child)=state.get_webview_window("tools") {
  let saved=child.clone();
  child.on_window_event(move |evt|{
    if saved.label()=="tools" {
      if let tauri::WindowEvent::CloseRequested {api,..} = evt {
        api.prevent_close();
        let _=alias.set_title("Background");
        saved.hide().expect("hide");
      }
    }
  });
}
let saved=state.get_webview_window("main").unwrap();
saved.show()?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	for _, want := range []string{
		`window1, ok := gourirt.GetWebviewWindow(app, "main")`,
		`window4, ok := gourirt.GetWebviewWindow(app, "tools")`,
		`window4.OnWindowEvent(func(event gourirt.WindowEvent)`,
		`window4.Label() == "tools"`, `request.PreventClose()`,
		`_ = window1.SetTitle("Background")`, `window4.Hide()`,
		`gourirt.GetWebviewWindow(app, "main")`, `.Show()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestBoundEventRejectsUnknownCaptures(t *testing.T) {
	for _, body := range []string{
		`let copy=other.clone();`,
		`let copy=w.clone(dynamic());`,
		`let copy=w.clone().refresh();`,
		`let copy=w.clone(); w.on_window_event(move |evt| if let tauri::WindowEvent::CloseRequested{api,..}=evt{api.prevent_close(); missing.hide().ok();});`,
		`let copy=w.clone(); w.on_window_event(move |copy| if let tauri::WindowEvent::CloseRequested{api,..}=copy{api.prevent_close(); copy.hide().ok();});`,
		`let copy=w.clone(); w.on_window_event(move |evt| if let tauri::WindowEvent::CloseRequested{api:copy,..}=evt{copy.prevent_close(); copy.hide().ok();});`,
		`if let Some(child)=state.get_webview_window("tools"){ let saved=child.clone(); } w.on_window_event(move |e| if let tauri::WindowEvent::CloseRequested{api,..}=e{api.prevent_close(); let _=saved.hide();});`,
	} {
		t.Run(body, func(t *testing.T) {
			src := desktopSetupSource(`let w=state.get_webview_window("main").unwrap();` + body)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
				t.Fatal(r.Warnings)
			}
		})
	}
}

func TestWindowEventMigrationPreservesEditedMain(t *testing.T) {
	src := withWindowEvents(`.on_window_event(|_,evt| if let Event::CloseRequested {api,..}=evt {api.prevent_close();})`)
	report, original := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	if !strings.Contains(original, "gourirt.WithOnWindowEvent(") {
		t.Fatal(report.Warnings)
	}
	file := filepath.Join(report.OutputDir, "main.go")
	edited := original + "\n// Application-specific changes\n"
	if err := os.WriteFile(file, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := Run(Options{SourcePath: filepath.Dir(report.OutputDir), OutputDir: report.OutputDir})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != edited || !strings.Contains(strings.Join(next.Warnings, " "), "on_window_event") {
		t.Fatalf("edited handler not preserved or missing notice: %v, %v", err, next.Warnings)
	}
}

func TestMigrateWindowEventMatch(t *testing.T) {
	src := withWindowEvents(`.on_window_event(|w,e|{
	if w.label()=="main"{
		match e{
			Event::Focused(true)=>{w.set_title("Active").unwrap();}
			Event::Focused(focused)=>{let _=w.emit("focus",*focused);}
			Event::Moved(pos)=>{let _=w.emit("position",pos);}
			Event::Resized(size)=>{let _=w.emit_to(w.label(),"size",&size);}
			Event::ScaleFactorChanged{scale_factor:factor,new_inner_size,..}=>{
				let _=w.emit("scale",factor);
				let _=w.emit("inner",new_inner_size);
			}
			Event::ThemeChanged(theme)=>{let _=w.emit("theme",theme);}
			Event::Destroyed=>{let _=w.emit("closed",w.label());}
			Event::CloseRequested{api,..}=>{
				api.prevent_close();
				w.emit_to("main","asked",w.label()).unwrap();
			}
			_=>{}
		}
	}
	})`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	for _, want := range []string{
		`WithOnWindowEvent(`, `window.Label() == "main"`, `request.Focused == true`,
		`window.SetTitle("Active")`, `events.Emit("focus", request.Focused)`,
		`events.Emit("position", request.Position)`, `gourirt.EmitTo(events, window.Label(), "size", request.Size)`,
		`events.Emit("scale", request.ScaleFactor)`, `events.Emit("inner", request.NewInnerSize)`,
		`events.Emit("theme", request.Theme)`, `events.Emit("closed", window.Label())`,
		`request.PreventClose()`, `gourirt.EmitTo(events, "main", "asked", window.Label())`,
	} {
		var found bool
		_, main, found = strings.Cut(main, want)
		if !found {
			t.Fatalf("missing %q in %s, %v", want, main, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestMigrateDropHandlers(t *testing.T) {
	src := `use tauri::{DragDropEvent as Drag, WebviewEvent as ViewEvent, Emitter};` +
		withWindowEvents(`.on_window_event(|w,e|if let Event::DragDrop(Drag::Drop{paths,..})=e{
		w.emit("window-drop",paths).unwrap();
	})
	.on_webview_event(|v,e|match e {
		ViewEvent::DragDrop(Drag::Enter{paths,..})=>{let _=v.emit("enter",paths);}
		ViewEvent::DragDrop(Drag::Over{position,..})=>{let _=v.emit("over",position);}
		ViewEvent::DragDrop(Drag::Drop{paths:files,position:point,..})=>{
			let _=v.emit_to(v.label(),"drop",files.clone());
			let _=v.emit("at",point);
			v.window().set_title("Dropped").unwrap();
		}
		ViewEvent::DragDrop(Drag::Leave)=>{let _=v.emit("left",());}
		_=>{}
	})
	.on_webview_event(|v,e| if let ViewEvent::DragDrop(_)=e {let _=v.emit("any",v.label());})`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	if strings.Contains(strings.Join(r.Warnings, " "), "webview callbacks") || strings.Count(main, "WithOnWebviewEvent(") != 2 {
		t.Fatal(r.Warnings, main)
	}
	for _, want := range []string{
		`event.(gourirt.WebviewEventDragDrop)`, `request.Event.(gourirt.DragDropEventEnter)`,
		`events.Emit("enter", drop.Paths)`, `events.Emit("over", drop.Position)`,
		`gourirt.EmitTo(events, window.Label(), "drop", drop.Paths)`, `events.Emit("at", drop.Position)`,
		`window.Window().SetTitle("Dropped")`, `events.Emit("left", nil)`, `events.Emit("any", window.Label())`,
		`event.(gourirt.WindowEventDragDrop)`, `events.Emit("window-drop", drop.Paths)`,
	} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q in %s, %v", want, main, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestMigrateEventPartialMatchStaysManual(t *testing.T) {
	for _, arm := range []string{
		`Event::Focused(active) if *active => { w.hide().unwrap(); }`,
		`Event::Moved(pos) => { custom(pos); }`,
		`Event::Resized(size) => { w.emit("resize", size.width + 1).unwrap(); }`,
		`Event::Resized(w) => { w.emit("shadow", w).unwrap(); }`,
		`app::Event::Destroyed => { w.emit("closed",true).unwrap(); }`,
		`Event::ScaleFactorChanged{scale_factor:0.5,..} => { w.hide().unwrap(); }`,
		`Event::DragDrop(other::DragDropEvent::Drop{..}) => { w.show().unwrap(); }`,
		`Event::DragDrop(tauri::DragDropEvent::Drop{paths,..}) => { w.emit("drop",unknown).unwrap(); }`,
	} {
		src := withWindowEvents(`.on_window_event(|w,e|match e {
			Event::CloseRequested{api,..}=>{api.prevent_close();}
			` + arm + `
			_=>{}
		})`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
		if strings.Contains(main, "WithOnWindowEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_window_event") {
			t.Fatal(arm, main, r.Warnings)
		}
	}
	src := withWindowEvents(`.on_webview_event(|v,e|if let tauri::WebviewEvent::DragDrop(_)=e{let _=v.emit("any",());})
	.on_webview_event(|v,e|custom(v,e))
	.on_window_event(|w,e|if let Event::Focused(false)=e{let _=w.hide();})`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	if strings.Contains(main, "WithOnWebviewEvent(") || !strings.Contains(main, "WithOnWindowEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "webview callbacks") {
		t.Fatal(r.Warnings, main)
	}
}

func TestNativeWindowAndChildListeners(t *testing.T) {
	src := `use tauri::{Emitter, WindowEvent as WE, WebviewEvent as VE, DragDropEvent as D, Theme};
` + desktopSetupSource(`
let owner=state.get_window("frame").unwrap();
owner.set_theme(Some(Theme::Dark))?;
let copy=owner.clone();
owner.on_window_event(move |e| if let WE::CloseRequested {api,..}=e {
    api.prevent_close();
    let _=copy.hide();
    let _=copy.emit("hidden",copy.label());
});
let field=state.get_webview("search").unwrap();
let copy=field.clone();
field.on_webview_event(move |e| match e {
    VE::DragDrop(D::Drop{paths,..})=>{
        let _=copy.emit_to(copy.label(),"drop",paths);
        copy.window().set_title("Received").unwrap();
    }
    _=>{}
});
let main=state.get_webview_window("main").unwrap();
let view=main.clone();
main.on_webview_event(move |e| if let VE::DragDrop(D::Leave)=e {
    let _=view.emit("left",());
});
owner.set_theme(None)?;
`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	for _, warning := range r.Warnings {
		if strings.Contains(warning, "WithSetup") || strings.Contains(warning, "webview callbacks") || strings.Contains(warning, "on_window_event") {
			t.Fatalf("unsupported callback: %v", r.Warnings)
		}
	}
	for _, want := range []string{
		`window1, ok := gourirt.GetWindow(app, "frame")`,
		`window1.SetTheme(gourirt.Some(gourirt.ThemeDark))`,
		`window1.OnWindowEvent(func(event gourirt.WindowEvent)`,
		`request.PreventClose()`, `window1.Hide()`, `events.Emit("hidden", window1.Label())`,
		`gourirt.GetWebview(app, "search")`,
		`window5.OnWebviewEvent(func(event gourirt.WebviewEvent)`,
		`gourirt.EmitTo(events, window5.Label(), "drop", drop.Paths)`,
		`window5.Window().SetTitle("Received")`,
		`GetWebviewWindow(app, "main")`,
		`window8.OnWebviewEvent(func(event gourirt.WebviewEvent)`,
		`events.Emit("left", nil)`, `window1.SetTheme(nil)`,
	} {
		_, tail, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%.450s", want, r.Warnings, main)
		}
		main = tail
	}
	vetGenerated(t, r.OutputDir)
}

func TestNativeListenerTargets(t *testing.T) {
	for _, stmt := range []string{
		`frame.on_webview_event(move |e| if let VE::DragDrop(D::Leave)=e {let _=view.hide();});`,
		`view.on_window_event(|e|if let WE::CloseRequested{api,..}=e{api.prevent_close();});`,
		`frame.on_window_event(move |e|if let WE::CloseRequested{api,..}=e{api.prevent_close();let _=unknown.hide();});`,
		`frame.on_window_event(|w,e|if let WE::CloseRequested{api,..}=e{api.prevent_close();});`,
		`frame.on_window_event(move |e|if let WE::CloseRequested{api,..}=e{let _=view.set_title("Wrong");});`,
		`view.on_webview_event(move |e|if let VE::DragDrop(D::Leave)=e{let _=frame.window().hide();});`,
		`frame.set_theme(Some(other::Theme::Dark))?;`,
		`view.set_theme(None)?;`,
	} {
		src := `use tauri::{WindowEvent as WE, WebviewEvent as VE, DragDropEvent as D};
` + desktopSetupSource(`let frame=state.get_window("main").unwrap();
let view=state.get_webview("child").unwrap();frame.hide()?;`+stmt)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithSetup") {
			t.Fatalf("partial listener for %q: %v", stmt, r.Warnings)
		}
	}
}
