package migrate

import (
	"strings"
	"testing"
)

func TestMigrateStartupOptions(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 use tauri::DeviceEventFilter as Input;
 const END:&str="done');";
 fn main(){
  let boot = r#";window.trace = ['초기'];"#;
  let builder=tauri::Builder::default()
   .enable_macos_default_menu(false)
   .device_event_filter(Input::Never);
  #[cfg(target_os = "macos")]
  let builder=builder.activate_ignoring_other_apps(false);
  builder.append_invoke_initialization_script(boot)
   .append_invoke_initialization_script("window.trace.push('")
   .append_invoke_initialization_script(END)
   .setup(|app|{
    tauri::WebviewWindowBuilder::new(app,"reader",tauri::WebviewUrl::App("reader.html".into())).build()?;
    Ok(())
   })
   .run(tauri::generate_context!()).unwrap()
 }
 `)
	if strings.Contains(strings.Join(r.Warnings, " "), "WithInvokeInitializationScript") {
		t.Fatal(r.Warnings)
	}
	for _, want := range []string{
		`gourirt.WithMacOSDefaultMenu(false)`, `gourirt.WithDeviceEventFilter(gourirt.DeviceEventFilterNever)`,
		`gourirt.WithActivateIgnoringOtherApps(false)`,
		`gourirt.WithInvokeInitializationScript(";window.trace = ['초기'];")`,
		`gourirt.WithInvokeInitializationScript("window.trace.push('")`,
		`gourirt.WithInvokeInitializationScript("done');")`, `gourirt.WithSlimSetup(`, `"reader"`,
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q: %v\n%s", want, r.Warnings, main)
		}
		main = rest
	}
	vetGenerated(t, r.OutputDir)
}

func TestMigrateStartupOnly(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 fn main(){
  tauri::Builder::default().append_invoke_initialization_script("window.a=1;")
   .device_event_filter(tauri::DeviceEventFilter::Always)
   .run(tauri::generate_context!()).unwrap()
 }`)
	if !strings.Contains(main, `WithInvokeInitializationScript("window.a=1;")`) || !strings.Contains(main, "WithDeviceEventFilter(gourirt.DeviceEventFilterAlways)") || strings.Contains(main, "WithSlimSetup(") {
		t.Fatal(r.Warnings, main)
	}
}

func TestUnresolvedStartupOptions(t *testing.T) {
	for _, tc := range []struct{ decl, call string }{
		{"", "append_invoke_initialization_script(make_script())"},
		{`let mut script="not final";`, "append_invoke_initialization_script(script)"},
		{`let script="one";let script="two";`, "append_invoke_initialization_script(script)"},
		{"", "device_event_filter(other::DeviceEventFilter::Always)"},
		{"", "enable_macos_default_menu(choose())"},
		{"", "activate_ignoring_other_apps(flag)"},
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
  fn main(){
   `+tc.decl+`
   tauri::Builder::default().manage(7u32).append_invoke_initialization_script("unfinished").`+tc.call+`
    .run(tauri::generate_context!()).unwrap()
  }`)
		if strings.Contains(main, "WithInvokeInitializationScript(") || !strings.Contains(main, "WithState(uint32(7))") || !strings.Contains(strings.Join(r.Warnings, " "), "WithInvokeInitializationScript") {
			t.Fatal(tc, r.Warnings, main)
		}
	}
}

func TestPlatformBuilderScope(t *testing.T) {
	for _, statement := range []string{
		`#[cfg(target_os="windows")] let app=app.enable_macos_default_menu(false);`,
		`#[cfg(all(target_os="macos",target_arch="aarch64"))] let app=app.activate_ignoring_other_apps(false);`,
		`#[cfg(all(target_os="macos",feature="focus"))] let app=app.activate_ignoring_other_apps(false);`,
		`#[cfg(all(target_os="macos",debug_assertions))] let app=app.activate_ignoring_other_apps(false);`,
		`#[cfg(target_os="macos")] let app=app.activate_ignoring_other_apps(false).append_invoke_initialization_script("mac");`,
		`#[cfg(target_os="macos")] let app=app.activate_ignoring_other_apps(false).manage(3u32);`,
		`#[cfg(target_os="macos")] let other=app.activate_ignoring_other_apps(false);`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `fn main(){
   let app=tauri::Builder::default();
   `+statement+`
   app.run(tauri::generate_context!()).unwrap()
  }`)
		if strings.Contains(main, "WithActivateIgnoringOtherApps(") || strings.Contains(main, "WithMacOSDefaultMenu(") || strings.Contains(main, "WithState(") || strings.Contains(main, "WithInvokeInitializationScript(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithInvokeInitializationScript") {
			t.Fatal(statement, r.Warnings, main)
		}
	}
}

func TestMigrateAnyThread(t *testing.T) {
	for _, tc := range []struct{ attr, want string }{
		{"", "gourirt.WithAnyThread()"},
		{"#[cfg(windows)]", `if runtime.GOOS == "windows"`},
		{`#[cfg(target_os="linux")]`, `if runtime.GOOS == "linux"`},
		{`#[cfg(any(windows,target_os="linux"))]`, `runtime.GOOS == "windows" || runtime.GOOS == "linux"`},
		{`#[cfg(not(target_os="macos"))]`, `runtime.GOOS == "darwin"`},
	} {
		t.Run(tc.attr, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `use tauri::Manager;
fn main(){
 let app=tauri::Builder::default();
 `+tc.attr+`
 let app=app.any_thread();
 #[cfg(target_os="macos")]
 let app=app.enable_macos_default_menu(false);
 app.setup(|app|{app.get_webview_window("main").unwrap().set_title("Worker")?;Ok(())})
 .run(tauri::generate_context!()).unwrap();
}`)
			if strings.Count(main, "gourirt.WithAnyThread()") != 1 || !strings.Contains(main, tc.want) || !strings.Contains(main, `WithMacOSDefaultMenu(false)`) || !strings.Contains(main, `.SetTitle("Worker")`) || strings.Contains(strings.Join(r.Warnings, " "), "WithAnyThread") {
				t.Fatalf("expected %q, warnings %v", tc.want, r.Warnings)
			}
			if strings.Contains(tc.attr, "any(") {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}

func TestAnyThreadConditionalScope(t *testing.T) {
	for _, stmt := range []string{
		`#[cfg(windows)] let app=app.any_thread().append_invoke_initialization_script("windows");`,
		`#[cfg(all(feature="custom", windows))] let app=app.any_thread();`,
		`#[cfg(windows)] let other=app.any_thread();`,
		`#[cfg(windows)] let app=app.on_page_load(|_,_|{}).any_thread();`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `fn main(){let app=tauri::Builder::default();`+stmt+` app.run(tauri::generate_context!()).unwrap();}`)
		if strings.Contains(main, "WithAnyThread(") || strings.Contains(main, "WithInvokeInitializationScript(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithAnyThread") {
			t.Fatal(stmt, r.Warnings)
		}
	}
}

func TestMigrateInvokeSystem(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 const END:&str=r#"joined');"#;
 fn main(){
  let code=r#"window.calls=[];"#;
  tauri::Builder::default()
   .append_invoke_initialization_script("before();")
   .invoke_system("")
   .append_invoke_initialization_script("other();")
   .invoke_system(code)
   .append_invoke_initialization_script("calls.push('")
   .append_invoke_initialization_script(END)
   .run(tauri::generate_context!()).unwrap()
 }`)
	if strings.Contains(strings.Join(r.Warnings, " "), "WithInvokeSystem") {
		t.Fatal(r.Warnings)
	}
	for _, want := range []string{
		`gourirt.WithInvokeInitializationScript("before();")`,
		`gourirt.WithInvokeSystem("")`,
		`gourirt.WithInvokeInitializationScript("other();")`,
		`gourirt.WithInvokeSystem("window.calls=[];")`,
		`gourirt.WithInvokeInitializationScript("calls.push('")`,
		`gourirt.WithInvokeInitializationScript("joined');")`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %s, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestUnresolvedInvokeSystem(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `
 fn main(){
  tauri::Builder::default()
   .invoke_system("old();")
   .invoke_system(choose())
   .append_invoke_initialization_script("final();")
   .run(tauri::generate_context!()).unwrap()
 }`)
	if !strings.Contains(strings.Join(r.Warnings, " "), "WithInvokeSystem") || strings.Contains(main, "WithInvokeSystem(") || strings.Contains(main, "WithInvokeInitializationScript(") {
		t.Fatal(r.Warnings)
	}
}
