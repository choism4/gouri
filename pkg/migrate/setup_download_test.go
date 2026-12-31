package migrate

import (
	"strings"
	"testing"
)

const downloadSetup = `use tauri::{Emitter,webview::DownloadEvent as Transfer};
fn main(){
 tauri::Builder::default().setup(|app|{
  tauri::WebviewWindowBuilder::new(app,"main",tauri::WebviewUrl::default())
    .on_download(|view,event| match event {
     Transfer::Requested{url,destination}=>{
       view.emit("requested", url.scheme()).unwrap();
       destination.set_file_name("chapter 1.txt");
       url.scheme()=="data" && !url.path().ends_with(".tmp")
     },
     Transfer::Finished{success,path,..}=>{
       view.emit("finished", success).unwrap();
       view.emit("saved",path.is_some()).unwrap();
       success && path.is_some()
     }
     _=>false,
    }).build()?;
  Ok(())
 }).run(tauri::generate_context!()).unwrap()
}`

func TestDownloadDecision(t *testing.T) {
	const fieldAliases = `use tauri::webview::DownloadEvent;
 fn main(){tauri::Builder::default().setup(|app|{
 tauri::WebviewWindowBuilder::new(app,"main",tauri::WebviewUrl::default()).on_download(|view,ev|{
   match ev{
     DownloadEvent::Requested{url:u,destination:file}=>{
       let _=view.emit("path",u.path());
       *file=std::path::PathBuf::from("/example/chapter.txt");
       file.set_file_name("부록.txt");
     }
     DownloadEvent::Finished{success:done,path:dest,..}=>{
       let _=view.emit("saved",dest.is_some());
       let _=view.emit("done",done);
     }
     _=>{}
   }
   true
 }).build()?;Ok(())
 }).run(tauri::generate_context!()).unwrap()}`
	for _, tc := range []struct {
		body        string
		expressions []string
	}{
		{downloadSetup, []string{`Emit("requested", e.URL.Scheme())`, `e.SetFileName("chapter 1.txt")`, `u.Scheme() == "data"`, `strings.HasSuffix(u.Path(), ".tmp")`, `Emit("finished", e.Success)`, `Emit("saved", e.Path != nil)`, "e.Success && e.Path != nil"}},
		{fieldAliases, []string{`Emit("path", e.URL.Path())`, `*e.Destination = "/example/chapter.txt"`, `e.SetFileName("부록.txt")`, `Emit("saved", e.Path != nil)`, `Emit("done", e.Success)`}},
	} {
		report, main := pluginApp(t, `{"identifier":"org.example.download","app":{"windows":[]}}`, "", tc.body)
		if strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Fatal(report.Warnings)
		}
		for _, part := range []string{"OnDownload(", "case gourirt.DownloadEventRequested:", "case gourirt.DownloadEventFinished:"} {
			if !strings.Contains(main, part) {
				t.Fatalf("missing %s", part)
			}
		}
		remaining := main
		for _, expr := range tc.expressions {
			_, after, ok := strings.Cut(remaining, expr)
			if !ok {
				t.Fatalf("missing or out of order %q in %s", expr, remaining[:min(850, len(remaining))])
			}
			remaining = after
		}
		vetGenerated(t, report.OutputDir)
	}
}

func TestUnresolvedDownloadDecision(t *testing.T) {
	for _, change := range [][2]string{
		{"_=>false,", ""}, {"_=>false,", "_=>permit(view),"},
		{"match event", "match other"}, {"Transfer::Requested", "external::DownloadEvent::Requested"},
		{"Transfer::Finished", "other::Finished"}, {"success,path,..", "success,path:success,.."},
		{"url,destination", "url,unknown"}, {"{url,destination}=>", "{url,destination} if ok =>"},
		{"destination.set_file_name", "other.set_file_name"},
		{`"chapter 1.txt"`, "pick_name()"},
		{"destination.set_file_name", "log();destination.set_file_name"},
		{"destination.set_file_name", "view.navigate(url.clone()).unwrap();destination.set_file_name"},
		{"url.scheme()==", "endpoint.scheme()== "}, {" && !url.path()", " && allowed(view) && !url.path()"},
		{"success && path.is_some()", "success && check_file(path)"},
		{"view.emit(\"finished\", success)", "view.emit(\"finished\", postprocess(success))"},
		{"path.is_some()).unwrap();", "path.is_some()).unwrap();notify();"},
	} {
		source := strings.Replace(downloadSetup, change[0], change[1], 1)
		if source == downloadSetup {
			t.Fatal(change)
		}
		report, main := pluginApp(t, `{"identifier":"org.example.download","app":{"windows":[]}}`, "", source)
		if strings.Contains(main, "gourirt.WithSlimSetup(") || strings.Contains(main, ".OnDownload(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Errorf("partial policy for %v: %v", change, report.Warnings)
		}
	}
}
