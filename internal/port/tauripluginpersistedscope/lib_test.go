// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginpersistedscope

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauripluginfs"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type assetScope struct{ *scope.Scope }

func (assetScope) SafePath(name string) (string, error) { return name, nil }
func (a assetScope) FsScope() *scope.Scope              { return a.Scope }

type assetConfig struct{}

func (assetConfig) AllowedPaths() []string          { return []string{"$APPDATA/x/*"} }
func (assetConfig) ForbiddenPaths() []string        { return nil }
func (assetConfig) RequireLiteralLeadingDot() *bool { return nil }

// start is one start of an application, whose data folder is home/data/scope.oracle on Linux.
func start(t *testing.T, fs json.RawMessage, plugins ...*tauri.Plugin) (app *tauri.App, files, assets *scope.Scope) {
	t.Helper()
	assets, err := scope.New(path.NewPathResolver("scope.oracle", "App"), assetConfig{})
	if err != nil {
		t.Fatal(err)
	}
	b := tauri.AdapterBuilderForTest(&runtimetest.Fake{})
	for _, p := range plugins {
		if b, err = b.Plugin(p); err != nil {
			t.Fatal(err)
		}
	}
	c := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App"}, AssetProtocol: &protocol.AssetOptions{Scope: assetScope{assets}}}
	c.Config.Identifier = "scope.oracle"
	if fs != nil {
		c.Config.Plugins = tauriutils.PluginConfig{"fs": fs}
	}
	if app, err = b.Build(c); err != nil {
		t.Fatal(err)
	}
	return app, tauripluginfs.Scope(app.Handle()), assets
}

func onOneThread(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
}

//go:embed testdata/answers.json
var answers []byte

// TestAnswers has what tauri-plugin-persisted-scope 2.4.3 did in an application of Tauri 2.12.7 on Linux: what the scopes
// have after each start, and what is in the files.
func TestAnswers(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the names of the files and the data folder are those of Linux")
	}
	onOneThread(t)
	type lists [2][]string
	var scenarios []struct {
		Dirs, Files, Link []string
		State, AssetState []json.RawMessage
		Fs                json.RawMessage
		NoFs              bool
		Sessions          [][][3]string
		Want              []struct {
			Answers   []bool
			Fs, Asset *lists
			Files     [2]*json.RawMessage
		}
	}
	if err := json.Unmarshal(answers, &scenarios); err != nil {
		t.Fatal(err)
	}
	for i, sc := range scenarios {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_DATA_HOME", dir+"/data")
		data := dir + "/data/scope.oracle/"
		here := func(s string) string { return strings.ReplaceAll(s, "$D", dir) }
		must := func(err error) {
			if err != nil {
				t.Helper()
				t.Fatal(err)
			}
		}
		must(os.MkdirAll(data, 0o755))
		for _, d := range sc.Dirs {
			must(os.MkdirAll(dir+"/"+d, 0o755))
		}
		for _, f := range sc.Files {
			must(os.WriteFile(dir+"/"+f, nil, 0o600))
		}
		if sc.Link != nil {
			must(os.Symlink(dir+"/"+sc.Link[0], dir+"/"+sc.Link[1]))
		}
		for name, state := range map[string][]json.RawMessage{stateFile: sc.State, assetStateFile: sc.AssetState} {
			var raw []byte
			var all [][]string
			for _, v := range state {
				var b byte
				var list []string
				if json.Unmarshal(v, &b) == nil {
					raw = append(raw, b)
					continue
				}
				must(json.Unmarshal(v, &list))
				for i := range list {
					list[i] = here(list[i])
				}
				all = append(all, list)
			}
			if state != nil {
				must(os.WriteFile(data+name, append(raw, encode(all...)...), 0o600))
			}
		}
		same := func(what string, start int, got, want *lists) {
			if want != nil {
				for i := range want {
					for j := range want[i] {
						want[i][j] = here(want[i][j])
					}
					slices.Sort(want[i])
				}
			}
			if (got == nil) != (want == nil) || got != nil && !slices.EqualFunc(got[:], want[:], slices.Equal[[]string]) {
				t.Errorf("scenario %d, start %d: %s is %q, want %q", i, start, what, got, want)
			}
		}
		listsOf := func(s *scope.Scope) *lists {
			if s == nil {
				return nil
			}
			return &lists{s.AllowedPatternStrings(), s.ForbiddenPatternStrings()}
		}
		for j, ops := range sc.Sessions {
			plugins := []*tauri.Plugin{tauripluginfs.Init(), Init(true)}
			if sc.NoFs {
				plugins = plugins[1:]
			}
			app, files, assets := start(t, sc.Fs, plugins...)
			want := sc.Want[j]
			var got []bool
			for _, op := range ops {
				s := files
				if op[0] == "asset" {
					s = assets
				}
				if s == nil {
					continue
				}
				recursive, name := strings.HasSuffix(op[1], "_recursive"), here(op[2])
				switch strings.TrimSuffix(op[1], "_recursive") {
				case "allow_file":
					got = append(got, s.AllowFile(name) == nil)
				case "forbid_file":
					got = append(got, s.ForbidFile(name) == nil)
				case "allow_directory":
					got = append(got, s.AllowDirectory(name, recursive) == nil)
				case "forbid_directory":
					got = append(got, s.ForbidDirectory(name, recursive) == nil)
				default:
					got = append(got, s.IsAllowed(name))
				}
			}
			if !slices.Equal(got, want.Answers) {
				t.Errorf("scenario %d, start %d: %v, want %v", i, j, got, want.Answers)
			}
			same("the scope of fs", j, listsOf(files), want.Fs)
			same("the scope of the asset protocol", j, listsOf(assets), want.Asset)
			for k, name := range []string{stateFile, assetStateFile} {
				raw, err := os.ReadFile(data + name)
				if err != nil {
					if want.Files[k] != nil {
						t.Errorf("scenario %d, start %d: %v", i, j, err)
					}
					continue
				}
				var w lists
				if want.Files[k] == nil {
					t.Errorf("scenario %d, start %d: %s is there", i, j, name)
				} else if json.Unmarshal(*want.Files[k], &w) != nil {
					continue // The scope is not there, and what somebody has put into the file stays.
				} else if allowed, forbidden, err := decode(raw); err != nil {
					t.Error(err)
				} else {
					same(name, j, &lists{sorted(allowed), sorted(forbidden)}, &w)
				}
			}
			app.Close()
		}
	}
}

func sorted(s []string) []string { slices.Sort(s); return s }

// TestNextStart runs on each system.
func TestNextStart(t *testing.T) {
	onOneThread(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", home)
	chosen, folder := filepath.Join(home, "한 [1].txt"), filepath.Join(home, "folder")
	if err := os.WriteFile(chosen, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	app, files, assets := start(t, nil, tauripluginfs.Init(), Init(false))
	data, err := app.Handle().Path().AppDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" { // It does not ask the environment.
		defer os.RemoveAll(data)
	}
	for _, err := range []error{files.AllowFile(chosen), files.AllowDirectory(folder, true), files.ForbidFile(filepath.Join(folder, "secret")), assets.AllowFile(chosen)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	app.Close()
	for range 3 {
		app, files, assets = start(t, nil, tauripluginfs.Init(), Init(false))
		for name, want := range map[string]bool{chosen: true, filepath.Join(folder, "a", "b"): true, filepath.Join(folder, "secret"): false, home: false, filepath.Join(home, "1.txt"): false, filepath.Join(data, stateFile): false} {
			if got := files.IsAllowed(name); got != want {
				t.Errorf("%s: %t", name, got)
			}
		}
		if assets.IsAllowed(chosen) {
			t.Error("the scope of the asset protocol was kept without the option")
		}
		app.Close()
	}
	if _, err := os.Stat(filepath.Join(data, assetStateFile)); err == nil {
		t.Error("the scope of the asset protocol was written without the option")
	}
}

// TestWithoutScopes has neither the plugin fs nor the asset protocol.
func TestWithoutScopes(t *testing.T) {
	onOneThread(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", home)
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(Init(true))
	if err != nil {
		t.Fatal(err)
	}
	c := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App"}}
	c.Config.Identifier = "scope.oracle.none"
	app, err := b.Build(c)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if !strings.Contains(log.String(), "fs has to be added before persisted-scope") {
		t.Errorf("log %q", &log)
	}
	data, err := app.Handle().Path().AppDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(data); err == nil {
		t.Error("something was written")
	}
}

func TestFixPattern(t *testing.T) {
	for in, want := range map[string]string{
		"a":                    "a",
		"/a/[[]1[]][?][*]":     "/a/[1]?*",
		"[[][]]":               "[]",
		"[[[]]]":               "[]",
		`\\?\\?\C:\a`:          `\\?\C:\a`,
		`\\?\\?\\?\C:\a`:       `\\?\C:\a`,
		`\\?\\\?\C:\a`:         `\\?\C:\a`,
		`\?\?\?`:               `\?`,
		`\\?\\?\UNC\a\b\[*]\*`: `\\?\UNC\a\b\*\*`,
	} {
		if got := fixPattern(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestFile(t *testing.T) {
	want := [][]string{{"/a", "한"}, {""}}
	b := encode(want...)
	if a, f, err := decode(append(b, 1, 2)); err != nil || !reflect.DeepEqual([][]string{a, f}, want) {
		t.Error(a, f, err)
	}
	for i := range b {
		if _, _, err := decode(b[:i]); err == nil {
			t.Errorf("the first %d bytes are taken for the whole", i)
		}
	}
	if _, _, err := decode(encode([]string{"\xff"}, nil)); err == nil {
		t.Error("a path that is not UTF-8 was taken")
	}
	if _, _, err := decode([]byte{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}); err == nil {
		t.Error("a length beyond the file was taken")
	}
}
