package migrate

import (
	"strings"
	"testing"
)

func TestDesktopContextWebviews(t *testing.T) {
	const src = `use tauri::{WebviewUrl as Page,Theme};
 use tauri::utils::config::Color;
 fn main(){
    let mut ctx=tauri::generate_context!();
    let win=&mut ctx.config_mut().app.windows[0];
    win.title="Start".into();
    BODY
    tauri::Builder::default().run(ctx).unwrap();
 }`
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"app page", `win.url=Page::App("editor/new.html?tab=edit#preview".into());win.user_agent=Some("Reader/1".into());`, []string{`URL = "editor/new.html?tab=edit#preview"`, `UserAgent = "Reader/1"`, "EmptyUserAgent = false"}},
		{"unmodified browser", `win.url=Page::default();win.user_agent=None;win.devtools=None;`, []string{`URL = "index.html"`, `UserAgent = ""`, "EmptyUserAgent = false", "Devtools = nil"}},
		{"empty user agent", `win.user_agent=Some("".into());`, []string{"EmptyUserAgent = true"}},
		{"style", `win.theme=Some(Theme::Dark);win.background_color=Some(Color(0xf,2,0,127));win.title_bar_style=tauri::TitleBarStyle::Overlay;`, []string{`Theme = "dark"`, `BackgroundColor = "#0f02007f"`, `TitleBarStyle = "Overlay"`}},
		{"clear style", `win.theme=None;win.background_color=None;`, []string{`Theme = ""`, `BackgroundColor = ""`}},
		{"names", `win.label="help".into();win.parent=Some("main".into());win.tabbing_identifier=Some("editor".into());win.window_classname=Some("Settings".into());win.additional_browser_args=None;`, []string{`Label = "help"`, "Parent = &v", "WindowClassname = &v", "TabbingIdentifier = &v", "AdditionalBrowserArgs = nil"}},
		{"storage", `win.data_directory=Some(std::path::PathBuf::from("work"));win.data_store_identifier=Some([7;16]);win.profile_identifier=None;`, []string{"DataDirectory = &v", "DataStoreIdentifier = &", "ProfileIdentifier = nil", "[16]byte{"}},
		{"flags", `win.devtools=Some(false);win.zoom_hotkeys_enabled=true;win.javascript_disabled=true;win.allow_link_preview=false;win.use_https_scheme=true;win.general_autofill_enabled=false;win.browser_accelerator_keys=false;win.no_redirection_bitmap=true;win.browser_extensions_enabled=true;win.disable_input_accessory_view=true;win.limit_navigations_to_app_bound_domains=true;`, []string{"Devtools = &v", "JavaScriptDisabled = true", "UseHTTPSScheme = true", "GeneralAutofillEnabled = &v", "BrowserAcceleratorKeys = &v"}},
		{"platform flags", `win.devtools=Some(cfg!(debug_assertions));win.use_https_scheme=cfg!(windows);win.javascript_disabled=cfg!(target_os="linux");`, []string{"gourirt.IsDevelopment()", `UseHTTPSScheme = runtime.GOOS == "windows"`, `JavaScriptDisabled = runtime.GOOS == "linux"`}},
		{"unknown url", `win.url=Page::App(read_location());`, nil},
		{"ambiguous app URL", `win.url=Page::App("app://files".into());`, nil},
		{"other enum", `win.url=other::WebviewUrl::App("home.html".into());`, nil},
		{"computed policy", `win.devtools=Some(can_debug());`, nil},
		{"incomplete store", `win.data_store_identifier=Some([0,1,2]);`, nil},
		{"unknown color", `win.background_color=Some(other::Color(1,2,3,4));`, nil},
		{"not a theme", `win.theme=Some(other::Theme::Light);`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, strings.Replace(src, "BODY", tc.body, 1))
			warning := strings.Contains(strings.Join(r.Warnings, " "), "config_mut")
			if warning != (tc.want == nil) || strings.Contains(main, `Title = "Start"`) == warning {
				t.Fatalf("incomplete context translation: %v", r.Warnings)
			}
			for _, part := range tc.want {
				if !strings.Contains(main, part) {
					t.Errorf("missing %q", part)
				}
			}
			if tc.name == "storage" || tc.name == "flags" || tc.name == "app page" || tc.name == "platform flags" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
