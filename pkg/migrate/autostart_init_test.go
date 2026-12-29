package migrate

import (
	"strings"
	"testing"
)

func TestMigrateAutostartInitializer(t *testing.T) {
	const cargo = `[package]
name="editor"
version="1.0.0"
[dependencies]
tauri-plugin-autostart="2"
`
	const imports = `
	use tauri_plugin_autostart::{MacosLauncher,init as launch};
	const FLAG:&'static str=r#"--restore=recent"#;
	`
	for _, tc := range []struct {
		source, want string
		manual       bool
	}{
		{`fn run(){ b.plugin(launch(MacosLauncher::LaunchAgent,Some(vec![FLAG,"edited project",]))); }`,
			`tauriplugin.Autostart(tauriplugin.AutostartArgs("--restore=recent", "edited project"))`, false},
		{`fn main(){tauri::Builder::default().plugin(tauri_plugin_autostart::init(tauri_plugin_autostart::MacosLauncher::AppleScript,None,));}`,
			`tauriplugin.Autostart(tauriplugin.AutostartAppleScript())`, false},
		{`fn run(){let plugin=launch(Default::default(),Some(vec!["--open"]));b.plugin(plugin);}`,
			`tauriplugin.Autostart(tauriplugin.AutostartArgs("--open"))`, false},
		{`fn run(){b.plugin(launch(MacosLauncher::default(),None));}`, `tauriplugin.Autostart()`, false},
		{`fn run(){b.plugin(other::init(MacosLauncher::AppleScript,None));}`, `tauriplugin.Autostart()`, false},
		{`fn run(){if enabled{b.plugin(launch(MacosLauncher::AppleScript,None));}}`, `tauriplugin.Autostart()`, true},
		{`fn run(){b.plugin(launch(MacosLauncher::AppleScript,Some(vec![FLAG,dynamic()])));}`, `tauriplugin.Autostart()`, true},
		{`fn run(){b.plugin(launch(launcher(),Some(vec![FLAG])));}`, `tauriplugin.Autostart()`, true},
		{`fn run(){b.plugin(launch(MacosLauncher::LaunchAgent,None)).plugin(tauri_plugin_autostart::Builder::new().arg(FLAG).build());}`, `tauriplugin.Autostart()`, true},
	} {
		report, main := pluginApp(t, `{"identifier":"org.example.editor"}`, cargo, imports+tc.source)
		warnings := strings.Join(report.Warnings, "\n")
		if !strings.Contains(main, tc.want) || strings.Contains(warnings, "tauriplugin.AutostartArgs") != tc.manual {
			t.Errorf("%s: missing %s or unexpected warnings: %s", tc.source, tc.want, warnings)
		}
	}
}
