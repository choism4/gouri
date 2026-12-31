package migrate

import (
	"strings"
	"testing"
)

const popupAppConfig = `{"identifier":"org.example.reader","app":{"windows":[]}}`
const managedPopup = `use tauri::webview::NewWindowResponse as Choice;
use tauri::{WebviewWindowBuilder as Window, WebviewUrl as Page};
fn main(){
 tauri::Builder::default().setup(|app|{
   let owner=app.handle().clone();
   let editor=Window::new(app,"editor",Page::default())
     .on_new_window(move |target, features| {
       let builder=Window::new(&owner, "preview", Page::External("about:blank".parse().unwrap()))
         .window_features(features)
         .on_document_title_changed(|child,title|{child.set_title(&title).unwrap();})
         .title(target.as_str());
       let window=builder.build().unwrap();
       Choice::Create { window }
     }).build()?;
   editor.set_resizable(false)?;
   Ok(())
 }).run(tauri::generate_context!()).unwrap()
}`

func TestMigrateManagedPopup(t *testing.T) {
	for _, tt := range []struct {
		body    string
		options []string
	}{
		{managedPopup, []string{"OnDocumentTitleChanged(", "view.SetTitle(title)", "Title(u.AsStr())"}},
		{`use tauri::{webview::WebviewWindowBuilder,utils::config::WebviewUrl};
 use tauri::webview::NewWindowResponse;
 fn main(){tauri::Builder::default().setup(|app|{
   let owner=app.handle().clone();
   let editor=WebviewWindowBuilder::new(app,"editor",WebviewUrl::default())
    .on_new_window(move |url,request| if url.scheme()=="tauri" && url.path()=="/preview"{
     NewWindowResponse::Create {
      window:WebviewWindowBuilder::new(&owner,"preview",WebviewUrl::External("about:blank".parse().unwrap())).window_features(request).inner_size(432.,296.).resizable(false).build().expect("preview"),
     }
    }else{NewWindowResponse::Deny}).build()?;
   editor.set_resizable(false)?;
   Ok(())
 }).run(tauri::generate_context!()).unwrap()}`, []string{`u.Scheme() == "tauri" && u.Path() == "/preview"`, ".InnerSize(", ".Resizable(false)"}},
	} {
		report, main := pluginApp(t, popupAppConfig, "", tt.body)
		for _, part := range append([]string{"gourirt.WithSlimSetup(", ".OnNewWindow(", "gourirt.NewWebviewWindowBuilderWithURL(", `"preview"`, `Value: "about:blank"`, ".WindowFeatures(features)", "BuildManaged()", "return gourirt.NewWindowDeny{}", "return gourirt.NewWindowCreate{Window: popup}", "SetResizable(false)"}, tt.options...) {
			if !strings.Contains(main, part) {
				t.Errorf("missing %q, warnings: %v", part, report.Warnings)
			}
		}
		if strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Error(report.Warnings)
		}
		vetGenerated(t, report.OutputDir)
	}
}

func TestUnsupportedManagedPopup(t *testing.T) {
	for _, change := range [][2]string{
		{"app.handle().clone()", "other.handle().clone()"},
		{`Window::new(&owner`, `another::WebviewWindowBuilder::new(&owner`},
		{"Page::External", "other::WebviewUrl::External"},
		{"owner=app", "app=app"},
		{"&owner,", "&another,"},
		{"target, features", "target, owner"},
		{"window_features(features)", "window_features(other)"},
		{"title(target.as_str())", "title(dynamic(target))"},
		{"let window=builder", "track();let window=builder"},
		{"let window=builder", "let ignored=register();let window=builder"},
		{"builder.build()", "other.build()"},
		{"builder.build()", "builder.unknown().build()"},
		{"build().unwrap()", "build().unwrap().into_inner()"},
		{"{ window }", "{ window: other }"},
		{"{ window }", "{ window, other }"},
		{"Choice::Create { window }", "if check(target) {Choice::Create {window}}else{Choice::Deny}"},
		{"Choice::Create { window }", "choose(window)"},
		{"let editor=Window", "other_work();let editor=Window"},
		{"title(target.as_str());", "title(target.as_str());let owner=other;"},
	} {
		modified := strings.Replace(managedPopup, change[0], change[1], 1)
		if modified == managedPopup {
			t.Fatal(change)
		}
		report, main := pluginApp(t, popupAppConfig, "", modified)
		if strings.Contains(main, "gourirt.WithSlimSetup(") || strings.Contains(main, ".BuildManaged(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Errorf("partial setup for %q: %v", change, report.Warnings)
		}
	}
}

func TestForeignPopupBuilder(t *testing.T) {
	source := strings.Replace(managedPopup, "tauri::{WebviewWindowBuilder as Window", "another::{WebviewWindowBuilder as Window", 1)
	report, main := pluginApp(t, popupAppConfig, "", source)
	if strings.Contains(main, "gourirt.WithSlimSetup(") || strings.Contains(main, ".BuildManaged(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "OnNewWindow") {
		t.Errorf("foreign builder treated as a Tauri window: %v", report.Warnings)
	}
}

func TestPopupOpenerHandles(t *testing.T) {
	for _, form := range []struct{ method, field string }{
		{"with_related_view", "webview"},
		{"with_environment", "environment"},
		{"with_webview_configuration", "target_configuration"},
	} {
		call := form.method + "(features.opener()." + form.field + ".clone())"
		source := strings.Replace(managedPopup, "window_features(features)", call, 1)
		report, main := pluginApp(t, popupAppConfig, "", source)
		if !strings.Contains(main, ".WithOpener(features.Opener())") || strings.Contains(main, ".WindowFeatures(features)") || strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Errorf("missing %s: %v", call, report.Warnings)
		}
		if form.field == "webview" {
			vetGenerated(t, report.OutputDir)
		}
		for _, other := range []string{"another.opener()." + form.field + ".clone()", "features.opener().unrelated.clone()", "choose(features)"} {
			report, main := pluginApp(t, popupAppConfig, "", strings.Replace(source, call, form.method+"("+other+")", 1))
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Errorf("used %s: %v", other, report.Warnings)
			}
		}
	}
}

func TestChildWebviewManagedPopup(t *testing.T) {
	const cargo = `[package]
name="reader"
version="1.0.0"
[dependencies]
tauri={version="2",features=["unstable"]}
`
	const prefix = `use tauri::{window::WindowBuilder, webview::{WebviewBuilder,NewWindowResponse}, WebviewWindowBuilder,WebviewUrl,LogicalPosition,LogicalSize};
fn main(){tauri::Builder::default().setup(|app|{
 let frame=WindowBuilder::new(app,"main").build()?;
 let owner=app.handle().clone();
`
	const builder = `WebviewBuilder::new("editor",WebviewUrl::App("index.html".into()))
   .on_new_window(move |url,features|{
     let window=WebviewWindowBuilder::new(&owner,"preview",WebviewUrl::External("about:blank".parse().unwrap()))
       .window_features(features).title(url.as_str()).build().unwrap();
     NewWindowResponse::Create { window }
   })`
	const suffix = `,LogicalPosition::new(0.,0.),LogicalSize::new(560.,460.))?;
 Ok(())
}).run(tauri::generate_context!()).unwrap()}`
	for _, body := range []string{
		"let reader=" + builder + ";frame.add_child(reader",
		"frame.add_child(" + builder,
	} {
		source := prefix + body + suffix
		report, main := pluginApp(t, popupAppConfig, cargo, source)
		for _, want := range []string{`NewWindowBuilder(app, "main")`, `NewWebviewBuilder("editor", "index.html").OnNewWindow(`, `.WindowFeatures(features).Title(u.AsStr())`, `return gourirt.NewWindowCreate{Window: popup}`, `.Build(window1, gourirt.LogicalPosition`} {
			if !strings.Contains(main, want) {
				t.Errorf("child missing %q: %v", want, report.Warnings)
			}
		}
		vetGenerated(t, report.OutputDir)
		for _, invalid := range []string{
			strings.Replace(source, "frame.add_child", "other.add_child", 1),
			strings.Replace(source, "&owner", "&another", 1),
			strings.Replace(source, "let window=", "track();let window=", 1),
			strings.Replace(source, builder, `WebviewBuilder::new("editor",WebviewUrl::default()).on_new_window(|_,_| NewWindowResponse::Deny)`, 1),
		} {
			report, main := pluginApp(t, popupAppConfig, cargo, invalid)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Errorf("partial child creation: %v", report.Warnings)
			}
		}
	}
}
