package migrate

import (
	"strings"
	"testing"
)

func TestPageLoadAndNavigation(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.webview","app":{"windows":[{"label":"main","create":false}]}}`, "", `
use tauri::{Manager, WebviewWindowBuilder, webview::PageLoadEvent as Phase};
fn main(){
 tauri::Builder::default()
  .on_page_load(|view,_|{let _=view.eval("replaced()");})
  .on_page_load(|view,payload|{
    if let Phase::Finished=payload.event() {
      if view.label()=="main" {
        let _=view.eval("window.order.push('app')");
        let _=view.emit("ready",payload.url().as_str());
      }
    }
  })
  .setup(|app|{
    WebviewWindowBuilder::from_config(app,&app.config().app.windows[0])?
     .on_navigation(|url| url.path()!="/deny.html" && (url.scheme()=="tauri" || url.host_str()==Some("tauri.localhost")))
     .on_document_title_changed(|window,title|{let _=window.set_title(&title);})
     .on_page_load(|window,payload|{
       if let Phase::Finished=payload.event(){
          let _=window.eval("window.order.push('window')");
       }
     })
     .build()?;
    Ok(())
  })
  .run(tauri::generate_context!()).unwrap();
}`)
	for _, want := range []string{
		`gourirt.WithOnWebviewPageLoad(func(view gourirt.Webview, page gourirt.PageLoadEvent)`,
		`page.Event == gourirt.PageLoadFinished && view.Label() == "main"`,
		`view.Emit("ready", page.URL)`,
		`.OnNavigation(func(u gourirt.NavigationURL) bool`,
		`u.Path() != "/deny.html"`, `u.Scheme() == "tauri"`, `u.HasHost() && u.HostStr() == "tauri.localhost"`,
		`.OnDocumentTitleChanged(func(view *gourirt.ManagedWebviewWindow, title string)`, `view.SetTitle(title)`,
		`.OnPageLoad(func(view *gourirt.ManagedWebviewWindow, page gourirt.PageLoadEvent)`,
		`view.Eval("window.order.push('window')")`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s (%v)", want, report.Warnings)
		}
	}
	if strings.Contains(main, "replaced()") || strings.Contains(strings.Join(report.Warnings, " "), "port the Rust webview callbacks") {
		t.Errorf("unexpected callback or warning %v", report.Warnings)
	}
	vetGenerated(t, report.OutputDir)
}

func TestIncompletePageHandlersStayManual(t *testing.T) {
	for _, callback := range []string{
		`.on_navigation(|url|url.scheme()=="https"&&allowed(url))`,
		`.on_navigation(|url|url.path()=="/help"||other.scheme()=="test")`,
		`.on_document_title_changed(|window,title|{let _=window.set_title(&title);save(title);})`,
		`.on_page_load(|view,event|{if let Phase::Started=other.event(){let _=view.eval("wrong()");}})`,
	} {
		report, main := pluginApp(t, `{"identifier":"org.example.webview"}`, "", `
    use tauri::{WebviewWindowBuilder,webview::PageLoadEvent as Phase};
    fn main(){
     tauri::Builder::default()
       .setup(|app|{
         WebviewWindowBuilder::from_config(app,&app.config().app.windows[0])?`+callback+`.build()?;
         Ok(())
       })
       .run(tauri::generate_context!()).unwrap();
    }`)
		if strings.Contains(main, "WebviewWindowBuilderFromConfig(") || !strings.Contains(strings.Join(report.Warnings, " "), "port the Rust webview callbacks") {
			t.Errorf("incomplete callback %s: %v", callback, report.Warnings)
		}
	}
}

func TestURLPolicyTerms(t *testing.T) {
	b := pluginBuilder{scope: newRustModule("crate")}
	for expr, want := range map[string]string{
		`url.as_str().starts_with("tauri://localhost/")`: `strings.HasPrefix(u.AsStr(),"tauri://localhost/")`,
		`!url.path().ends_with("/private")`:              `!(strings.HasSuffix(u.Path(),"/private"))`,
		`url.host_str() != None`:                         `u.HasHost()`,
		`url.host_str()==Some("")`:                       `(u.HasHost()&&u.HostStr()=="")`,
		`url.path().contains("x||y")`:                    `strings.Contains(u.Path(),"x||y")`,
	} {
		if got := b.navigationCondition("url", expr); got != want {
			t.Errorf("%s: %q instead of %q", expr, got, want)
		}
	}
}
