package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

// Observed with tauri-cli 2.10.1, 2.12.2, 2.12.3 and 2.12.6 and rpm -qp.
// Check both the header and the file list without installing the archive.
func TestMigratedRpm(t *testing.T) {
	for _, tt := range []struct {
		cli, isa, version string
		legacy            bool
	}{
		{"2.10.1", "aarch64", "1.2.3", true},
		{"2.12.2", "aarch64", "1.2.3", true},
		{"2.12.3", "aarch-64", "2:1.2.3-3", false},
		{"2.12.6", "aarch-64", "2:1.2.3-3", false},
		{"", "aarch-64", "2:1.2.3-3", false},
	} {
		t.Run("cli-"+tt.cli, func(t *testing.T) {
			dir, app := newInstallerFixture(t, "demo-app", "libdemo.so")
			cfg := installerTestConfig()
			cfg.Build.CargoPackageName = "reader"
			cfg.Build.TauriCLIVersion = tt.cli
			cfg.Bundle.Publisher = "Example"
			cfg.Bundle.LongDescription = ""
			cfg.Bundle.EmptyLongDescription = true
			writeTestFile(t, filepath.Join(dir, "script"), "echo installing\n")
			extra := filepath.Join(dir, "data", "ko", "example")
			writeTestFile(t, extra, "resource")
			if err := os.Chmod(extra, 0640); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(dir, "data", "empty"), 0755); err != nil {
				t.Fatal(err)
			}
			cfg.Bundle.Linux.Rpm = &core.RpmConfig{
				Release: "3", Epoch: 2,
				Depends:           []string{"feature >= 1.2", "(one or two)"},
				Provides:          []string{"demo-reader"},
				Files:             map[string]string{"/usr/share/doc/reader": "data"},
				PostInstallScript: "script",
			}
			name, err := buildRpm(dir, t.TempDir(), cfg, app, "arm64", true)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			_, size := parseRPMHeader(t, raw[96:], rpmTagHeaderSignatures)
			h, _ := parseRPMHeader(t, raw[96+((size+7)&^7):], rpmTagHeaderImmutable)
			for tag, want := range map[uint32]string{rpmTagArch: "aarch64", rpmTagPostIn: "echo installing\n", rpmTagDescription: "", rpmTagSummary: "A demo", rpmTagRelease: "3"} {
				if got := h.str(t, tag); got != want {
					t.Errorf("tag %d got %q, want %q", tag, got, want)
				}
			}
			for _, tag := range []uint32{rpmTagVendor, rpmTagPostInProg} {
				if _, found := h.tags[tag]; found {
					t.Errorf("unexpected tag %d", tag)
				}
			}
			provides := h.strings(t, rpmTagProvideName)
			versions := h.strings(t, rpmTagProvideVersion)
			for n, want := range map[string]string{"demo-app": tt.version, "demo-app(" + tt.isa + ")": tt.version, "demo-reader": ""} {
				if i := slices.Index(provides, n); i < 0 || versions[i] != want {
					t.Errorf("provides %q = %q missing from %v %v", n, want, provides, versions)
				}
			}
			requires := h.strings(t, rpmTagRequireName)
			flags := h.ints(t, rpmTagRequireFlags)
			fileFlags := uint32(rpmSenseRpmlib | rpmSenseEqual)
			if !tt.legacy {
				fileFlags |= rpmSenseLess
			}
			for n, want := range map[string]uint32{"feature >= 1.2": 0, "(one or two)": 0, "rpmlib(FileDigests)": fileFlags} {
				if i := slices.Index(requires, n); i < 0 || flags[i] != want {
					t.Errorf("requires %q (%d) missing from %v %v", n, want, requires, flags)
				}
			}
			if slices.Contains(requires, "/bin/sh") == tt.legacy || slices.Contains(requires, "rpmlib(RichDependencies)") == tt.legacy {
				t.Errorf("unexpected requirements %v", requires)
			}
			dirs := h.strings(t, rpmTagDirNames)
			indexes := h.ints(t, rpmTagDirIndexes)
			modes := h.ints(t, rpmTagFileModes)
			files := map[string]uint32{}
			for i, base := range h.strings(t, rpmTagBaseNames) {
				files[dirs[indexes[i]]+base] = modes[i]
			}
			if files["/usr/lib/Demo App"] != 040755 || files["/usr/lib/Demo App/assets/data/a$b.txt"] == 0 {
				t.Errorf("resource files %v", files)
			}
			for _, p := range []string{"/usr/share/doc/reader", "/usr/share/doc/reader/empty", "/usr/share/doc/reader/ko", "/usr/lib/Demo App/assets/data"} {
				if _, ok := files[p]; ok {
					t.Errorf("unexpected directory %s", p)
				}
			}
			if mode := files["/usr/share/doc/reader/ko/example"]; mode == 0 || runtime.GOOS != "windows" && mode != 0100640 {
				t.Errorf("extra file mode %o", mode)
			}
		})
	}
}
