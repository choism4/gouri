package migrate

import (
	"strings"
	"testing"
)

func TestMigrateNativeChildren(t *testing.T) {
	const config = `{"identifier":"org.example.native","app":{"windows":[{"label":"container","create":false},{"label":"notes","create":false,"url":"notes.html"}]}}`
	const cargo = `[package]
name="native"
version="1.0.0"
[dependencies]
tauri={version="2",features=["unstable"]}
`
	const prefix = `use tauri::{Manager, window::WindowBuilder as Frame, webview::WebviewBuilder as View, WebviewUrl as Url, LogicalPosition as Point, PhysicalSize as Size};
fn main(){tauri::Builder::default().setup(|app|{`
	const body = `
let frame=Frame::from_config(app,&app.config().app.windows[0])?.title("Main").theme(Some(tauri::Theme::Dark)).build()?;
let original=frame.clone();
let notes=View::from_config(&app.config().app.windows[1]).auto_resize().focused(false);
let view=frame.add_child(notes,Point::new(-1.0,2.5),Size::new(450,380))?;
view.set_zoom(1.25)?;
let frame=Frame::new(app.handle(),"second").parent(&original)?.inner_size(800.0,450.0).visible(false).build()?;
frame.add_child(View::new("editor",Url::App("index.html".into()))
 .initialization_script("window.opened = true;").use_https_scheme(true)
 .on_new_window(|_,_| tauri::webview::NewWindowResponse::Deny)
 .on_download(|_,_| false)
 .on_permission_request(|_,_|tauri::webview::PermissionResponse::Default)
 .on_page_load(|v,p|{ let _=v.eval("window.loaded=true;"); })
 .on_document_title_changed(|v,t|{ let _=v.emit("title",&t); let _=v.window().set_title(&t); })
 .background_color(tauri::webview::Color(1,2,3,255)),
 Point::new(0.0,0.0),Size::new(500,400),).expect("child");
let old=app.get_window("container").unwrap();
old.set_title("Notes")?;
let doc=app.handle().get_webview("editor").expect("editor");
doc.eval("window.ready = true;")?;
original.show()?;
`
	const suffix = `Ok(())}).run(tauri::generate_context!()).unwrap();}`
	r, main := pluginApp(t, config, cargo, prefix+body+suffix)
	for _, want := range []string{
		`gourirt.WindowBuilderFromConfig(app, 0).Title("Main").Theme(gourirt.ThemeDark).Build()`,
		`gourirt.WebviewBuilderFromConfig(1).AutoResize().Focused(false).Build(window1, gourirt.LogicalPosition{X: -1, Y: 2.5}, gourirt.PhysicalSize{Width: 450, Height: 380})`,
		`window4.SetZoom(1.25)`,
		`gourirt.NewWindowBuilder(app, "second").Parent(window1).InnerSize(800, 450).Visible(false).Build()`,
		`gourirt.NewWebviewBuilder("editor", "index.html").InitializationScript("window.opened = true;").UseHTTPSScheme(true).OnNewWindow(func(u gourirt.NavigationURL,`,
		`return gourirt.NewWindowDeny{}`,
		`.OnDownload(func(*gourirt.ManagedWebview, gourirt.WebviewDownloadEvent) bool { return false }).OnPermissionRequest(`,
		`return gourirt.PermissionResponseDefault`,
		`.OnPageLoad(func(view gourirt.Webview,`,
		`view.Emit("title", title)`, `view.Window().SetTitle(title)`,
		`.BackgroundColor(gourirt.WindowColor{R: 1, G: 2, B: 3, A: 255}).Build(window6,`,
		`gourirt.GetWindow(app, "container")`,
		`window8.SetTitle("Notes")`,
		`gourirt.GetWebview(app, "editor")`,
		`window10.Eval("window.ready = true;")`,
		`window1.Show()`,
	} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %s in migration: %v\n%s", want, r.Warnings, main)
		}
	}
	vetGenerated(t, r.OutputDir)
	for _, tc := range []struct{ name, from, to string }{
		{"unconsumed builder", "let notes=", `let spare=View::new("spare",Url::default());let notes=`},
		{"used twice", `let frame=Frame::new`, `frame.add_child(notes,Point::new(0,0),Size::new(1,1))?;let frame=Frame::new`},
		{"unknown dimensions", `Size::new(450,380)`, `size()?`},
		{"unknown parent", `parent(&original)`, `parent(&view)`},
		{"unknown view", `View::new("editor"`, `other::WebviewBuilder::new("editor"`},
		{"unresolved import", `Frame::new`, `other::WindowBuilder::new`},
		{"missing result", `.parent(&original)?`, `.parent(&original)`},
		{"different manager", `app.handle().get_webview`, `other.get_webview`},
		{"property belongs to parent", `view.set_zoom(1.25)`, `view.set_title("changed")`},
		{"property belongs to view", `original.show()`, `original.eval("js")`},
		{"custom event", `v.emit("title",&t)`, `save_title(t)`},
		{"misleading path", `"index.html"`, `"https://example.com"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := strings.Replace(body, tc.from, tc.to, 1)
			if changed == body {
				t.Fatal("test did not change source")
			}
			report, main := pluginApp(t, config, cargo, prefix+changed+suffix)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, " "), "window operations") {
				t.Errorf("partial migration or missing warning: %v", report.Warnings)
			}
		})
	}
}

func TestChildWebviewLayout(t *testing.T) {
	const conf = `{"identifier":"org.example.layout"}`
	const cargo = `[package]
name="layout"
version="0.1.0"
[dependencies]
tauri={version="2",features=["unstable"]}
`
	const prefix = `use tauri::{Manager, WebviewUrl, window::WindowBuilder, webview::WebviewBuilder, LogicalPosition as Point, PhysicalSize as Pixels, Size, Rect as BoxRect};
fn main(){tauri::Builder::default().setup(|app|{
 let frame=WindowBuilder::new(app,"frame").build()?;
 let dest=WindowBuilder::new(app,"docs").build()?;
 let alias=dest.clone();
 let pane=frame.add_child(WebviewBuilder::new("panel", WebviewUrl::default()),Point::new(0.,0.),Pixels::new(40,30))?;
`
	const body = `pane.reparent(&alias)?;
 pane.set_bounds(BoxRect{position:Point::new(-0.5,8.25).into(),size:Size::Physical(Pixels::new(180,120))})?;
 pane.set_auto_resize(true)?;
 let current=app.get_webview("panel").unwrap();
 current.set_auto_resize(false).ok();
 current.set_bounds(tauri::Rect{size:tauri::LogicalSize::new(10.25,64.).into(),position:tauri::PhysicalPosition::new(-2,0).into(),}).unwrap();
 current.set_bounds(BoxRect::default())?;
`
	const end = `Ok(())}).run(tauri::generate_context!()).unwrap();}`
	report, main := pluginApp(t, conf, cargo, prefix+body+end)
	for _, want := range []string{
		`"github.com/choism4/gouri/pkg/ipc/tauricmd"`,
		`.Reparent(window2)`,
		`.SetBounds(tauricmd.Rect{Position: tauricmd.Position{Logical: &tauricmd.LogicalPosition[float64]{X: -0.5, Y: 8.25}}, Size: tauricmd.Size{Physical: &tauricmd.PhysicalSize[uint32]{Width: 180, Height: 120}}})`,
		`.SetAutoResize(true)`,
		`.SetAutoResize(false)`,
		`.SetBounds(tauricmd.Rect{Position: tauricmd.Position{Physical: &tauricmd.PhysicalPosition[int32]{X: -2, Y: 0}}, Size: tauricmd.Size{Logical: &tauricmd.LogicalSize[float64]{Width: 10.25, Height: 64}}})`,
		`.SetBounds(tauricmd.DefaultRect())`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings %v", want, report.Warnings)
		}
	}
	for _, bad := range []string{
		`pane.reparent(&pane)?;`, `pane.reparent(destination())?;`, `frame.reparent(&dest)?;`, `pane.reparent(&missing)?;`, `pane.reparent(&dest).or_else(f)?;`,
		`frame.set_auto_resize(true)?;`, `pane.set_auto_resize(grow())?;`, `frame.set_bounds(BoxRect::default())?;`,
		`pane.set_bounds(other::Rect::default())?;`, `pane.set_bounds(BoxRect{size:Pixels::new(1,2).into()})?;`,
		`pane.set_bounds(BoxRect{position:Point::new(0.,1.).into(),size:Pixels::new(-1,2).into()})?;`,
		`pane.set_bounds(BoxRect{position:Point::new(0.,1.).into(),position:Point::new(2.,3.).into()})?;`,
		`pane.set_bounds(BoxRect{position:Point::new(0.,y).into(),size:Pixels::new(1,2).into()})?;`,
		`pane.set_bounds(BoxRect{position:Point::new(0.,1.).into(),size:Size::Logical(Pixels::new(1,2))})?;`,
	} {
		t.Run(bad, func(t *testing.T) {
			report, main := pluginApp(t, conf, cargo, prefix+bad+end)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partial layout or missing warning: %v", report.Warnings)
			}
		})
	}
}
