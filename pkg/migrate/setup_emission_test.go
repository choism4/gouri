package migrate

import (
	"strings"
	"testing"
)

func TestStartupSerializedEvents(t *testing.T) {
	source := "use tauri::EventTarget;\n" + desktopSetupSource(`
 state.emit_str("ready",r#"{"ok":true}"#.into())?;
 let w=state.get_webview_window("main").unwrap();
 let _=w.emit_str_to(w.label(),"next","false".to_string());
 state.handle().emit_str_to(EventTarget::App,"app",String::from("null"))?;
 w.emit_str_to("editor","raw","[1,2]".to_owned())?;
 `)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`gourirt.EventsFor(app)`,
		`events.EmitStr("ready", "{\"ok\":true}")`,
		`gourirt.EventsFor(window2)`,
		`_ = events.EmitStrTo(gourirt.EventTarget{Kind: gourirt.TargetAnyLabel, Label: window2.Label()}, "next", "false")`,
		`events.EmitStrTo(gourirt.EventTarget{Kind: gourirt.TargetApp}, "app", "null")`,
		`events.EmitStrTo(gourirt.EventTarget{Kind: gourirt.TargetAnyLabel, Label: "editor"}, "raw", "[1,2]")`,
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q in %s (%v)", want, main, r.Warnings)
		}
		main = rest
	}
}

func TestSerializedEventRequiresStringAndKnownTarget(t *testing.T) {
	for _, bad := range []string{
		`state.emit_str("event",compute())?;`,
		`state.emit_str("event",true)?;`,
		`state.emit_str_to(unknown(),"event","false".into())?;`,
		`other.emit_str("event","false".into())?;`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(`state.emit("start", true)?;`+bad))
		if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "gourirt.EventsFor") {
			t.Errorf("partial setup %s: %v", bad, r.Warnings)
		}
	}
}
