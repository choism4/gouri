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
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Errorf("part of a custom decision was generated for %v: %v", change, report.Warnings)
		}
	}
}

func TestMigrateAppPermissionRequest(t *testing.T) {
	const prelude = `use tauri::Manager;
use tauri::webview::{PermissionKind as Kind,PermissionResponse as Policy};
fn main(){tauri::Builder::default()
 .on_permission_request(|_,_| Policy::Allow)
 .on_permission_request(`
	const end = `,)
 .setup(|app| {
  app.get_webview_window("main").unwrap().set_title("Ready")?;
  tauri::WebviewWindowBuilder::new(app,"reader",tauri::WebviewUrl::default())
   .on_permission_request(|_,_| Policy::Default)
   .build()?;
  Ok(())
 })
 .run(tauri::generate_context!()).unwrap();}
`
	for _, tc := range []struct{ body, want string }{
		{`|_,kind| match kind {Kind::Geolocation | Kind::Camera => Policy::Deny, _ => Policy::Default}`, `case gourirt.PermissionKindGeolocation, gourirt.PermissionKindCamera:`},
		{`|v,k| if v.label()=="reader" && k==Kind::Notifications {Policy::Deny} else {Policy::Default}`, `view.Label() == "reader" && k == gourirt.PermissionKindNotifications`},
		{`|v,k| if matches!(k,Kind::Camera|Kind::Microphone) && v.label()!="main" {Policy::Deny} else {Policy::Default}`, `k == gourirt.PermissionKindCamera || k == gourirt.PermissionKindMicrophone`},
		{`|v,k| match k{Kind::Sensors => if v.label()=="map" {Policy::Default} else {Policy::Deny}, _ => Policy::Default}`, `view.Label() == "map"`},
		{`|_,_| Policy::Deny`, `return gourirt.PermissionResponseDeny`},
		{`|v,k| { log(v,k); Policy::Default }`, ""},
		{`|v,k| if k==Kind::Notifications && trusted(v){Policy::Allow} else {Policy::Default}`, ""},
		{`|_,k| match k {Kind::Camera=>Policy::Deny, _ => ask()}`, ""},
		{`|_,k| if matches!(k, Kind::Sensors | other::Gps) {Policy::Allow} else {Policy::Deny}`, ""},
		{`|_,k| if k==other::Notifications {Policy::Allow} else {Policy::Default}`, ""},
	} {
		t.Run(tc.body, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, prelude+tc.body+end)
			if !strings.Contains(main, `.SetTitle("Ready")`) || !strings.Contains(main, `.OnPermissionRequest(`) || strings.Contains(main, "PermissionResponseAllow") {
				t.Fatalf("lost setup, or retained a replaced rule: %v", r.Warnings)
			}
			n := strings.Count(main, "WithOnPermissionRequest(")
			manual := strings.Contains(strings.Join(r.Warnings, " "), "WithOnPermissionRequest")
			if tc.want == "" {
				if !manual || n != 0 {
					t.Errorf("partially translated decision: %d handlers, warnings %v", n, r.Warnings)
				}
				return
			}
			if n != 1 || manual || !strings.Contains(main, tc.want) {
				t.Errorf("want %q, handlers %d, warnings %v", tc.want, n, r.Warnings)
			}
			if strings.Contains(tc.body, "matches!(") {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}

func TestStandaloneAppPermission(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `fn main(){
 tauri::Builder::default().on_permission_request(|_,_|tauri::webview::PermissionResponse::Deny).run(tauri::generate_context!()).unwrap();
 }`)
	if !strings.Contains(main, "WithOnPermissionRequest(") || strings.Contains(strings.Join(r.Warnings, " "), "webview callbacks") {
		t.Fatal(r.Warnings)
	}
}
