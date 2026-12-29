package migrate

import (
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
