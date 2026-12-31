package migrate

import (
	"strings"
	"testing"
)

const setupActionsCargo = `[package]
name="edit"
version="0.1.0"
[dependencies]
tauri="2"
`

const setupActionsConfig = `{"identifier":"org.example.edit","app":{"windows":[{"label":"main"},{"label":"tools","create":false}]}}`

func desktopSetupSource(body string) string {
	return `use tauri::{Manager, WebviewWindowBuilder as View};
fn main(){
 tauri::Builder::default().setup(move |state|{
 ` + body + `
 Ok(())
 }).run(tauri::generate_context!()).unwrap();
}`
}

func TestSetupWindowActions(t *testing.T) {
	source := desktopSetupSource(`let window = state.handle().get_webview_window("main").expect("start");
 window.set_title("Files; settings")?;
 let later = View::from_config(state, &state.config().app.windows[1])?.visible(false).build().unwrap();
 window.hide().expect("hidden");
 later.center()?;
 later.show()?;
 let window = state.get_webview_window("tools",).unwrap();
 window.set_focus()?;
 state.get_webview_window("main").unwrap().set_title("Waiting…").unwrap();
 state.get_webview_window("tools").unwrap();`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`window1, ok := gourirt.GetWebviewWindow(app, "main")`,
		`window1.SetTitle("Files; settings")`,
		`window3Created, err := gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).Visible(false).Build()`,
		`window3, ok := gourirt.GetWebviewWindow(app, window3Created.ID())`,
		`window1.Hide()`,
		`window3.Center()`,
		`window3.Show()`,
		`gourirt.GetWebviewWindow(app, "tools")`,
		`.SetFocus()`,
		`gourirt.GetWebviewWindow(app, "main")`,
		`.SetTitle("Waiting…")`,
		`if _, ok := gourirt.GetWebviewWindow(app, "tools"); !ok`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupWindowActionRequiresCompleteSource(t *testing.T) {
	const first = `let w=state.get_webview_window("main").unwrap(); w.hide()?;`
	for _, extra := range []string{
		`w.set_title(compute())?;`,
		`w.eval(format!("alert({})", x))?;`, `w.reload(argument)?;`,
		`w.close().unwrap_or_else(fallback);`, `w.destroy(condition)?;`,
		`let saved = w.hide();`, `let _ = w.show().or_else(report);`,
		`let other = View::new(state,"later",tauri::WebviewUrl::default()).build();`,
		`View::new(state,"t",tauri::WebviewUrl::default()).build().ok().map(|w| w.hide());`,
		`let result = View::new(state,"t",tauri::WebviewUrl::default()).build()?.hide();`,
		`View::new(state,"t",tauri::WebviewUrl::default()).build()?.set_title(dynamic())?;`,
		`let _ = w.set_title(dynamic()).ok();`, `w.hide().ok().map(done);`,
		`let w = state.get_webview_window(chosen()).unwrap();`,
		`let w = state.get_webview_window("panel").unwrap_or_else(replace);`,
		`let w = other.get_webview_window("panel").unwrap();`,
		`View::new(state,"t",tauri::WebviewUrl::default()).parent(&other)?.build()?;`,
		`View::new(state,"t",tauri::WebviewUrl::default()).parent(&pick())?.build()?;`,
		`View::new(state,"t",tauri::WebviewUrl::default()).parent(&w).or_else(fix)?.build()?;`,
		`if let Some(x)=state.get_webview_window("other") {} View::new(state,"t",tauri::WebviewUrl::default()).parent(&x)?.build()?;`,
		`let state = state.get_webview_window("panel").unwrap();`,
		`other.show()?;`, `w.set_resizable(read_enabled())?;`,
		`w.set_title("before".to_owned() + "after")?;`,
		`w.set_custom(true)?;`, `if yes(){ w.show()?; }`,
		`w.show()?; custom()?;`,
		`w.show().expect(error_message());`,
		`w.set_title("foo").map_err(convert)?;`,
	} {
		t.Run(extra, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(first+extra))
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
				t.Fatalf("transferred partial setup or missing manual warning: %v", r.Warnings)
			}
		})
	}
}

func TestSetupIfLetSome(t *testing.T) {
	const code = `let w = state.get_webview_window("main").unwrap();
 if let Some(w) = state.get_webview_window("tools"){
   w.set_title("inner; {")?;
 } else {
   w.set_title("outer; }")?;
   let later=View::from_config(state, &state.config().app.windows[1])?.build()?;
   if let Some(panel)=state.handle().get_webview_window("tools"){
     later.center()?;
     panel.show()?;
   }
 }
 if let Some(_) = state.get_webview_window("preview"){
    w.hide()?;
 }
 w.set_title("Main")?;`
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(code))
	for _, want := range []string{
		`window1, ok := gourirt.GetWebviewWindow(app, "main")`,
		`if window2, ok := gourirt.GetWebviewWindow(app, "tools"); ok {`,
		`window2.SetTitle("inner; {")`,
		`} else {`,
		`window1.SetTitle("outer; }")`,
		`gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).Build()`,
		`.Center()`, `.Show()`,
		`if _, ok := gourirt.GetWebviewWindow(app, "preview"); ok {`,
		`window1.Hide()`,
		`window1.SetTitle("Main")`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupIfLetDefersUnknownConditions(t *testing.T) {
	for _, expr := range []string{
		`if let Ok(w)=state.get_webview_window("tools"){w.hide()?;}`,
		`if let Some(w)=View::new(state,"tools",tauri::WebviewUrl::default()).build(){w.show()?;}`,
		`if let Some(w)=View::new(state,"tools",tauri::WebviewUrl::default()).build().ok().filter(check){w.show()?;}`,
		`if let Ok(w)=View::new(state,"tools",tauri::WebviewUrl::default()).build().map(check){w.show()?;}`,
		`if let Ok(w)=View::new(state,"tools",tauri::WebviewUrl::default()).build(){w.hide()?;} else { app_hook()?; }`,
		`if let Some(w)=other.get_webview_window("tools"){w.hide()?;}`,
		`if let Some(w)=state.get_webview_window(current()){w.hide()?;}`,
		`if let Some(w)=state.get_webview_window("tools"){w.hide()?;} w.show()?;`,
		`if let Some(w)=state.get_webview_window("tools"){w.hide()?;} else {w.show()?;}`,
		`if let Some(w)=state.get_webview_window("tools"){w.hide()?;} else if check() {main.show()?;}`,
		`if let Some(w)=state.get_webview_window("tools"){w.hide()?;} else {app_hook()?;}`,
		`if let Some(w)=state.get_webview_window("tools").filter(check){w.show()?;}`,
		`if let Some(state)=state.get_webview_window("tools"){state.hide()?;}`,
		`if let Some(w)=state.get_webview_window("tools"){let x=state.get_webview_window("main").unwrap();} x.hide()?;`,
	} {
		t.Run(expr, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(`let main=state.get_webview_window("main").unwrap();main.set_title("first")?;`+expr))
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
				t.Fatalf("transferred partial optional setup: %v", r.Warnings)
			}
		})
	}
}

func TestSetupDiscardedWindowResults(t *testing.T) {
	const code = `
 let main=state.get_webview_window("main").unwrap();
 let _=main.set_title("Opening");
 main.hide();
 let _=main.set_size(tauri::LogicalSize::new(405,221)).ok();
 if let Some(view)=state.handle().get_webview_window("tools"){
   view.set_title("Existing").ok();
 } else {
   let _=View::from_config(state,&state.config().app.windows[1])?.title("First").build();
 }
 View::new(state,"aux",tauri::WebviewUrl::default()).build().ok();
 let _=state.get_webview_window("main").unwrap().set_focus()?;
 let _=main.show().expect("main window");
 let _=main.set_title("Ready").unwrap();
 `
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(code))
	for _, want := range []string{
		"gourirt.WithSlimSetup(", `_ = window1.SetTitle("Opening")`, "_ = window1.Hide()",
		"_ = window1.SetSize(", ".SetTitle(\"Existing\")", "if _, err := gourirt.WebviewWindowBuilderFromConfig(", ".BuildOptional(); err != nil",
		`_, _ = gourirt.NewWebviewWindowBuilder(app, "aux", "index.html").Build()`,
		`if !ok {`, ".SetFocus(); err != nil", "if err := window1.Show(); err != nil", `if err := window1.SetTitle("Ready"); err != nil`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupBuildBranches(t *testing.T) {
	source := desktopSetupSource(`
 let host=state.get_webview_window("main").unwrap();
 if let Ok(host) = View::new(state,"extra",tauri::WebviewUrl::default())
   .title("ready {now}").build() {
   host.set_title("Inside")?;
   if let Some(w)=View::from_config(state,&state.config().app.windows[1])?.build().ok() {
    w.hide().ok();
    host.set_title("both")?;
   }
 } else { host.set_title("kept")?; }
 if let Ok(_) = View::new(state,"last",tauri::WebviewUrl::default()).build() {
  host.set_title("last")?;
 }
 host.show()?;
 `)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		"gourirt.WithSlimSetup(", "window1, ok := gourirt.GetWebviewWindow",
		`.Title("ready {now}").BuildOptional(); err != nil`,
		"else if created != nil", "window2, ok := gourirt.GetWebviewWindow(app, created.ID())",
		`window2.SetTitle("Inside")`, "gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).BuildOptional()",
		"window4, ok := gourirt.GetWebviewWindow(app, created.ID())", "_ = window4.Hide()",
		`window2.SetTitle("both")`, "} else {", `window1.SetTitle("kept")`,
		`"last", "index.html").BuildOptional()`, `window1.SetTitle("last")`, "window1.Show()",
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupWindowCloseAndScripts(t *testing.T) {
	source := desktopSetupSource(`let view = View::from_config(state, &state.config().app.windows[1])?.build()?;
 if let Some(splash) = state.get_webview_window("main") {
   splash.close()?;
 }
 let _ = view.eval(r#"window.status = 'ready; complete'"#);
 view.reload().expect("reload");
 state.get_webview_window("tools").unwrap().destroy().ok();`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`window1Created, err := gourirt.WebviewWindowBuilderFromConfig(`,
		`if window2, ok := gourirt.GetWebviewWindow(app, "main"); ok {`,
		`if err := window2.Close(); err != nil {`,
		`_ = window1.Eval("window.status = 'ready; complete'")`,
		`if err := window1.Reload(); err != nil {`,
		`_ = window6.Destroy()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupWindowMethodAfterBuild(t *testing.T) {
	source := desktopSetupSource(`View::new(state, "splash", tauri::WebviewUrl::default()).build()?.hide()?;
 let _ = View::from_config(state, &state.config().app.windows[1])?.visible(false).build().expect("built").show();
 View::new(state, "temporary", tauri::WebviewUrl::default()).build().unwrap().destroy().ok();`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`window1Created, err := gourirt.NewWebviewWindowBuilder(app, "splash", "index.html").Build()`,
		`window1, ok := gourirt.GetWebviewWindow(app, window1Created.ID())`,
		`if err := window1.Hide(); err != nil {`,
		`window2Created, err := gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).Visible(false).Build()`,
		`_ = window2.Show()`,
		`window3Created, err := gourirt.NewWebviewWindowBuilder(app, "temporary", "index.html").Build()`,
		`_ = window3.Destroy()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupWindowParent(t *testing.T) {
	source := desktopSetupSource(`let primary = state.get_webview_window("main").unwrap();
 let settings = View::from_config(state,&state.config().app.windows[1])?.parent(&primary)?.visible(false).build()?;
 if let Ok(picker) = View::new(state,"picker",tauri::WebviewUrl::default()).parent(&settings).expect("owner").build() {
  let _ = View::new(state,"help",tauri::WebviewUrl::default()).parent(&picker,).unwrap().build();
 }
 if let Some(window)=state.get_webview_window("main") {
  View::new(state,"child",tauri::WebviewUrl::default()).parent(&window)?.build()?.show()?;
 }`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`window1, ok := gourirt.GetWebviewWindow(app, "main")`,
		`.Parent(window1).Visible(false).Build()`,
		`window2, ok := gourirt.GetWebviewWindow(app, window2Created.ID())`,
		`.Parent(window2).BuildOptional()`,
		`window3, ok := gourirt.GetWebviewWindow(app, created.ID())`,
		`.Parent(window3).BuildOptional()`,
		`if window5, ok := gourirt.GetWebviewWindow(app, "main"); ok {`,
		`.Parent(window5).Build()`,
		`if err := window6.Show(); err != nil {`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupWindowLocalBuilder(t *testing.T) {
	source := desktopSetupSource(`let primary=state.get_webview_window("main").unwrap();
 let mut b=View::from_config(state,&state.config().app.windows[1])?;
 b=b.title("before; draft").visible(false);
 let a=b.parent(&primary)?;
 let a=a.visible(true).title("ready");
 if let Ok(tool)=a.build() {
  tool.set_title("Ready")?;
 } else {
  let view=View::new(state,"fallback",tauri::WebviewUrl::default());
  view.title("fallback").build()?.hide()?;
 }`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`gourirt.GetWebviewWindow(app, "main")`,
		`gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).Title("before; draft").Visible(false).Parent(window1).Visible(true).Title("ready").BuildOptional()`,
		`gourirt.GetWebviewWindow(app, created.ID())`,
		`.SetTitle("Ready")`,
		`} else {`,
		`gourirt.NewWebviewWindowBuilder(app, "fallback", "index.html").Title("fallback").Build()`,
		`.Hide()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupLocalBuilderRequiresContiguousChain(t *testing.T) {
	const first = `let w = state.get_webview_window("main").unwrap();
let mut b = View::new(state,"tools",tauri::WebviewUrl::default());`
	for _, extra := range []string{
		`b = b.title(dynamic()); b.build()?;`,
		`w.set_title("earlier")?; b.parent(&w)?.build()?;`,
		`if let Some(a)=state.get_webview_window("main"){ b.build()?; }`,
		`b = other.title("other"); b.build()?;`,
		`let _ = b;`,
		`let b=b.title("draft");`,
		`let y = b.build();`,
		`b.build()?; b.build()?;`,
		`let q = b.title("a"); b.build()?;`,
		`let w = b.title("shadow"); w.parent(&w)?.build()?;`,
		`if let Ok(b) = b { w.hide()?; }`,
		`b = b.show()?;`,
	} {
		t.Run(extra, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(first+extra))
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
				t.Fatalf("incomplete builder migrated or not reported: %v", r.Warnings)
			}
		})
	}
}

func TestSetupPlatformWindowOptions(t *testing.T) {
	source := desktopSetupSource(`let b = View::from_config(state,&state.config().app.windows[1])?.title("default");
 #[cfg(target_os="macos")] let b=b.title_bar_style(tauri::TitleBarStyle::Overlay)
  .traffic_light_position(tauri::LogicalPosition::new(12.,18.)).allow_link_preview(false).tabbing_identifier("Work");
 #[cfg(windows)] let b=b.window_classname("Editor").no_redirection_bitmap(true).drag_and_drop(false)
  .additional_browser_args("--disable-smooth-scrolling").use_https_scheme(true);
 let b=b.visible(false);
 #[cfg(target_os="linux")] let b=b.title("Desktop").prevent_overflow_with_margin(tauri::PhysicalSize::new(6,9));
 #[cfg(debug_assertions)] let b=b.devtools(true);
 b.title("End").build()?.show()?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).Title("default")`,
		`if runtime.GOOS == "darwin" {`,
		`.TitleBarStyle(gourirt.TitleBarStyleOverlay).TrafficLightPosition(gourirt.LogicalPosition{X: 12, Y: 18}).AllowLinkPreview(false).TabbingIdentifier("Work")`,
		`if runtime.GOOS == "windows" {`,
		`.WindowClassname("Editor").NoRedirectionBitmap(true).DragAndDrop(false).AdditionalBrowserArgs("--disable-smooth-scrolling").UseHTTPSScheme(true)`,
		`.Visible(false)`,
		`if runtime.GOOS == "linux" {`,
		`.Title("Desktop").PreventOverflowWithMargin(gourirt.PhysicalSize{Width: 6, Height: 9})`,
		`if gourirt.IsDevelopment() {`,
		`.Devtools(true)`,
		`.Title("End").Build()`,
		`.Show()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupPlatformWindowRequiresKnownOptions(t *testing.T) {
	for _, stmt := range []string{
		`#[cfg(custom)] let b = b.title("other");`,
		`#[cfg(unix)] let other = b.title("wrong");`,
		`#[cfg(windows)] let b = b.title(dynamic());`,
		`#[cfg(windows)] let b = b.build()?;`,
		`#[cfg(unix)] let b = other.title("wrong");`,
		`#[cfg(unix)] let b = b.prevent_overflow_with_margin(margin);`,
		`#[cfg(target_os="macos")] let b = b.title_bar_style(other::TitleBarStyle::Overlay);`,
		`#[cfg(target_os="macos")] let b = b.traffic_light_position(tauri::LogicalSize::new(1.,2.));`,
	} {
		t.Run(stmt, func(t *testing.T) {
			source := desktopSetupSource(`let b=View::new(state,"child",tauri::WebviewUrl::default());` + stmt + `b.build()?;`)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
				t.Fatalf("incomplete builder migrated or not reported: %v", r.Warnings)
			}
		})
	}
}

func TestSetupPlatformBlocks(t *testing.T) {
	source := desktopSetupSource(`let w = state.get_webview_window("main").unwrap();
let mut b = View::from_config(state,&state.config().app.windows[1])?;
#[cfg(target_os="macos")] {
    b=b.title("Work; desk").parent(&w)?;
    b=b.hidden_title(true);
}
b.build()?.show()?;
#[cfg(target_os="macos")] w.set_title_bar_style(tauri::TitleBarStyle::Overlay).unwrap();
#[cfg(windows)] let _=w.set_title("Parent");
#[cfg(target_os="linux")] {
    let w=state.get_webview_window("tools").unwrap();
    w.set_background_color(Some(tauri::window::Color(0x24,8,10u8,255)))?;
    #[cfg(debug_assertions)] { w.set_title("Debug")?; }
}
w.set_background_color(None)?;
#[cfg(windows)] if let Some(p) = state.get_webview_window("tools") {
    p.set_title("Ready")?;
} else {
    w.set_title("Missing")?;
}`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`window1, ok := gourirt.GetWebviewWindow(app, "main")`,
		`if runtime.GOOS == "darwin" {`,
		`.Title("Work; desk").Parent(window1).HiddenTitle(true)`,
		`.Build()`,
		`.Show()`,
		`if runtime.GOOS == "darwin" {`,
		`window1.SetTitleBarStyle(gourirt.TitleBarStyleOverlay)`,
		`if runtime.GOOS == "windows" {`,
		`_ = window1.SetTitle("Parent")`,
		`if runtime.GOOS == "linux" {`,
		`gourirt.GetWebviewWindow(app, "tools")`,
		`.SetBackgroundColor(&gourirt.WindowColor{R: 36, G: 8, B: 10, A: 255})`,
		`if gourirt.IsDevelopment() {`,
		`.SetTitle("Debug")`,
		`window1.SetBackgroundColor(nil)`,
		`if runtime.GOOS == "windows" {`,
		`gourirt.GetWebviewWindow(app, "tools")`,
		`.SetTitle("Ready")`,
		`} else {`,
		`window1.SetTitle("Missing")`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupPlatformBlocksRejectPartialWork(t *testing.T) {
	const builder = `let mut b=View::new(state,"tools",tauri::WebviewUrl::default());`
	for _, stmt := range []string{
		`#[cfg(windows)] { let p=state.get_webview_window("tools").unwrap(); } p.show()?;`,
		`#[cfg(windows)] let w=state.get_webview_window("tools").unwrap(); w.show()?;`,
		`#[cfg(custom)] { w.show()?; }`,
		`#[cfg(windows)] { w.show()?; custom()?; }`,
		`#[cfg(windows)] w.set_title(dynamic()).unwrap();`,
		`#[cfg(windows)] w.set_title_bar_style(other::TitleBarStyle::Visible).unwrap();`,
		`w.set_background_color(Some(tauri::window::Color(259,3,4,5)))?;`,
		`w.set_background_color(Some(other::Color(9,3,4,5)))?;`,
		`w.set_background_color(color)?;`,
		builder + `#[cfg(unix)] { let b=b.title("new"); } b.build()?;`,
		builder + `#[cfg(unix)] { b=b.title("new"); w.hide()?; } b.build()?;`,
		builder + `#[cfg(unix)] { x=b.title("new"); } b.build()?;`,
		builder + `#[cfg(unix)] { b=b.build()?; } b.build()?;`,
		builder + `#[cfg(unix)] { b=other.title("new"); } b.build()?;`,
	} {
		t.Run(stmt, func(t *testing.T) {
			source := desktopSetupSource(`let w=state.get_webview_window("main").unwrap();` + stmt)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
				t.Fatalf("partial setup or no diagnostic: %v", r.Warnings)
			}
		})
	}
}

func TestSetupWebviewProfiles(t *testing.T) {
	source := desktopSetupSource(`let mut b=View::from_config(state,&state.config().app.windows[1])?
.data_store_identifier([0x24u8;16]).browser_accelerator_keys(false);
#[cfg(windows)] {
 b=b.profile_identifier([0x11,023,0b1100,0o22,18u8,15,6,7,8,9,10,011,12,13,14,255,]);
}
b.build()?;
View::new(state,"two",tauri::WebviewUrl::default()).profile_identifier([12u8; 16usize]).build()?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`.DataStoreIdentifier([16]byte{36, 36, 36, 36, 36, 36, 36, 36, 36, 36, 36, 36, 36, 36, 36, 36}).BrowserAcceleratorKeys(false)`,
		`if runtime.GOOS == "windows" {`,
		`.ProfileIdentifier([16]byte{17, 23, 12, 18, 18, 15, 6, 7, 8, 9, 10, 11, 12, 13, 14, 255})`,
		`.Build()`,
		`.ProfileIdentifier([16]byte{12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12}).Build()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupRejectsInvalidProfile(t *testing.T) {
	for _, opt := range []string{
		`profile_identifier(profile)`,
		`profile_identifier([1,2])`,
		`profile_identifier([1;15])`,
		`profile_identifier([1;17])`,
		`profile_identifier([256;16])`,
		`profile_identifier([value;16])`,
		`profile_identifier([0;len])`,
		`profile_identifier([0;16]; other())`,
		`data_store_identifier([1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,999])`,
		`data_store_identifier([1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17])`,
		`browser_accelerator_keys(allowed)`,
	} {
		t.Run(opt, func(t *testing.T) {
			source := desktopSetupSource(`View::new(state,"tools",tauri::WebviewUrl::default()).` + opt + `.build()?;`)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
				t.Fatalf("invalid profile or no warning: %v", r.Warnings)
			}
		})
	}
}
