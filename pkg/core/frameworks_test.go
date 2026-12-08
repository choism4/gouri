package core_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestResolveFrameworkFromBundleAndDevPaths(t *testing.T) {
	t.Run("prefers packaged Contents/Frameworks over dev working directory", func(t *testing.T) {
		root := t.TempDir()
		bundleMacOS := filepath.Join(root, "Demo.app", "Contents", "MacOS")
		bundleFrameworks := filepath.Join(root, "Demo.app", "Contents", "Frameworks")
		devDir := filepath.Join(root, "dev")

		for _, dir := range []string{bundleMacOS, bundleFrameworks, devDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		exePath := filepath.Join(bundleMacOS, "Demo")
		bundledLib := filepath.Join(bundleFrameworks, "libnative_core.dylib")
		devLib := filepath.Join(devDir, "libnative_core.dylib")
		if err := os.WriteFile(exePath, []byte("exe"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bundledLib, []byte("bundled"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(devLib, []byte("dev"), 0o755); err != nil {
			t.Fatal(err)
		}

		got, err := core.ResolveFrameworkFrom("libnative_core.dylib", exePath, devDir)
		if err != nil {
			t.Fatalf("ResolveFrameworkFrom failed: %v", err)
		}
		if got != bundledLib {
			t.Fatalf("got %q, want bundled %q", got, bundledLib)
		}
	})

	t.Run("resolves across dev cwd, relative subdir, frameworks, lib, and build directories", func(t *testing.T) {
		root := t.TempDir()
		exePath := filepath.Join(root, "tmp", "gouri-dev-bin")
		if err := os.MkdirAll(filepath.Dir(exePath), 0o755); err != nil {
			t.Fatal(err)
		}

		cases := []struct {
			name    string
			relFile string
			query   string
		}{
			{"cwd root", "libroot.dylib", "libroot.dylib"},
			{"relative path", "native/custom/librel.dylib", "native/custom/librel.dylib"},
			{"frameworks subdir", "frameworks/libfw.dylib", "libfw.dylib"},
			{"lib subdir", "lib/libhelper.dylib", "libhelper.dylib"},
			{"build subdir", "build/libbuilt.dylib", "libbuilt.dylib"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				devDir := t.TempDir()
				target := filepath.Join(devDir, filepath.FromSlash(tc.relFile))
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, []byte("dylib"), 0o755); err != nil {
					t.Fatal(err)
				}

				got, err := core.ResolveFrameworkFrom(tc.query, exePath, devDir)
				if err != nil {
					t.Fatalf("ResolveFrameworkFrom(%q) error: %v", tc.query, err)
				}
				if got != target {
					t.Fatalf("ResolveFrameworkFrom(%q) = %q, want %q", tc.query, got, target)
				}
			})
		}
	})

	t.Run("resolves bare library name without extension on darwin", func(t *testing.T) {
		if runtime.GOOS != "darwin" {
			t.Skip("darwin extension test")
		}
		devDir := t.TempDir()
		target := filepath.Join(devDir, "frameworks", "libbridge.dylib")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("dylib"), 0o755); err != nil {
			t.Fatal(err)
		}

		got, err := core.ResolveFrameworkFrom("bridge", "", devDir)
		if err != nil {
			t.Fatalf("ResolveFrameworkFrom(bridge) error: %v", err)
		}
		if got != target {
			t.Fatalf("got %q, want %q", got, target)
		}
	})

	t.Run("resolves absolute path and returns ErrFrameworkNotFound when missing", func(t *testing.T) {
		dir := t.TempDir()
		absLib := filepath.Join(dir, "libabs.dylib")
		if err := os.WriteFile(absLib, []byte("dylib"), 0o755); err != nil {
			t.Fatal(err)
		}

		got, err := core.ResolveFrameworkFrom(absLib, "", dir)
		if err != nil {
			t.Fatalf("ResolveFrameworkFrom(abs) error: %v", err)
		}
		if got != absLib {
			t.Fatalf("got %q, want %q", got, absLib)
		}

		_, err = core.ResolveFrameworkFrom("missing.dylib", filepath.Join(dir, "App.app", "Contents", "MacOS", "App"), dir)
		if !errors.Is(err, core.ErrFrameworkNotFound) {
			t.Fatalf("expected ErrFrameworkNotFound, got %v", err)
		}
		if !strings.Contains(err.Error(), "Frameworks") {
			t.Fatalf("expected searched paths in error message, got %v", err)
		}
	})
}

// A .deb or AppImage installs the executable as <prefix>/bin/<name> and gouri build puts the
// bundled libraries in <prefix>/lib/<name>, so ResolveFramework must find them there.
func TestResolveFrameworkFromInstalledLinuxPackage(t *testing.T) {
	prefix := t.TempDir()
	exe := filepath.Join(prefix, "usr", "bin", "acme-app")
	lib := filepath.Join(prefix, "usr", "lib", "acme-app", "libnative_core.so")
	for _, p := range []string{exe, lib} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := core.ResolveFrameworkFrom("libnative_core.so", exe, t.TempDir())
	if err != nil || got != lib {
		t.Fatalf("ResolveFrameworkFrom = %q, %v; want %q", got, err, lib)
	}
}
