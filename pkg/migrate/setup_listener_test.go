package migrate

import (
	"strings"
	"testing"
)

func TestNativeSetupListeners(t *testing.T) {
	for _, tc := range []struct{ src, expected string }{
		{`let h=state.handle().clone();
      state.once("apply",move |_|{h.restart();});`, `gourirt.Restart(app)`},
		{`let h=state.handle().clone();
      state.listen("update",move |_|{h.request_restart();});`, `gourirt.RequestRestart(app)`},
		{`let h=state.handle().clone();
      state.listen("in",move |ev|{let _=h.emit("out", ev.payload());});`, `events.Listen("in", func(event gourirt.Event)`},
		{`let h = state.handle().clone();
      state.handle().listen_any("in", move |e|{h.emit_str("out",e.payload().to_string()).unwrap();});`, `if err := events.EmitStr("out", event.Payload())`},
		{`let h=state.handle().clone();
      state.once("ready",move |_|{let _=h.emit_to("main","started",true);});`, `gourirt.EmitTo(events, "main", "started", true)`},
		{`let h=state.handle().clone();
      state.once_any("ready",move |e|{let _=h.emit_str_to("main","raw",e.payload().to_owned());});`, `events.EmitStrTo(gourirt.EventTarget{Kind: gourirt.TargetAnyLabel, Label: "main"}, "raw", event.Payload())`},
		{`let h=state.handle().clone();
      let id=state.listen("ready",move |e|{let _=h.emit("out",e.id());});
      state.handle().unlisten(id);`, `events.Unlisten(subscription)`},
		{`let h=state.handle().clone();
      state.listen("ready",move |e|{h.unlisten(e.id());let _ = h.emit("out",e.id());});`, `events.Unlisten(event.ID())`},
		{`let win=state.get_webview_window("main").unwrap();let h=win.clone();
      state.listen("ready",move |e|{let _=h.emit("id",e.id());});`, `events.Emit("id", event.ID())`},
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(tc.src))
		if strings.Contains(strings.Join(r.Warnings, " "), "EventsFor") || !strings.Contains(main, "gourirt.EventsFor(app)") || !strings.Contains(main, tc.expected) {
			t.Errorf("%q: missing %s: %v", tc.src, tc.expected, r.Warnings)
		}
	}
}

func TestNativeListenerScopes(t *testing.T) {
	source := desktopSetupSource(`
 let first=state.handle().clone();
 state.listen_any("one",move |ev|{let _=first.emit("out",ev.payload());});
 if let Some(win)=state.get_webview_window("main"){
  let next=win.clone();
  win.once("two",move |ev|{let _=next.emit("out",ev.payload());});
 }
 let last=state.handle().clone();
 state.once_any("three",move |_|{let _=last.emit("out",());});`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, match := range []string{`gourirt.EventsFor(app)`, `events.ListenAny("one"`, `if window2, ok := gourirt.GetWebviewWindow`, `gourirt.EventsFor(window2)`, `events.Once("two"`, `gourirt.EventsFor(app)`, `events.OnceAny("three"`} {
		_, rest, ok := strings.Cut(main, match)
		if !ok {
			t.Fatalf("missing or reordered %s: %v", match, r.Warnings)
		}
		main = rest
	}
}

func TestNativeListenerWindowActions(t *testing.T) {
	src := desktopSetupSource(`
 let main=state.get_webview_window("main").unwrap();
 let view=state.get_webview("main").unwrap();
 let win=state.get_window("main").unwrap();
 let h=state.handle().clone();
 view.listen("refresh",move |e|{
    main.set_title(e.payload()).unwrap();
    let _=win.set_resizable(false);
    h.emit("quoted",e.payload()).unwrap();
    let _=main.emit_str("raw",e.payload().to_owned());
 });
 let copy=main.clone();
 win.once("open",move |_|{copy.show().unwrap()});
 let again=state.handle().clone();
 let id=win.listen_any("dismiss",move |e|{again.unlisten(e.id());});
 view.unlisten(id);
 let last=state.handle().clone();
 state.listen("focus",move |e|{
    if let Some(w)=last.get_webview_window("editor"){
      w.set_title(e.payload()).unwrap();
      let _=last.emit("seen",e.id());
    }
 });
 let root=state.handle().clone();
 state.once_any("select",move |ev|{
   if let Some(v)=root.get_webview("editor"){
      v.emit_str("ready",ev.payload().to_string()).unwrap();
   }
 });
 let handle=state.handle().clone();
 state.listen("edit",move |ev|{
   if let Some(w)=handle.get_window("editor"){
      w.set_title(ev.payload()).unwrap();
   }
 });`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	for _, want := range []string{
		`gourirt.EventsFor(window2)`, `events.Listen("refresh"`,
		`window1.SetTitle(event.Payload())`, `window3.SetResizable(false)`,
		`events.Emit("quoted", event.Payload())`, `events.EmitStr("raw", event.Payload())`,
		`gourirt.EventsFor(window3)`, `events.Once("open"`, `window1.Show()`,
		`gourirt.EventsFor(window3)`, `events.ListenAny("dismiss"`,
		`events.Unlisten(event.ID())`, `events.Unlisten(subscription)`,
		`events.Listen("focus"`, `if window0, ok := gourirt.GetWebviewWindow(app, "editor"); ok`,
		`window0.SetTitle(event.Payload())`, `events.Emit("seen", event.ID())`,
		`events.OnceAny("select"`, `if _, ok := gourirt.GetWebview(app, "editor"); ok`,
		`events.EmitStr("ready", event.Payload())`,
		`events.Listen("edit"`, `if window0, ok := gourirt.GetWindow(app, "editor"); ok`,
		`window0.SetTitle(event.Payload())`,
	} {
		var ok bool
		if _, main, ok = strings.Cut(main, want); !ok {
			t.Fatalf("missing or reordered %s: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestUnresolvedSetupListeners(t *testing.T) {
	const start = `let copy=state.handle().clone();
 state.listen("first",move |e|{let _=copy.emit("echo",e.payload());});
 let h=state.handle().clone();`
	for _, stmt := range []string{
		`other.listen("second",move |e|{let _=h.emit("done",e.payload());});`,
		`state.listen("second",move |e|{if let Some(w)=other.get_window("main"){w.show().unwrap();}});`,
		`state.listen("second",move |e|{if let Some(w)=h.get_webview("main"){w.set_title(e.payload()).unwrap();}});`,
		`state.listen("second",move |e|{if let Some(w)=h.get_webview_window(name()){w.show().unwrap();}});`,
		`state.listen("second",move |e|{if let Some(w)=h.get_window("main"){w.set_title(other.payload()).unwrap();}});`,
		`state.listen("second",move |e|{if let Some(w)=h.get_window("main"){w.show().unwrap();}else{record(e)}});`,
		`state.listen("second",move |e|{if let Some(w)=h.get_window("main"){w.show().unwrap();}record(e)});`,
		`state.listen("second",move |e|{if let Some(e)=h.get_window("main"){e.set_title(e.payload()).unwrap();}});`,
		`state.listen("second",move |_|{other.request_restart();});`,
		`state.listen("second",move |_|{h.request_restart(true);});`,
		`state.listen(dynamic(),move |e|{let _=h.emit("done",e.payload());});`,
		`state.listen("second",move |e|{let _=h.emit("done",other.payload());});`,
		`state.listen("second",move |e|{let _=other.emit("done",e.payload());});`,
		`state.listen("second",move |e|{let _=h.emit("done",e.payload());record(e);});`,
		`state.listen("second",move |e|{let _=h.emit_str_to(target(),"done",e.payload().into());});`,
		`state.listen("second",move |e|{let _=h.emit("done",e.payload());h.unlisten(other.id());});`,
		`let f=state.listen("second",move |e|{let _=h.emit("done",e.payload());});state.unlisten(g);`,
		`state.listen("second",move |h|{let _=h.emit("done",h.payload());});`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(start+stmt))
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "gourirt.EventsFor") {
			t.Errorf("incomplete registration %s: %v", stmt, r.Warnings)
		}
	}
}

func TestSetupDeepLinkListener(t *testing.T) {
	const cargo = setupActionsCargo + "tauri-plugin-deep-link=\"2\"\n"
	const setup = `let h=state.handle().clone();
 let subscription=state.deep_link().on_open_url(move |e|{
   if let Some(w)=h.get_webview_window("main"){
    let _=w.show();
    let _=w.set_focus();
    let _=w.emit_to("main","link",e.urls());
   }
 });
 state.unlisten(subscription);`
	register := func(body string) string {
		return strings.Replace(desktopSetupSource(body), ".setup(", `.plugin(tauri_plugin_deep_link::init()).setup(`, 1)
	}
	for _, tc := range []struct {
		body string
		want []string
	}{
		{setup, []string{`subscription, err := tauriplugin.ListenOpenURLs(handle,`, `app.GetWebviewWindow("main")`, `window.Show()`, `window.SetFocus()`, `"link", link.URLs`, `handle.Unlisten(subscription)`}},
		{`let h=state.handle().clone();state.handle().deep_link().on_open_url(move |e|{
  h.unlisten(e.id());let _=h.emit("urls",(e.id(),e.urls()));});`,
			[]string{`app.Unlisten(link.ID)`, `app.Emit("urls", []any{link.ID, link.URLs})`}},
	} {
		r, main := pluginApp(t, setupActionsConfig, cargo, register(tc.body))
		for _, want := range tc.want {
			if !strings.Contains(main, want) {
				t.Errorf("missing %s: %v", want, r.Warnings)
			}
		}
	}
	for _, src := range []string{
		desktopSetupSource(setup), strings.Replace(register(setup), "state.deep_link()", "other.deep_link()", 1),
		strings.Replace(register(setup), "e.urls()", "other.urls()", 1),
		strings.Replace(register(setup), "e.urls()", "filter(e.urls())", 1),
		strings.Replace(register(setup), "|e|", "|h|", 1),
		strings.Replace(register(setup), "e.urls()", "e.urls()[0]", 1),
		strings.Replace(register(setup), "let _=w.show();", "other();", 1),
		strings.Replace(register(setup), "unlisten(subscription)", "unlisten(another)", 1),
	} {
		r, main := pluginApp(t, setupActionsConfig, cargo, src)
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "gourirt.EventsFor") {
			t.Errorf("partial deep link setup: %s %v", src, r.Warnings)
		}
	}
}
