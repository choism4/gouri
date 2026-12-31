package migrate

import (
	"strings"
	"testing"
)

func TestSetupRuntimeCapabilities(t *testing.T) {
	source := `const EDITOR: &str = "editor";
 const FILE: &str = r#"{"identifier":"json","windows":["main"],"permissions":["core:window:allow-set-title"]}"#;
 ` + desktopSetupSource(`
 use tauri::{ipc::CapabilityBuilder as Grant,utils::platform::Target as OS};
 state.add_capability(FILE)?;
 state.handle().add_capability(Grant::new(EDITOR)
 .window("main").windows(["edit-*","two"])
 .webview("tools").webviews(vec!["a","b"]).local(false)
 .remote("https://example.org".to_string())
 .permission("core:window:allow-inner-size")
 .permission_scoped("fs:allow-read-file",vec!["$HOME/docs/*"],vec!["$HOME/docs/private"])
 .platform(OS::Linux).platforms([OS::Windows,OS::MacOS,OS::Ios,OS::Android])
 ).expect("editor");
 let _=state.add_capability(tauri::ipc::CapabilityBuilder::new("empty").permission_scoped("fs:scope",vec!["one"],vec![]));
 `)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`if err := handle.AddCapability(gourirt.RawCapability("{\"identifier\":\"json\"`,
		`if err := handle.AddCapability(gourirt.NewCapabilityBuilder("editor")`,
		`.Window("main").Windows([]string{"edit-*", "two"})`,
		`.Webview("tools").Webviews([]string{"a", "b"}).Local(false)`,
		`.Remote("https://example.org").Permission("core:window:allow-inner-size")`,
		`.PermissionScoped("fs:allow-read-file", []any{"$HOME/docs/*"}, []any{"$HOME/docs/private"})`,
		`.Platform(gourirt.PlatformLinux).Platforms([]gourirt.CapabilityPlatform{gourirt.PlatformWindows, gourirt.PlatformMacOS, gourirt.PlatformIOS, gourirt.PlatformAndroid})`,
		`_ = handle.AddCapability(gourirt.NewCapabilityBuilder("empty").PermissionScoped("fs:scope", []any{"one"}, []any{}))`,
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
		main = rest
	}
	vetGenerated(t, r.OutputDir)
}
func TestDeferUnresolvedRuntimeCapabilities(t *testing.T) {
	for _, expr := range []string{
		`read_capability()`,
		`include_str!("../missing.json")`,
		`other::CapabilityBuilder::new("test")`,
		`tauri::ipc::CapabilityBuilder::new("test").window(current())`,
		`tauri::ipc::CapabilityBuilder::new("test").permission("fs:scope").platform(other::Target::Linux)`,
		`tauri::ipc::CapabilityBuilder::new("test").permission("fs:scope").platforms([tauri::utils::platform::Target::Windows, unknown()])`,
		`tauri::ipc::CapabilityBuilder::new("test").permission("fs:scope").local(active())`,
		`tauri::ipc::CapabilityBuilder::new("test").windows(["first", next()])`,
		`tauri::ipc::CapabilityBuilder::new("test").permission_scoped("fs:scope", vec!["ok"],denied())`,
		`tauri::ipc::CapabilityBuilder::new("test").permissions_from_env()`,
		`tauri::ipc::CapabilityBuilder::new("test").window("main").finish()?`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(`state.add_capability(tauri::ipc::CapabilityBuilder::new("early"))?; state.add_capability(`+expr+`)?;`))
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "port the Rust setup callback") {
			t.Errorf("incomplete grant from %s: %v", expr, r.Warnings)
		}
	}
}
