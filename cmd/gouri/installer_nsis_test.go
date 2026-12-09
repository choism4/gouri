package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

// writeTestBMP writes a w x h 24-bit BMP, the format NSIS's MUI header and sidebar take.
func writeTestBMP(t *testing.T, p string, w, h int) {
	t.Helper()
	row := (w*3 + 3) &^ 3
	var b bytes.Buffer
	b.WriteString("BM")
	for _, v := range []any{uint32(54 + row*h), uint32(0), uint32(54), uint32(40), int32(w), int32(h), uint16(1), uint16(24), uint32(0), uint32(row * h), int32(2835), int32(2835), uint32(0), uint32(0)} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	b.Write(bytes.Repeat([]byte{0x80}, row*h))
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestBuildNSISAllOptions compiles tauri-bundler's template with every NSIS option set,
// for each install mode. It needs makensis (the Windows and Linux installer CI jobs install
// NSIS) and network access for the nsis_tauri_utils plugin unless GOURI_NSIS_TAURI_UTILS is set.
func TestBuildNSISAllOptions(t *testing.T) {
	if _, err := exec.LookPath("makensis"); err != nil {
		if os.Getenv("GOURI_REQUIRE_MAKENSIS") != "" {
			t.Fatal("makensis not found")
		}
		t.Skip("makensis not on PATH")
	}
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	writeTestFile(t, filepath.Join(appDir, "LICENSE.txt"), "Lizenz ü 라이선스")
	writeTestFile(t, filepath.Join(appDir, "hooks.nsh"), "!macro NSIS_HOOK_POSTINSTALL\n  DetailPrint \"hook\"\n!macroend\n")
	writeTestFile(t, filepath.Join(appDir, "korean.nsh"), "LangString addOrReinstall ${LANG_KOREAN} \"추가/재설치\"\n")
	writeTestBMP(t, filepath.Join(appDir, "header.bmp"), 150, 57)
	writeTestBMP(t, filepath.Join(appDir, "sidebar.bmp"), 164, 314)
	cfg := installerTestConfig()
	cfg.Version = "1.2.3+5"
	cfg.Bundle.Publisher = "Example $Co"
	cfg.Bundle.Copyright = "© \"Example\" $x`y"
	cfg.Bundle.LicenseFile = "LICENSE.txt"
	cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{"deep-link": json.RawMessage(`{"desktop":{"schemes":["demo-app"]}}`)}}
	for _, mode := range []string{core.NSISInstallCurrentUser, core.NSISInstallPerMachine, core.NSISInstallBoth} {
		t.Run(mode, func(t *testing.T) {
			cfg.Bundle.Windows = &core.WindowsBundleConfig{
				MinimumWebview2Version: "110.0.1531.0",
				WebviewInstallMode:     &core.WebviewInstallMode{Type: core.WebviewInstallDownloadBootstrapper},
				NSIS: &core.NSISConfig{
					InstallMode:             mode,
					Languages:               []string{"English", "Korean", "German"},
					CustomLanguageFiles:     map[string]string{"Korean": "korean.nsh"},
					DisplayLanguageSelector: true,
					HeaderImage:             "header.bmp",
					SidebarImage:            "sidebar.bmp",
					UninstallerHeaderImage:  "header.bmp",
					Compression:             "zlib",
					StartMenuFolder:         "Demo $Tools",
					InstallerHooks:          "hooks.nsh",
				},
			}
			out := t.TempDir()
			var warn strings.Builder
			p, err := buildNSIS(appDir, out, cfg, app, "amd64", &warn)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(p) != "Demo App_1.2.3+5_x64-setup.exe" {
				t.Errorf("installer name = %s", filepath.Base(p))
			}
			b, err := os.ReadFile(p)
			if err != nil || !bytes.HasPrefix(b, []byte("MZ")) || !bytes.Contains(b, []byte("Nullsoft")) {
				t.Fatalf("%s is not an NSIS installer: %v", p, err)
			}
			if warn.Len() != 0 {
				t.Errorf("warnings: %s", warn.String())
			}
			entries, _ := os.ReadDir(out)
			if len(entries) != 1 {
				t.Errorf("output dir has %d entries, want only the installer (work dir removed)", len(entries))
			}
		})
	}
}
