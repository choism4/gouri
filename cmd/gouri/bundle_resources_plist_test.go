package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestBundleResourcesPreservingSymlinksAndGlobs(t *testing.T) {
	appDir := t.TempDir()
	contentsDir := filepath.Join(t.TempDir(), "Contents")

	// Create regular file, nested directory with symlink, and globbed files.
	if err := os.MkdirAll(filepath.Join(appDir, "assets", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "assets", "data.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "assets", "nested", "real.bin"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.bin", filepath.Join(appDir, "assets", "nested", "link.bin")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(appDir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "templates", "a.tmpl"), []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "templates", "b.tmpl"), []byte("B"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := core.Config{
		ProductName: "Demo",
		Identifier:  "com.example.demo",
		Version:     "1.0.0",
		Bundle: core.BundleConfig{
			Resources: core.BundleResources{
				{Source: "assets/data.txt", Dest: "custom/renamed.txt"},
				{Source: "assets/nested", Dest: "bin_dir"},
				{Source: "templates/*.tmpl", Dest: "tpls"},
			},
		},
	}

	bundled, err := bundleResources(appDir, cfg, contentsDir, outputClaims{})
	if err != nil {
		t.Fatalf("bundleResources() error: %v", err)
	}
	if len(bundled) != 4 {
		t.Fatalf("expected 4 bundled entries, got %d (%v)", len(bundled), bundled)
	}

	// Verify mapped file
	gotData, err := os.ReadFile(filepath.Join(contentsDir, "Resources", "custom", "renamed.txt"))
	if err != nil || string(gotData) != "hello" {
		t.Fatalf("renamed.txt = (%q, %v), want hello", string(gotData), err)
	}

	// Verify symlink preserved inside copied directory
	dstLink := filepath.Join(contentsDir, "Resources", "bin_dir", "link.bin")
	linfo, err := os.Lstat(dstLink)
	if err != nil {
		t.Fatalf("Lstat(%q) error: %v", dstLink, err)
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %q to remain a symlink, got mode %v", dstLink, linfo.Mode())
	}
	target, err := os.Readlink(dstLink)
	if err != nil || target != "real.bin" {
		t.Fatalf("Readlink(%q) = (%q, %v), want real.bin", dstLink, target, err)
	}

	// Verify executable bit preserved on real.bin
	if runtime.GOOS != "windows" {
		realInfo, err := os.Stat(filepath.Join(contentsDir, "Resources", "bin_dir", "real.bin"))
		if err != nil {
			t.Fatal(err)
		}
		if realInfo.Mode().Perm()&0o111 == 0 {
			t.Fatalf("expected executable permission preserved on real.bin, got %v", realInfo.Mode())
		}
	}

	// Verify globbed templates
	for _, name := range []string{"a.tmpl", "b.tmpl"} {
		if _, err := os.Stat(filepath.Join(contentsDir, "Resources", "tpls", name)); err != nil {
			t.Fatalf("missing globbed template %s: %v", name, err)
		}
	}

	// Path traversal in destination must be rejected
	badCfg := core.Config{
		Bundle: core.BundleConfig{
			Resources: core.BundleResources{
				{Source: "assets/data.txt", Dest: "../MacOS/evil"},
			},
		},
	}
	if _, err := bundleResources(appDir, badCfg, contentsDir, outputClaims{}); err == nil {
		t.Fatal("expected error for escaping destination path")
	}
}

func TestRenderInfoPlistMergeInlineMapAndFile(t *testing.T) {
	t.Run("inline map with URL types, privacy descriptions, and copyright", func(t *testing.T) {
		cfg, err := core.ParseConfig([]byte(`{
			"productName": "DemoApp",
			"identifier": "com.example.demo",
			"version": "2.3.4",
			"bundle": {
				"macOS": {
					"infoPlist": {
						"NSHumanReadableCopyright": "Copyright 2026 Example & Co.",
						"NSCameraUsageDescription": "Camera access for previews",
						"NSMicrophoneUsageDescription": "Mic access for voice notes",
						"LSUIElement": true,
						"LSMinimumSystemVersion": "13.0",
						"CFBundleURLTypes": [
							{
								"CFBundleURLName": "com.example.demo",
								"CFBundleURLSchemes": ["demoapp", "demo-dev"]
							}
						]
					}
				}
			}
		}`))
		if err != nil {
			t.Fatalf("ParseConfig() error: %v", err)
		}

		plistXML, err := renderInfoPlistWithDir("", cfg, "DemoApp", true)
		if err != nil {
			t.Fatalf("renderInfoPlistWithDir() error: %v", err)
		}

		wants := []string{
			"<key>CFBundleIconFile</key>\n  <string>AppIcon</string>",
			"<key>LSMinimumSystemVersion</key>\n  <string>13.0</string>",
			"<key>NSHumanReadableCopyright</key>\n  <string>Copyright 2026 Example &amp; Co.</string>",
			"<key>NSCameraUsageDescription</key>\n  <string>Camera access for previews</string>",
			"<key>LSUIElement</key>\n  <true/>",
			"<key>CFBundleURLTypes</key>",
			"<string>demoapp</string>",
			"<string>demo-dev</string>",
		}
		for _, w := range wants {
			if !strings.Contains(plistXML, w) {
				t.Fatalf("Info.plist missing %q\nfull plist:\n%s", w, plistXML)
			}
		}

		validatePlistWithPlutil(t, plistXML)
	})

	t.Run("external plist XML file merge", func(t *testing.T) {
		appDir := t.TempDir()
		customPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>NSHumanReadableCopyright</key>
  <string>Copyright File Override</string>
  <key>CFBundleURLTypes</key>
  <array>
    <dict>
      <key>CFBundleURLName</key>
      <string>com.example.custom</string>
      <key>CFBundleURLSchemes</key>
      <array>
        <string>myscheme</string>
      </array>
    </dict>
  </array>
  <key>CustomTimeoutSeconds</key>
  <integer>30</integer>
</dict>
</plist>
`
		if err := os.WriteFile(filepath.Join(appDir, "CustomInfo.plist"), []byte(customPlist), 0o644); err != nil {
			t.Fatal(err)
		}

		cfg, err := core.ParseConfig([]byte(`{
			"productName": "DemoApp",
			"identifier": "com.example.demo",
			"version": "1.0.0",
			"bundle": {
				"macOS": {
					"infoPlist": "CustomInfo.plist"
				}
			}
		}`))
		if err != nil {
			t.Fatalf("ParseConfig() error: %v", err)
		}

		plistXML, err := renderInfoPlistWithDir(appDir, cfg, "DemoApp", false)
		if err != nil {
			t.Fatalf("renderInfoPlistWithDir() error: %v", err)
		}

		wants := []string{
			"<key>CFBundleIdentifier</key>\n  <string>com.example.demo</string>",
			"<key>NSHumanReadableCopyright</key>\n  <string>Copyright File Override</string>",
			"<string>myscheme</string>",
			"<key>CustomTimeoutSeconds</key>\n  <integer>30</integer>",
		}
		for _, w := range wants {
			if !strings.Contains(plistXML, w) {
				t.Fatalf("merged Info.plist missing %q\nfull plist:\n%s", w, plistXML)
			}
		}

		validatePlistWithPlutil(t, plistXML)
	})
}

func validatePlistWithPlutil(t *testing.T, plistXML string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		return
	}
	if _, err := exec.LookPath("plutil"); err != nil {
		return
	}
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := os.WriteFile(path, []byte(plistXML), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("plutil", "-lint", path).CombinedOutput()
	if err != nil {
		t.Fatalf("plutil -lint failed: %v\noutput: %s\nplist:\n%s", err, string(out), plistXML)
	}
}
