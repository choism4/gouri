package migrate

import (
	"strings"
	"testing"
)

func TestColdLinkSetup(t *testing.T) {
	const cargo = setupActionsCargo + "links={package=\"tauri-plugin-deep-link\",version=\"2\"}\n"
	register := func(body string) string {
		return strings.Replace(desktopSetupSource(body), ".setup(", `.plugin(links::init()).setup(`, 1)
	}
	const body = `
 #[cfg(any(target_os="windows",target_os="linux"))] {
   state.deep_link().register_all()?;
   let _=state.handle().deep_link().register("example");
   state.deep_link().unregister("old")?;
 }
 if let Some(urls)=state.deep_link().get_current()? {
   if let Some(win)=state.get_webview_window("main"){
     win.set_title(urls[0].as_str())?;
     win.show()?;
     win.emit_to(win.label(),"opened",&urls)?;
   }
   let _=state.emit("initial",urls);
 }else{state.emit("normal",())?;}`
	r, main := pluginApp(t, setupActionsConfig, cargo, register(body))
	for _, want := range []string{`"windows"`, `tauriplugin.RegisterSchemes(app)`, `_ = tauriplugin.RegisterScheme(app, "example")`, `tauriplugin.UnregisterScheme(app, "old")`, `tauriplugin.OpenedURLs(app)`, `!= nil {`, `SetTitle(urls`, `[0])`, `Show()`, `gourirt.EmitTo(window`, `.Label(), "opened", urls`, `_ = app.Emit("initial", urls`, `app.Emit("normal", nil)`} {
		_, rest, found := strings.Cut(main, want)
		if !found {
			t.Fatalf("missing %s: %v", want, r.Warnings)
		}
		main = rest
	}
	for _, src := range []string{
		desktopSetupSource(body),
		strings.Replace(register(body), "register_all()", "register_all(config)", 1),
		strings.Replace(register(body), `register("example")`, "register(dynamic())", 1),
		strings.Replace(register(body), "state.deep_link().get_current()", "other.deep_link().get_current()", 1),
		strings.Replace(register(body), "urls[0]", "other[0]", 1),
		strings.Replace(register(body), "win.show()", "urls.show()", 1),
		strings.Replace(register(body), "&urls", "map_urls(urls)", 1),
		strings.Replace(register(body), `"normal",()`, `"normal",urls`, 1),
		strings.Replace(register(body), `win.show()`, `foreign.show()`, 1),
	} {
		_, main := pluginApp(t, setupActionsConfig, cargo, src)
		if strings.Contains(main, "gourirt.WithSlimSetup(") {
			t.Errorf("partially migrated %s", src)
		}
	}
	_, noHandler := pluginApp(t, setupActionsConfig, cargo, register(`state.deep_link().register_all()?;`))
	if !strings.Contains(noHandler, "tauriplugin.RegisterSchemes(app)") {
		t.Error("missing register_all without a listener")
	}
	_, noSetup := pluginApp(t, setupActionsConfig, cargo, register(""))
	if strings.Contains(noSetup, "tauriplugin.RegisterScheme") {
		t.Error("registered without an explicit request")
	}
}

func TestSetupEmissionsKeepTheirOrder(t *testing.T) {
	src := desktopSetupSource(`
 state.emit("one",())?;
 let h=state.handle().clone();
 state.listen("one",move |ev|{let _=h.emit("copy",ev.payload());});
 let _=state.handle().emit_to("main","one",true);
 `)
	_, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	for _, want := range []string{`app.Emit("one", nil)`, `events.Listen("one"`, `events.Emit("copy", event.Payload())`, `gourirt.EmitTo(app, "main", "one", true)`} {
		_, next, ok := strings.Cut(main, want)
		if !ok {
			t.Fatal(want)
		}
		main = next
	}
}
