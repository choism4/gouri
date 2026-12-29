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
		`gourirt.WithSetup(`, `.OnWindowEvent(func(event gourirt.WindowEvent)`, `request.PreventClose()`,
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
			if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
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
