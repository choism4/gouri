package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// Expected paths, contents and modes from @tauri-apps/cli 2.12.6
// bundle --bundles app --ci --no-sign. Exercise the config translation too.
func TestBundleMacOSFiles(t *testing.T) {
	dir := t.TempDir()
	src, out := filepath.Join(dir, "src-tauri"), filepath.Join(dir, "src-gouri")
	writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{
		"identifier":"org.example.notes",
		"bundle":{"macOS":{"providerShortName":"TEAM","files":{
			"/SharedSupport/help.txt":"../assets/readme",
			"Resources/번역":"lang",
			"Resources/user-agent":"local.txt",
			"Helpers/open.sh":"open.sh"
		}}}
	}`)
	writeTestFile(t, filepath.Join(src, "Cargo.toml"), "[package]\nname='notes'\nversion='1.0.0'\nedition='2021'\n[workspace]\n")
	writeTestFile(t, filepath.Join(src, "src/main.rs"), "fn main() {}\n")
	want := map[string]string{
		"SharedSupport/help.txt":   "Notes support\n",
		"Resources/번역/en/body.txt": "example\n",
		"Resources/번역/title.txt":   "예시\n",
		"Resources/user-agent":     "local\n",
		"Helpers/open.sh":          "#!/bin/sh\nexit 0\n",
	}
	writeTestFile(t, filepath.Join(dir, "assets/readme"), want["SharedSupport/help.txt"])
	writeTestFile(t, filepath.Join(src, "lang/en/body.txt"), want["Resources/번역/en/body.txt"])
	writeTestFile(t, filepath.Join(src, "lang/title.txt"), want["Resources/번역/title.txt"])
	writeTestFile(t, filepath.Join(src, "local.txt"), want["Resources/user-agent"])
	writeTestFile(t, filepath.Join(src, "open.sh"), want["Helpers/open.sh"])
	if err := os.Chmod(filepath.Join(src, "open.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: out, ProjectRoot: dir})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(result.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	if m := cfg.Bundle.MacOS; m == nil || m.ProviderShortName == nil || *m.ProviderShortName != "TEAM" {
		t.Fatal("providerShortName was lost")
	}
	contents := filepath.Join(out, "Notes.app", "Contents")
	writeTestFile(t, filepath.Join(contents, "Resources/user-agent"), "old")
	for range 2 {
		claims := outputClaims{}
		got, err := bundleMacOSFiles(out, contents, cfg, claims)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 4 || len(claims) != len(want) {
			t.Fatalf("unexpected entries %v, files %v", got, claims.files())
		}
		for rel, body := range want {
			path := filepath.Join(contents, rel)
			if b, err := os.ReadFile(path); err != nil || string(b) != body {
				t.Errorf("%s: got %q, %v", rel, b, err)
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if (info.Mode()&0o111 != 0) != (rel == "Helpers/open.sh") {
					t.Errorf("%s: unexpected file mode %s", rel, info.Mode())
				}
			}
		}
	}
}

func TestBundleMacOSFilesInvalidDestinations(t *testing.T) {
	dir := t.TempDir()
	contents := filepath.Join(dir, "Notes.app", "Contents")
	writeTestFile(t, filepath.Join(dir, "input"), "new")
	plist := filepath.Join(contents, "Info.plist")
	writeTestFile(t, plist, "previous")
	claims := outputClaims{}
	if err := claims.claim(plist, "Info.plist"); err != nil {
		t.Fatal(err)
	}
	for dest, src := range map[string]string{
		"../outside": "input", "/": "input", "Info.plist": "input",
		"Resources/missing": "missing", "Resources/nested": ".",
	} {
		var cfg core.Config
		cfg.Bundle.MacOS = &core.MacOSBundleConfig{Files: map[string]string{dest: src}}
		if _, err := bundleMacOSFiles(dir, contents, cfg, claims); err == nil || !strings.Contains(err.Error(), "bundle.macOS.files") {
			t.Errorf("%s: got %v, want bundle.macOS.files error", dest, err)
		}
	}
	if b, err := os.ReadFile(plist); err != nil || string(b) != "previous" {
		t.Fatalf("Info.plist changed: %q, %v", b, err)
	}
}
