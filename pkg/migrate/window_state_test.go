package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const windowCargo = `[package]
name = "layouts"
version = "1.0.0"
[dependencies]
tauri-plugin-window-state = "2"
`

func TestWindowStateBuilder(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.layouts"}`, windowCargo, `
        use crate::paths as names;
        mod paths {pub const LAYOUTS:&str="chosen.json";pub const HIDDEN:&str="picker";}
        mod setup {
        use super::*;
        use tauri_plugin_window_state::{Builder as Layouts, StateFlags as Keep};
        fn run() {
            let _ = "tauri_plugin_window_state::Builder::new().build()";
            b.plugin(Layouts::default()
                .with_state_flags(Keep::all() & !Keep::VISIBLE & !Keep::FULLSCREEN)
                .with_denylist(&["note", names::HIDDEN, "작업"])
                .with_filename(names::LAYOUTS)
                .skip_initial_state("preferences")
                .skip_initial_state("detail")
                .build());
        }
        }
    `)
	for _, want := range []string{
		"tauriplugin.SaveOnly(", "tauriplugin.StateVisible", "tauriplugin.StateFullscreen",
		`tauriplugin.StateFilename("chosen.json")`,
		`tauriplugin.WithoutWindows("note", "picker", "작업")`,
		`tauriplugin.SkipInitialState("preferences")`, `tauriplugin.SkipInitialState("detail")`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings %q", want, report.Warnings)
		}
	}
	checkWindowWarnings(t, report, false)
	vetGenerated(t, report.OutputDir)
}

func TestWindowStateTargetOverrides(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src-tauri")
	if err := os.MkdirAll(filepath.Join(src, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		"tauri.conf.json": `{"identifier":"org.example.layouts"}`,
		"Cargo.toml":      windowCargo,
		"src/panels.rs":   `pub const TOOL:&str="tools";`,
		"src/main.rs": `mod panels;
        use tauri_plugin_window_state::StateFlags;
        fn state_mask()->StateFlags {
            let save=StateFlags::MAXIMIZED|StateFlags::POSITION;
            #[cfg(not(target_os="linux"))]
            let save=save|StateFlags::SIZE;
            save
        }
        fn run() {
            let opts=tauri_plugin_window_state::Builder::default()
                .with_state_flags(state_mask())
                .with_denylist(&[panels::TOOL]);
            #[cfg(target_os="linux")]
            let opts=opts.skip_initial_state("main");
            let b=b.plugin(other::init()).plugin(opts.build());
        }`,
	} {
		if err := os.WriteFile(filepath.Join(src, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	report, err := Run(Options{SourcePath: root, OutputDir: filepath.Join(root, "out"), GouriRepoReplace: repo})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	main := string(data)
	for _, want := range []string{`runtime.GOOS == "linux"`, `tauriplugin.SkipInitialState("main")`, `tauriplugin.WithoutWindows("tools")`, "tauriplugin.StateSize", "tauriplugin.StateMaximized", "tauriplugin.StatePosition"} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings %q", want, report.Warnings)
		}
	}
	checkWindowWarnings(t, report, false)
	vetGenerated(t, report.OutputDir)
}

func TestWindowStateBuilderUnresolved(t *testing.T) {
	for _, setup := range []string{
		`use tauri_plugin_window_state::Builder as Layouts;fn run(){Layouts::default().with_filter(|label| valid(label)).build();}`,
		`fn run(){tauri_plugin_window_state::Builder::new().with_state_flags(if popup {StateFlags::SIZE} else {StateFlags::all()}).build();}`,
		`fn run(){tauri_plugin_window_state::Builder::new().with_filename(config.path()).build();}`,
		`fn run(){tauri_plugin_window_state::Builder::new().build();tauri_plugin_window_state::Builder::new().with_filename("other").build();}`,
		`fn run(){let b=tauri_plugin_window_state::Builder::new();let b=adjust(b);use_plugin(b.build());}`,
	} {
		report, main := pluginApp(t, `{"identifier":"org.example.layouts"}`, windowCargo, setup)
		checkWindowWarnings(t, report, true)
		if !strings.Contains(main, "tauriplugin.WindowState()") {
			t.Errorf("expected fallback for %s", setup)
		}
	}
}

func checkWindowWarnings(t *testing.T, report Report, want bool) {
	t.Helper()
	if got := strings.Contains(strings.Join(report.Warnings, "\n"), "tauri_plugin_window_state with a Builder"); got != want {
		t.Errorf("want window state warning %t, got %q", want, report.Warnings)
	}
}
