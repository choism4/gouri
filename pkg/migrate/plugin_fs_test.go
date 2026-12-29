package migrate

import (
	"strings"
	"testing"
)

func TestMigrateFSFeatures(t *testing.T) {
	const (
		disabled = "tauriplugin.FSWithOptions(tauriplugin.FSOptions{})"
		legacy   = "tauriplugin.FS()"
		modern   = "tauriplugin.FSWithOptions(tauriplugin.FSOptions{Watch: true, Debounce08: true})"
		cargo    = "[package]\nname='editor'\nversion='1.2.3'\n[dependencies]\n"
		rust     = "fn main() { tauri::Builder::default().plugin(tauri_plugin_fs::init()); }"
	)
	for _, tc := range []struct{ name, deps, features, want string }{
		{"no-watch", "tauri-plugin-fs='=2.8.0'", "", disabled},
		{"watch-legacy", "tauri-plugin-fs={version='=2.7.1', features=['watch']}", "", legacy},
		{"watch-new", "tauri-plugin-fs={version='^2.8', features=['watch']}", "", modern},
		{"watch-alias", "files={package='tauri-plugin-fs',version='=2.8.0',optional=true}\n[features]\nlive=['dep:files','files/watch']", "live", modern},
		{"no-implicit-upgrade", "files={package='tauri-plugin-fs',version='2',features=['watch']}", "", legacy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conf := `{"identifier":"org.example.editor"}`
			if tc.features != "" {
				conf = `{"identifier":"org.example.editor","build":{"features":["` + tc.features + `"]}}`
			}
			_, main := pluginApp(t, conf, cargo+tc.deps+"\n", rust)
			if !strings.Contains(main, tc.want) || strings.Count(main, "tauriplugin.FS(")+strings.Count(main, "tauriplugin.FSWithOptions(") != 1 {
				t.Errorf("want one %s in main.go:\n%s", tc.want, main)
			}
		})
	}
	_, main := pluginApp(t, `{"identifier":"org.example.editor"}`, cargo+`tauri-plugin-fs="2.8"
[target.'cfg(windows)'.dependencies]
tauri-plugin-fs={version="2.8",features=["watch"]}
`, rust)
	_, win, _ := strings.Cut(main, `if runtime.GOOS == "windows" {`)
	win, _, _ = strings.Cut(win, "\n\t}")
	if !strings.Contains(main, disabled) || !strings.Contains(win, modern) || strings.Contains(win, disabled) {
		t.Fatalf("only the Windows build should include the new watcher:\n%s", main)
	}
}
