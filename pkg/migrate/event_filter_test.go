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
