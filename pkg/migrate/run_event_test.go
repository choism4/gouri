package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateRunCallback(t *testing.T) {
	const cfg = `{"identifier":"org.example.lifecycle","app":{"windows":[{"label":"main","title":"Wire"}]}}`
	const cargo = `[package]
name="lifecycle"
version="1.0.0"
[dependencies]
tauri="2"
`
	const start = `use tauri::{Manager,Builder as Desktop, RunEvent as Event};
fn main(){`
	const builder = `Desktop::default()
 .setup(|app|{
    let w=app.get_webview_window("main").unwrap();
    w.set_title("Background editor")?;
    Ok(())
 })
 .build(tauri::generate_context!()).expect("build app")`
	const condition = `|handle, event| match event {
    Event::ExitRequested{code,api,..}=>{
      if cfg!(not(debug_assertions)) {
        if code.is_none(){
          api.prevent_exit();
          handle.exit(23);
        }
      }
    }
    _=>{}
 }`
	const direct = start + builder + `.run(` + condition + `);}`
	const bound = start + `let ready=` + builder + `; ready.run(` + condition + `);}`
	for _, tc := range []struct {
		name, src string
		want      []string
		manual    bool
	}{
		{"adjacent binding", bound, []string{`window1.SetTitle("Background editor")`, `gourirt.WithRunEvent(`, `if !(gourirt.IsDevelopment())`, `if request.Code == nil`, `request.PreventExit()`, `app.Exit(23)`, `app.Run()`}, false},
		{"split builder", strings.NewReplacer("let ready=Desktop::default()", "let host=Desktop::default(); let host=host", ".build(tauri::", ";let ready=host.build(tauri::").Replace(bound), []string{`window1.SetTitle("Background editor")`, `gourirt.WithRunEvent(`, `request.PreventExit()`, `app.Exit(23)`}, false},
		{"chained", direct, []string{`window1.SetTitle("Background editor")`, `request.PreventExit()`, `app.Exit(23)`}, false},
		{"run return", strings.Replace(direct, ".run(", ".run_return(", 1), []string{`request.PreventExit()`, `if _, err := gourirt.RunReturn(app)`}, false},
		{"rename", strings.Replace(direct, condition, `move |_, e| { if let Event::ExitRequested { api: request, code: None, .. } = e {request.prevent_exit()} }`, 1), []string{`ok && request.Code == nil`, `request.PreventExit()`}, false},
		{"guarded quit", strings.Replace(direct, condition, `|a,e| if let Event::ExitRequested{api,code:status,..}=e {if status.is_some() {api.prevent_exit();}}`, 1), []string{`if request.Code != nil`, `request.PreventExit()`}, false},
		{"no callback", strings.Replace(direct, condition, `|_,_|{}`, 1), []string{`window1.SetTitle("Background editor")`}, false},
		{"release-only exit", strings.Replace(direct, condition, `|_app,event| match event {Event::ExitRequested{api,..}=>{if cfg!(not(debug_assertions)){api.prevent_exit();}} _=>{}}`, 1), []string{`if !(gourirt.IsDevelopment())`, `request.PreventExit()`}, false},
		{"prelude", strings.Replace(direct, "fn main(){", "fn main(){let setting=read_setting();", 1), []string{`request.PreventExit()`, `window1.SetTitle("Background editor")`}, false},
		{"unrelated receiver", strings.Replace(bound, "ready.run", "other.run", 1), nil, true},
		{"unresolved callback", strings.Replace(direct, condition, "callback", 1), []string{`window1.SetTitle("Background editor")`}, true},
		{"different event", strings.Replace(direct, "Event::ExitRequested", "crate::Event::ExitRequested", 1), nil, true},
		{"wrong sender", strings.Replace(direct, "api.prevent_exit", "other.prevent_exit", 1), nil, true},
		{"mac reopen", strings.Replace(direct, condition, `|handle,e|match e {
			#[cfg(target_os="macos")]
			Event::Reopen{has_visible_windows,..}=>{if !has_visible_windows{if let Some(w)=handle.get_webview_window("main"){w.show().unwrap();let _=w.set_focus();}}},
			Event::Ready =>{let w=handle.get_window("main").unwrap(); w.set_title("Ready").unwrap();},
			_=>{}}`, 1), []string{`gourirt.RunEventReopen`, `runtime.GOOS == "darwin"`, `if !request.HasVisibleWindows`, `window.Show()`, `window.SetFocus()`, `gourirt.RunEventReady`, `app.GetWindow("main")`, `window.SetTitle("Ready")`}, false},
		{"reopen pattern", strings.Replace(direct, condition, `|a,e| if let Event::Reopen{has_visible_windows: false,..}=e{let _=a.get_webview_window("main").unwrap().show();}`, 1), []string{`ok && !request.HasVisibleWindows`, `window.Show()`}, false},
		{"missing field", strings.Replace(direct, condition, `|a,e| if let Event::Reopen{visible,..}=e{let _=a.get_window("main").unwrap().show();}`, 1), nil, true},
		{"wrong guard", strings.Replace(direct, condition, `|a,e|match e{Event::Reopen{has_visible_windows,..} if !other=>{a.exit(0)},_=>{}}`, 1), nil, true},
		{"unknown target", strings.Replace(direct, condition, `|a,e|match e{#[cfg(mystery)] Event::Ready=>{a.exit(0)},_=>{}}`, 1), nil, true},
		{"unsupported secondary action", strings.Replace(direct, condition, `|a,e|match e{Event::Ready=>{a.exit(0)},Event::Resumed=>{save();},_=>{}}`, 1), nil, true},
		{"other arm", strings.Replace(direct, "_=>{}", "Event::Exit=>{save();}, _=>{}", 1), nil, true},
		{"close by label", strings.Replace(direct, condition, `|a,e|match e{
			Event::WindowEvent{event:tauri::WindowEvent::CloseRequested{api,..},label,..} if label=="main"=>{
				api.prevent_close();
				if let Some(w)=a.get_webview_window(&label){let _=w.hide();let _=w.emit_to(&label,"hidden",label);}
			}
			_=>()}`, 1), []string{`delivery.Label == "main"`, `delivery.Event.(gourirt.WindowEventCloseRequested)`, `request.PreventClose()`, `app.GetWebviewWindow(delivery.Label)`, `window.Hide()`, `gourirt.EmitTo(window, delivery.Label, "hidden", delivery.Label)`}, false},
		{"nested close", strings.Replace(direct, condition, `|_,ev| if let Event::WindowEvent{event:msg,..}=ev{if let tauri::WindowEvent::CloseRequested{api,..}=msg{api.prevent_close()}}`, 1), []string{`request.PreventClose()`}, false},
		{"unknown close", strings.Replace(direct, condition, `|a,e|match e{Event::WindowEvent{event:tauri::WindowEvent::CloseRequested{api,..},..}=>{other.prevent_close();},_=>{}}`, 1), nil, true},
		{"bad label", strings.Replace(direct, condition, `|a,e|match e{Event::WindowEvent{event:tauri::WindowEvent::Destroyed,label,..} if other=="one"=>{let _=a.emit("gone",label);},_=>{}}`, 1), nil, true},
		{"bad receiver", strings.Replace(direct, condition, `|a,e|match e{Event::WindowEvent{event:tauri::WindowEvent::Destroyed,label,..}=>{let _=other.emit("gone",label);},_=>{}}`, 1), nil, true},
		{"wrong event", strings.Replace(direct, condition, `|a,e|match e{Event::WebviewEvent{event:tauri::WindowEvent::Destroyed,label,..}=>{let _=a.emit("gone",label);},_=>{}}`, 1), nil, true},
		{"tray release", strings.Replace(direct, condition, `|app,e| match e {
		   Event::TrayIconEvent(icon)=>{if let tauri::tray::TrayIconEvent::Click{button:tauri::tray::MouseButton::Left,button_state:tauri::tray::MouseButtonState::Up,..}=icon{
		    if let Some(w)=app.get_webview_window("main"){let _=w.show();let _=w.set_focus();}
		   }}
		   _=>()}`, 1), []string{`event.Type == gourirt.TrayIconEventClick`, `event.Button == gourirt.MouseButtonLeft`, `event.ButtonState == gourirt.MouseButtonStateUp`, `app.GetWebviewWindow("main")`, `window.Show()`, `window.SetFocus()`}, false},
		{"wrong menu ID", strings.Replace(direct, condition, `|a,e|match e{Event::MenuEvent(item) if other.id().as_ref()=="quit"=>{a.exit(0)},_=>{}}`, 1), nil, true},
		{"unknown tray state", strings.Replace(direct, condition, `|a,e|match e{Event::TrayIconEvent(tauri::tray::TrayIconEvent::Click{button_state:other::Up,..})=>{a.exit(0)},_=>{}}`, 1), nil, true},
		{"unported menu action", strings.Replace(direct, condition, `|a,e|match e{Event::Ready=>{a.exit(0)},Event::MenuEvent(item)=>{save(item)},_=>{}}`, 1), nil, true},
		{"unknown condition", strings.Replace(direct, "code.is_none()", "!allow_quit()", 1), nil, true},
		{"other receiver", strings.Replace(direct, "handle.exit", "another.exit", 1), nil, true},
		{"unknown action", strings.Replace(direct, "handle.exit(23)", "save()", 1), nil, true},
		{"restart", strings.Replace(direct, "handle.exit(23)", "handle.request_restart()", 1), []string{"request.PreventExit()", "app.RequestRestart()"}, false},
		{"immediate restart", strings.Replace(direct, "handle.exit(23)", "handle.restart()", 1), []string{"request.PreventExit()", "app.Restart()"}, false},
		{"restart argument", strings.Replace(direct, "handle.exit(23)", "handle.request_restart(false)", 1), nil, true},
		{"dynamic code", strings.Replace(direct, "handle.exit(23)", "handle.exit(status())", 1), nil, true},
		{"extra code", strings.Replace(direct, ");}", ");save();}", 1), nil, true},
		{"unrelated method", strings.Replace(direct, "Desktop::default()", "other::Builder::default()", 1), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, cfg, cargo, tc.src)
			warning := strings.Contains(strings.Join(report.Warnings, "\n"), "WithRunEvent")
			if warning != tc.manual || (tc.manual && strings.Contains(main, "gourirt.WithRunEvent(")) {
				t.Fatalf("unexpected transfer %v: %v", tc.manual, report.Warnings)
			}
			for _, want := range tc.want {
				if !strings.Contains(main, want) {
					t.Fatalf("missing %s: %v", want, report.Warnings)
				}
			}
			if !tc.manual {
				vetGenerated(t, report.OutputDir)
			}
		})
	}
}

// Exercise the generated callback without a native event loop. Opening URLs
// and reopening a running application are platform-specific run events.
func TestGeneratedRunEvents(t *testing.T) {
	const source = `use tauri::{Builder,Manager,RunEvent,Emitter};
fn main(){
 Builder::default().build(tauri::generate_context!()).unwrap().run(move |app,ev| match ev{
   RunEvent::MenuEvent(item) if item.id().as_ref()=="open"=>{
     if let Some(w)=app.get_webview_window("main"){let _=w.show();}
   }
   RunEvent::MenuEvent(menu)=>{match menu.id().as_ref(){
     "save"=>{let _=app.emit("file",menu.id().as_ref());}
     _=>()
   }}
   RunEvent::TrayIconEvent(tauri::tray::TrayIconEvent::Click{
      button:tauri::tray::MouseButton::Left,
      button_state:tauri::tray::MouseButtonState::Up,..
    })=>{if let Some(w)=app.get_webview_window("main"){let _=w.set_focus();}}
   RunEvent::TrayIconEvent(icon)=>{let _=app.emit("other",icon.id().as_ref());}
   RunEvent::Reopen{has_visible_windows:visible,..} if !visible=>{
     if let Some(w)=app.get_webview_window("main"){w.show().unwrap();let _=w.set_focus();}
   }
   RunEvent::Reopen{..}=>{let _=app.emit("visible",true);}
   RunEvent::Opened{urls:files,..}=>{let _=app.emit("files",files.clone());}
   RunEvent::ExitRequested{code,..} if code.is_none()=>{let _=app.emit("last",());}
   RunEvent::ExitRequested{..}=>{let _=app.emit("quit",());}
   RunEvent::Resumed=>{let _=app.emit("resume",true);}
   RunEvent::Exit=>{let _=app.emit("exit",());}
   RunEvent::WindowEvent{event:tauri::WindowEvent::Focused(false),label,..} if label=="main"=>{
     let _=app.emit("blur",label.clone());
   }
   RunEvent::WindowEvent{event:tauri::WindowEvent::Focused(value),..}=>{
     let _=app.emit("focus",value);
   }
   RunEvent::WindowEvent{ref label,event:tauri::WindowEvent::Moved(point),..}=>{
     let _=app.emit_to(label,"move",point);
   }
   RunEvent::WindowEvent{label:ref name,event:msg,..}=>{
     if name=="main"{
       match msg{
         tauri::WindowEvent::Resized(size)=>{let _=app.emit("size",size);}
         tauri::WindowEvent::Destroyed=>{let _=app.emit("closed",name);}
         _=>()
       }
     }
   }
   RunEvent::WebviewEvent{label,event:tauri::WebviewEvent::DragDrop(tauri::DragDropEvent::Drop{paths,..}),..}=>{
      let _=app.emit("dropped",(label,paths));
   }
   _=>()
 });
}`
	report, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	const open = "gourirt.WithRunEvent("
	offset := strings.Index(main, open)
	if offset < 0 {
		t.Fatalf("missing run handler: %v", report.Warnings)
	}
	offset += len(open)
	end, _ := matchBalanced(main, offset-1, '(', ')')
	if end <= offset+1 {
		t.Fatal("incomplete run handler")
	}
	test := `package main
import(
 "reflect"
 "testing"
 gourirt "github.com/choism4/gouri/pkg/runtime"
)
type session struct{gourirt.AppHandle; events []any; window *editor}
type editor struct{gourirt.WebviewWindow; app *session}
func (s *session) GetWebviewWindow(label string)(gourirt.WebviewWindow,bool){return s.window,label=="main" && s.window!=nil}
func (w *editor) Show()error{w.app.events=append(w.app.events,"show");return nil}
func (w *editor) SetFocus()error{w.app.events=append(w.app.events,"focus");return nil}
func (s *session) EmitTo(dst gourirt.EventTarget,name string,payload any)error{s.events=append(s.events,dst.Label,name,payload);return nil}
func (s *session) Emit(name string,payload any) error{s.events=append(s.events,name,payload);return nil}
func TestSession(t *testing.T){
 handler:=` + main[offset:end-1] + `
 app:=&session{}
 handler(app,gourirt.RunEventReopen{})
 app.window=&editor{app:app}
 handler(app,gourirt.RunEventReopen{})
 handler(app,gourirt.RunEventReopen{HasVisibleWindows:true})
 files:=[]string{"file:///one","file:///two"}
 handler(app,gourirt.RunEventOpened{URLs:files})
 handler(app,gourirt.RunEventResumed{})
 handler(app,gourirt.RunEventExitRequested{})
 code:=int32(0)
 handler(app,gourirt.RunEventExitRequested{Code:&code})
 size:=gourirt.PhysicalSize{Width:900,Height:610}
 for _,label:=range []string{"preview","main"} {
  for _,event:=range []gourirt.WindowEvent{gourirt.WindowEventFocused{},gourirt.WindowEventResized{Size:size},gourirt.WindowEventDestroyed{}}{
   handler(app,gourirt.RunEventWindowEvent{Label:label,Event:event})
  }
 }
 point:=gourirt.PhysicalPosition{X:70,Y:100}
 handler(app,gourirt.RunEventWindowEvent{Label:"main",Event:gourirt.WindowEventMoved{Position:point}})
 paths:=[]string{"notes.txt","todo.txt"}
 handler(app,gourirt.RunEventWebviewEvent{Label:"notes",Event:gourirt.WebviewEventDragDrop{Event:gourirt.DragDropEventDrop{Paths:paths}}})
 for _,id:=range []string{"open","save","ignored"} {handler(app,gourirt.RunEventMenuEvent{ID:id})}
 icon:=gourirt.TrayIconEvent{Type:gourirt.TrayIconEventClick,ID:"status",Button:gourirt.MouseButtonLeft,ButtonState:gourirt.MouseButtonStateDown}
 handler(app,gourirt.RunEventTrayIconEvent{Event:icon})
 icon.ButtonState=gourirt.MouseButtonStateUp
 handler(app,gourirt.RunEventTrayIconEvent{Event:icon})
 icon.Button=gourirt.MouseButtonRight
 handler(app,gourirt.RunEventTrayIconEvent{Event:icon})
 handler(app,gourirt.RunEventExit{})
 want:=[]any{"show","focus","visible",true,"files",files,"resume",true,"last",nil,"quit",nil,"focus",false,"blur","main","size",size,"closed","main","main","move",point,"dropped",[]any{"notes",paths},"show","file","save","other","status","focus","other","status","exit",nil}
 if !reflect.DeepEqual(app.events,want){t.Fatalf("got %v, want %v",app.events,want)}
}
`
	if err := os.WriteFile(filepath.Join(report.OutputDir, "event_test.go"), []byte(test), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-run", "^TestSession$", ".")
	cmd.Dir = report.OutputDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run events: %v\n%s", err, out)
	}
}
