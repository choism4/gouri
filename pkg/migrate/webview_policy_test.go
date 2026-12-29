package migrate

import (
	"strings"
	"testing"
)

func TestMigrateWebviewPolicies(t *testing.T) {
	const config = `{"identifier":"org.example.links","app":{"windows":[]}}`
	const body = `use tauri::webview::{NewWindowResponse as Popup,PermissionKind as Kind,PermissionResponse as Decision};
#[tauri::command]
fn finish(text:String){println!("__WIRE__{}",text);std::process::exit(0)}
fn main(){
 tauri::Builder::default().setup(|app|{
 tauri::WebviewWindowBuilder::new(app,"main",tauri::WebviewUrl::default())
  .title("Editor")
  .on_new_window(|url,_| if url.scheme()=="tauri" && url.path().starts_with("/share/"){Popup::Allow}else{Popup::Deny})
  .on_download(|_,_| false)
  .on_permission_request(|_,kind|match kind{
   Kind::Notifications | Kind::Camera=>Decision::Deny,
   _=>Decision::Default,
  })
  .build()?;
  Ok(())
 }).invoke_handler(tauri::generate_handler![finish]).run(tauri::generate_context!()).unwrap()
}`
	report, main := pluginApp(t, config, "", body)
	for _, want := range []string{"OnNewWindow(", "OnDownload(", "OnPermissionRequest(", `u.Scheme() == "tauri" && strings.HasPrefix(u.Path(), "/share/")`, "gourirt.NewWindowDeny{}", "gourirt.NewWindowAllow{}", "case gourirt.PermissionKindNotifications, gourirt.PermissionKindCamera:", "return gourirt.PermissionResponseDeny", "return gourirt.PermissionResponseDefault"} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings: %v", want, report.Warnings)
		}
	}
	if warnings := strings.Join(report.Warnings, "\n"); strings.Contains(warnings, "original page load") || strings.Contains(warnings, "WithSetup") {
		t.Errorf("complete setup marked manual: %s", warnings)
	}
	vetGenerated(t, report.OutputDir)
	for _, change := range [][2]string{
		{"Popup::Deny", "decide(url)"},
		{"Popup::Allow", "{track(); Popup::Allow}"},
		{"Kind::Notifications", "Kind::Unknown"},
		{"_=>Decision::Default,", ""},
		{"Kind::Camera", "Kind::Camera if enabled"},
		{"false)", "allow(view))"},
	} {
		modified := strings.Replace(body, change[0], change[1], 1)
		if modified == body {
			t.Fatal(change)
		}
		report, main := pluginApp(t, config, "", modified)
		if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Errorf("part of a custom decision was generated for %v: %v", change, report.Warnings)
		}
	}
}
