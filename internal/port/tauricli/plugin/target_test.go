package plugin

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func linkDirectory(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		// A local junction does not need the symbolic-link privilege.
		if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("create test junction: %v: %s", err, out)
		}
	}
}

func TestGeneratorTargets(t *testing.T) {
	for _, rel := range []string{"bridge/../out9", "chain/../out9", "missing/../bridge/../out9"} {
		for _, op := range []string{"new", "init", "android", "ios"} {
			t.Run(op+"/"+rel, func(t *testing.T) {
				root := t.TempDir()
				inner := filepath.Join(root, "real", "inner")
				target := filepath.Join(root, "real", "out9")
				decoy := filepath.Join(root, "out9")
				for _, dir := range []string{inner, decoy} {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				bridge := filepath.Join(root, "bridge")
				linkDirectory(t, inner, bridge)
				linkDirectory(t, bridge, filepath.Join(root, "chain"))
				manifest := filepath.Join(decoy, "Cargo.toml")
				const keep = "[package]\nname = \"tauri-plugin-decoy\"\n"
				if err := os.WriteFile(manifest, []byte(keep), 0o644); err != nil {
					t.Fatal(err)
				}
				// Do not clean the test input before the generator sees it.
				dir := root + string(filepath.Separator) + filepath.FromSlash(rel)
				name := "orbit-z"
				file := "Cargo.toml"
				switch op {
				case "new", "init":
					run := func() (InitResult, error) {
						if op == "new" {
							return New(NewOptions{PluginName: name, Cwd: root, Directory: &rel})
						}
						return Init(InitOptions{PluginName: &name, Directory: dir})
					}
					if op == "init" {
						if err := os.Mkdir(target, 0o755); err != nil {
							t.Fatal(err)
						}
						// Unlike new, init requires the whole directory to exist.
						if rel == "missing/../bridge/../out9" {
							if _, err := run(); !errors.Is(err, os.ErrNotExist) {
								t.Fatalf("init with missing parent: %v", err)
							}
							if err := os.Mkdir(filepath.Join(root, "missing"), 0o755); err != nil {
								t.Fatal(err)
							}
						}
					}
					for _, repeat := range []bool{false, true} {
						r, err := run()
						if err != nil {
							t.Fatal(err)
						}
						want, err := filepath.EvalSymlinks(target)
						if err != nil || r.Directory != want || r.Skipped != repeat {
							t.Fatalf("got %+v, want directory %q skipped %v (%v)", r, want, repeat, err)
						}
					}
					if got, err := InferPluginName(dir); err != nil || got != name {
						t.Fatalf("inferred %q, %v", got, err)
					}
				case "ios":
					file = "ios/Package.swift"
					if err := IOSInit(IOSInitOptions{PluginName: &name, OutDir: dir}); err != nil {
						t.Fatal(err)
					}
				case "android":
					file = "android/build.gradle.kts"
					if err := AndroidInit(AndroidInitOptions{PluginName: &name, OutDir: dir, PromptInput: func(_, v string) (string, error) { return v, nil }}); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := os.Stat(filepath.Join(target, file)); err != nil {
					t.Error(err)
				}
				if entries, err := os.ReadDir(decoy); err != nil || len(entries) != 1 {
					t.Errorf("decoy changed: %v, %v", entries, err)
				}
				if got, err := os.ReadFile(manifest); err != nil || string(got) != keep {
					t.Errorf("decoy manifest %q, %v", got, err)
				}
			})
		}
	}
}

func TestAndroidInitMissingParent(t *testing.T) {
	root := t.TempDir()
	dir := root + filepath.FromSlash("/missing/../out")
	existing := filepath.Join(root, "out", "android")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "orbit-z"
	cancel := errors.New("cancelled")
	opt := AndroidInitOptions{PluginName: &name, OutDir: dir, PromptInput: func(_, _ string) (string, error) { return "", cancel }}
	if err := AndroidInit(opt); !errors.Is(err, cancel) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "missing")); !os.IsNotExist(err) {
		t.Fatalf("cancelled prompt changed parent: %v", err)
	}
	opt.PromptInput = func(_, v string) (string, error) { return v, nil }
	if err := AndroidInit(opt); err == nil || err.Error() != "Android folder already exists" {
		t.Fatalf("existing Android folder: %v", err)
	}
	if files, err := os.ReadDir(existing); err != nil || len(files) != 0 {
		t.Fatalf("existing Android folder changed: %v %v", files, err)
	}
}

func TestUncleanedNames(t *testing.T) {
	for input, want := range map[string]string{"one/two/..": "", "one/./": "one", ".": "", "one/../two/": "two"} {
		if got := rustFileName(input); got != want {
			t.Errorf("file name of %q = %q, want %q", input, got, want)
		}
	}
	if got := rustPathJoinForOS("C:/base", "D:next", true); got != "D:next" {
		t.Errorf("drive-relative path = %q", got)
	}
	if runtime.GOOS == "windows" {
		if got := rustPathJoin(`\\server\share\base`, `\next`); got != `\\server\share\next` {
			t.Errorf("rooted path on share = %q", got)
		}
	} else if got := rustFileName(`one\two`); got != `one\two` {
		t.Errorf("literal backslash = %q", got)
	}
}
