package migrate

import (
	"strings"
	"testing"
)

func TestSetupApplicationControls(t *testing.T) {
	source := desktopSetupSource(`
 use tauri::{Theme as Color, DeviceEventFilter as Devices, ActivationPolicy as Policy};
 state.set_theme(Some(Color::Light));
 let editor=tauri::window::WindowBuilder::new(state,"editor").theme(Some(Color::Dark)).build()?;
 editor.set_title("ready")?;
 state.handle().set_theme(Some(Color::Dark));
 state.set_device_event_filter(Devices::Always);
 state.handle().set_device_event_filter(Devices::Unfocused);
 state.handle().set_device_event_filter(Devices::Never);
 state.set_theme(None);
 #[cfg(target_os="macos")]
 {
  state.set_activation_policy(Policy::Regular);
  state.handle().set_activation_policy(Policy::Accessory)?;
  let _=state.handle().set_activation_policy(Policy::Prohibited);
  state.set_dock_visibility(true);
  state.handle().set_dock_visibility(false).expect("dock");
  state.hide()?;
  let _=state.handle().show();
 }
 `)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		"gourirt.WithSlimSetup(", "gourirt.AppHandleFor(app)", "handle.SetTheme(gourirt.Some(gourirt.ThemeLight))",
		"gourirt.NewWindowBuilder(", ".Theme(gourirt.ThemeDark)", `.SetTitle("ready")`,
		"handle.SetTheme(gourirt.Some(gourirt.ThemeDark))",
		"handle.SetDeviceEventFilter(gourirt.DeviceEventFilterAlways)",
		"handle.SetDeviceEventFilter(gourirt.DeviceEventFilterUnfocused)",
		"handle.SetDeviceEventFilter(gourirt.DeviceEventFilterNever)",
		"handle.SetTheme(nil)", `runtime.GOOS == "darwin"`,
		"_ = handle.SetActivationPolicy(gourirt.ActivationPolicyRegular)",
		"if err := handle.SetActivationPolicy(gourirt.ActivationPolicyAccessory)",
		"_ = handle.SetActivationPolicy(gourirt.ActivationPolicyProhibited)",
		"_ = handle.SetDockVisibility(true)", "if err := handle.SetDockVisibility(false)", "if err := handle.Hide()", "_ = handle.Show()",
	} {
		_, rest, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v\n%s", want, r.Warnings, main)
		}
		main = rest
	}
	vetGenerated(t, r.OutputDir)
}

func TestStandaloneAppControls(t *testing.T) {
	for code, expected := range map[string]string{
		`state.handle().restart();`:                                                 "handle.Restart()",
		`state.handle().request_restart();`:                                         "handle.RequestRestart()",
		`state.set_theme(Some(tauri::Theme::Dark));`:                                "handle.SetTheme(gourirt.Some(gourirt.ThemeDark))",
		`state.handle().set_theme(Option::None);`:                                   "handle.SetTheme(nil)",
		`state.handle().set_device_event_filter(tauri::DeviceEventFilter::Always);`: "handle.SetDeviceEventFilter(gourirt.DeviceEventFilterAlways)",
		`#[cfg(target_os="macos")]state.set_dock_visibility(false);`:                "_ = handle.SetDockVisibility(false)",
		`#[cfg(target_os="macos")]state.handle().hide()?;`:                          "if err := handle.Hide()",
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(code))
		if !strings.Contains(main, expected) {
			t.Errorf("missing %q from %q, warnings %v", expected, code, r.Warnings)
		}
	}
}

func TestUnknownAppControlsDeferSetup(t *testing.T) {
	for _, code := range []string{
		`state.set_theme(Some(other::Theme::Dark));`,
		`state.handle().request_restart(reason);`,
		`state.request_restart();`,
		`state.handle().set_theme(read_theme());`,
		`other.set_theme(Some(tauri::Theme::Light));`,
		`state.set_device_event_filter(custom::DeviceEventFilter::Always);`,
		`state.handle().set_activation_policy(policy())?;`,
		`state.handle().set_dock_visibility(visible())?;`,
		`state.handle().show().or_else(other)?;`,
		`state.set_theme(None);record_choice();`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(`let win=state.get_webview_window("main").unwrap();win.set_title("first")?;`+code))
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "port the Rust setup callback") {
			t.Errorf("incomplete setup %s: %v", code, r.Warnings)
		}
	}
}
