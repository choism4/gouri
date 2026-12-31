package migrate

import (
	"strings"
	"testing"
)

func TestSetupWebviewURLVariants(t *testing.T) {
	const conf = `{"identifier":"org.example.webview"}`
	const cargo = `[package]
name="webview"
version="0.1.0"
[dependencies]
tauri={version="2",features=["unstable"]}
`
	const begin = `use tauri::{WebviewWindowBuilder as View,WebviewUrl as Source,Url as Address,window::WindowBuilder,webview::WebviewBuilder,LogicalPosition,LogicalSize};
use std::path::{PathBuf,Path};
use url::Url;
const HOME: &str = "about:blank#start";
fn main(){tauri::Builder::default().setup(|app|{
 let editor=View::new(app,"editor",Source::External(Address::parse(HOME)?)).build()?;
 editor.navigate("about:blank#ready".parse()?)?;
`
	const middle = `
 View::new(app,"path",Source::App(PathBuf::from("preview.html"))).build()?;
 View::new(app,"path2",Source::App(Path::new("preview.html").to_path_buf())).build()?;
 View::new(app,"doc",Source::CustomProtocol(r#"tauri://localhost/preview.html?x=(.parse())#도구"#.parse::<Address>().expect("url"))).build()?;
 let frame=WindowBuilder::new(app,"frame").build()?;
 let panel=WebviewBuilder::new("panel",Source::External("about:blank#panel".parse :: < Url > () ?));
 frame.add_child(panel,LogicalPosition::new(0.,0.),LogicalSize::new(160.,300.))?;
 frame.add_child(WebviewBuilder::new("info",Source::CustomProtocol(Url::parse("https://example.test/details")?)),LogicalPosition::new(160.,0.),LogicalSize::new(160.,300.))?;
`
	const end = `Ok(())}).run(tauri::generate_context!()).unwrap();}`
	report, main := pluginApp(t, conf, cargo, begin+middle+end)
	for _, want := range []string{
		`gourirt.NewWebviewWindowBuilderWithURL(app, "editor", gourirt.WebviewURL{Kind: gourirt.WebviewURLExternal, Value: "about:blank#start"})`,
		`.Navigate("about:blank#ready")`,
		`gourirt.NewWebviewWindowBuilder(app, "path", "preview.html")`,
		`gourirt.NewWebviewWindowBuilder(app, "path2", "preview.html")`,
		`gourirt.NewWebviewWindowBuilderWithURL(app, "doc", gourirt.WebviewURL{Kind: gourirt.WebviewURLCustomProtocol, Value: "tauri://localhost/preview.html?x=(.parse())#도구"})`,
		`gourirt.NewWebviewBuilderWithURL("panel", gourirt.WebviewURL{Kind: gourirt.WebviewURLExternal, Value: "about:blank#panel"})`,
		`gourirt.NewWebviewBuilderWithURL("info", gourirt.WebviewURL{Kind: gourirt.WebviewURLCustomProtocol, Value: "https://example.test/details"})`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s / warnings %v", want, report.Warnings)
		}
	}
	for _, bad := range []string{
		`Source::External(other::Url::parse("about:blank")?)`,
		`Source::External("about:blank".parse::<other::Url>()?)`,
		`Source::External("about:blank".parse::<Address>().unwrap_or(next()))`,
		`Source::CustomProtocol(get_url().parse()?)`,
		`Source::External("relative".parse()?)`,
		`Source::App(other::PathBuf::from("view.html"))`,
		`Source::App(PathBuf::from(current()))`,
		`Source::External(Address::parse(HOME).expect(reason()))`,
	} {
		t.Run(bad, func(t *testing.T) {
			report, main := pluginApp(t, conf, cargo, begin+strings.Replace(middle, `Source::External("about:blank#panel".parse :: < Url > () ?)`, bad, 1)+end)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partial setup or missing warning: %v", report.Warnings)
			}
		})
	}
}
