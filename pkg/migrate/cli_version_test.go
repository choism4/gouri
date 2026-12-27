package migrate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestBundlerCLIVersion(t *testing.T) {
	const ranged = `{"devDependencies":{"@tauri-apps/cli":"^2.10.1"}}`
	const npm = `{"packages":{"node_modules/@tauri-apps/cli":{"version":"2.12.3"}}}`
	const pnpm = "packages:\n  '@tauri-apps/cli@2.11.5':\n  '@tauri-apps/cli-linux-x64-gnu@2.12.3':\n"
	for _, tt := range []struct{ name, pkg, lock, data, want string }{
		{"range only", ranged, "", "", ""},
		{"exact", `{"dependencies":{"@tauri-apps/cli":"2.12.0"}}`, "", "", "2.12.0"},
		{"installed", ranged, "node_modules/@tauri-apps/cli/package.json", `{"name":"@tauri-apps/cli","version":"2.10.1"}`, "2.10.1"},
		{"npm", ranged, "package-lock.json", npm, "2.12.3"},
		{"pnpm", ranged, "pnpm-lock.yaml", pnpm, "2.11.5"},
		{"multiple", ranged, "pnpm-lock.yaml", pnpm + "  '@tauri-apps/cli@2.13.0':\n", ""},
		{"unrelated", `{}`, "package-lock.json", npm, ""},
		{"no external manifest", ranged, "link", "../../../unrelated", ""},
		{"pnpm workspace link", ranged, "link", "../../../../node_modules/.pnpm/@tauri-apps+cli@2.10.1/node_modules/@tauri-apps/cli", "2.10.1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			top := t.TempDir()
			root := filepath.Join(top, "desktop")
			dir := filepath.Join(root, "src-tauri")
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"com.example.reader"}`)
			writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='reader'\nversion='1.0.0'\n")
			writeFile(t, filepath.Join(root, "package.json"), tt.pkg)
			if tt.lock == "link" {
				writeFile(t, filepath.Join(top, "unrelated", "package.json"), `{"name":"@tauri-apps/cli","version":"2.9.6"}`)
				link := filepath.Join(root, "node_modules", "@tauri-apps", "cli")
				if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(tt.data, link); err != nil {
					t.Skipf("symlink: %v", err)
				}
			} else if tt.lock != "" {
				writeFile(t, filepath.Join(root, tt.lock), tt.data)
			}
			result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root, FrontendDir: root})
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := core.ParseConfig(result.ConfigJSON)
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Build.TauriCLIVersion; got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
