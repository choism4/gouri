package migrate

import (
	"strings"
	"testing"
)

func TestSetupTypedConstants(t *testing.T) {
	source := `mod sizes{
 pub const WIDTH:f64=582.5;
 pub const HEIGHT:f64=351.;
 pub const DOC_WIDTH:u32=573;
 pub const DOC_HEIGHT:u32=334;
 pub const RESIZE:bool=false;
 pub const RESIZE_OTHER:bool=!RESIZE;
 pub const RELEASE:bool=!cfg!(debug_assertions);
 }
 use sizes::{DOC_WIDTH as PRIMARY,DOC_HEIGHT,RESIZE as ADJUST};
 const READER_WIDTH:f64=sizes::WIDTH;
 const ZOOM:f64=1.25_f64;
 const LEFT:i32=-14i32;
 const TOP:i32=0;
 const SHOW_DOCK:bool=true;
 ` + desktopSetupSource(`let editor=state.get_webview_window("main").unwrap();
 editor.set_size(tauri::PhysicalSize::new(PRIMARY,DOC_HEIGHT))?;
 editor.set_position(tauri::PhysicalPosition::new(LEFT,TOP))?;
 editor.set_zoom(ZOOM)?;
 editor.set_resizable(ADJUST)?;
 #[cfg(target_os="macos")] state.set_dock_visibility(SHOW_DOCK);
 View::from_config(state,&state.config().app.windows[1])?
  .inner_size(READER_WIDTH,sizes::HEIGHT)
  .decorations(sizes::RELEASE)
  .resizable(sizes::RESIZE_OTHER)
  .devtools(cfg!(debug_assertions))
  .visible(!cfg!(target_os="linux"))
  .build()?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{`.SetSize(gourirt.PhysicalSize{Width: 573, Height: 334})`, `.SetPosition(gourirt.PhysicalPosition{X: -14, Y: 0})`, `.SetZoom(1.25)`, `.SetResizable(false)`, `.SetDockVisibility(true)`, `.InnerSize(582.5, 351)`, `.Decorations(!(gourirt.IsDevelopment()))`, `.Resizable(true)`, `.Devtools(gourirt.IsDevelopment())`, `.Visible(!(runtime.GOOS == "linux"))`} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupBuildCondition(t *testing.T) {
	cargo := setupActionsCargo + `
[features]
default=["frameless"]
frameless=[]
[profile.release.package.edit]
debug-assertions=true
`
	source := `const CHROME:bool=!cfg!(feature="frameless");
 fn main(){
 let builder=tauri::Builder::default().enable_macos_default_menu(CHROME);
 #[cfg(target_vendor="apple")]
 let builder=builder.activate_ignoring_other_apps(!CHROME);
 builder.setup(|app|{
 tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[1])?
  .decorations(CHROME).resizable(cfg!(all(debug_assertions,feature="frameless"))).build()?;
 Ok(())
 }).run(tauri::generate_context!()).unwrap();
 }`
	r, main := pluginApp(t, setupActionsConfig, cargo, source)
	for _, want := range []string{`WithMacOSDefaultMenu(false)`, `WithActivateIgnoringOtherApps(true)`, `.Decorations(false).Resizable(true)`} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestUnresolvedSetupConstant(t *testing.T) {
	for _, tc := range []struct{ decl, option string }{
		{`const FLAG:bool=!OTHER; const OTHER:bool=FLAG;`, "visible(FLAG)"},
		{`const FLAG:bool=read_flag();`, "visible(!FLAG)"},
		{`#[cfg(unix)] const FLAG:bool=true;`, "visible(FLAG)"},
		{`const WIDTH:f32=215.0;`, "inner_size(WIDTH,310.)"},
		{`const WIDTH:f64=2.*280.;`, "inner_size(WIDTH,310.)"},
		{`const WIDTH:f64=215.0;`, "visible(WIDTH)"},
		{"", "resizable(cfg!(custom))"},
		{"", "resizable(cfg!(windows) || condition())"},
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, tc.decl+"\n"+desktopSetupSource(`View::from_config(state,&state.config().app.windows[1])?.`+tc.option+`.build()?;`))
		if strings.Contains(main, "WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
			t.Errorf("unexpected setup for %q, warnings %v", tc, r.Warnings)
		}
	}
}
