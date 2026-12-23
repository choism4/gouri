// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func setupResourcesFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := []string{
		"src-tauri/tauri.conf.json",
		"src-tauri/some-other-json.json",
		"src-tauri/Cargo.toml",
		"src-tauri/Tauri.toml",
		"src-tauri/build.rs",
		"src-tauri/some-folder/some-file.txt",
		"src/assets/javascript.svg",
		"src/assets/tauri.svg",
		"src/assets/rust.svg",
		"src/assets/lang/en.json",
		"src/assets/lang/ar.json",
		"src/sounds/lang/es.wav",
		"src/sounds/lang/fr.wav",
		"src/textures/ground/earth.tex",
		"src/textures/ground/sand.tex",
		"src/textures/water.tex",
		"src/textures/fire.tex",
		"src/tiles/sky/grey.tile",
		"src/tiles/sky/yellow.tile",
		"src/tiles/grass.tile",
		"src/tiles/stones.tile",
		"src/index.html",
		"src/style.css",
		"src/script.js",
		"src/dir/another-dir/file1.txt",
		"src/dir/another-dir2/file2.txt",
	}
	for _, rel := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "empty-directory"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func entryPairs(entries []ResourceEntry) [][2]string {
	out := make([][2]string, len(entries))
	for i, e := range entries {
		out[i] = [2]string{filepath.ToSlash(e.SourcePath), filepath.ToSlash(e.TargetPath)}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	return out
}

func TestResourcePathsSliceAllowWalkAndWatches(t *testing.T) {
	root := setupResourcesFixture(t)
	cwd := filepath.Join(root, "src-tauri")
	resolver := defaultResourceResolver{cwd: cwd}

	patterns := []string{
		"../empty-directory",
		"../src/script.js",
		"../src/assets",
		"../src/index.html",
		"../src/sounds",
		"../src/textures/**/*",
		"*.toml",
		"*.conf.json",
	}
	res, err := resolver.ResolvePaths(patterns, true)
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}

	want := [][2]string{
		{"../src/script.js", "_up_/src/script.js"},
		{"../src/assets/javascript.svg", "_up_/src/assets/javascript.svg"},
		{"../src/assets/tauri.svg", "_up_/src/assets/tauri.svg"},
		{"../src/assets/rust.svg", "_up_/src/assets/rust.svg"},
		{"../src/assets/lang/en.json", "_up_/src/assets/lang/en.json"},
		{"../src/assets/lang/ar.json", "_up_/src/assets/lang/ar.json"},
		{"../src/index.html", "_up_/src/index.html"},
		{"../src/sounds/lang/es.wav", "_up_/src/sounds/lang/es.wav"},
		{"../src/sounds/lang/fr.wav", "_up_/src/sounds/lang/fr.wav"},
		{"../src/textures/ground/earth.tex", "_up_/src/textures/ground/earth.tex"},
		{"../src/textures/ground/sand.tex", "_up_/src/textures/ground/sand.tex"},
		{"../src/textures/water.tex", "_up_/src/textures/water.tex"},
		{"../src/textures/fire.tex", "_up_/src/textures/fire.tex"},
		{"Cargo.toml", "Cargo.toml"},
		{"Tauri.toml", "Tauri.toml"},
		{"tauri.conf.json", "tauri.conf.json"},
	}
	sort.Slice(want, func(i, j int) bool {
		if want[i][0] != want[j][0] {
			return want[i][0] < want[j][0]
		}
		return want[i][1] < want[j][1]
	})

	got := entryPairs(res.Entries)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	watchRes, err := resolver.ResolvePaths([]string{
		"../src/script.js",
		"../src/assets",
		"../src/textures/**/*",
		"*.toml",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantWatch := []string{
		"../src/script.js",
		"../src/assets",
		"../src/textures",
		".",
	}
	gotWatch := make([]string, len(watchRes.RerunIfChanged))
	for i, w := range watchRes.RerunIfChanged {
		gotWatch[i] = filepath.ToSlash(w)
	}
	if !reflect.DeepEqual(gotWatch, wantWatch) {
		t.Fatalf("watches mismatch:\ngot:  %v\nwant: %v", gotWatch, wantWatch)
	}
}

func TestResourcePathsMapAllowWalkAndErrors(t *testing.T) {
	root := setupResourcesFixture(t)
	cwd := filepath.Join(root, "src-tauri")
	resolver := defaultResourceResolver{cwd: cwd}

	mapping := map[string]string{
		"../src/script.js":  "main.js",
		"../src/assets":     "",
		"../src/index.html": "frontend/index.html",
		"../src/sounds":     "voices",
		"../src/textures/*": "textures",
		"../src/tiles/**/*": "tiles",
		"*.toml":            "",
		"*.conf.json":       "json",
		"./some-folder/":    "some-target-folder/",
		"../src/style.css":  "",
	}
	res, err := resolver.ResolveMap(mapping, true)
	if err != nil {
		t.Fatalf("ResolveMap failed: %v", err)
	}
	want := [][2]string{
		{"../src/script.js", "main.js"},
		{"../src/assets/javascript.svg", "javascript.svg"},
		{"../src/assets/tauri.svg", "tauri.svg"},
		{"../src/assets/rust.svg", "rust.svg"},
		{"../src/assets/lang/en.json", "lang/en.json"},
		{"../src/assets/lang/ar.json", "lang/ar.json"},
		{"../src/index.html", "frontend/index.html"},
		{"../src/sounds/lang/es.wav", "voices/lang/es.wav"},
		{"../src/sounds/lang/fr.wav", "voices/lang/fr.wav"},
		{"../src/textures/water.tex", "textures/water.tex"},
		{"../src/textures/fire.tex", "textures/fire.tex"},
		{"../src/tiles/grass.tile", "tiles/grass.tile"},
		{"../src/tiles/stones.tile", "tiles/stones.tile"},
		{"../src/tiles/sky/grey.tile", "tiles/grey.tile"},
		{"../src/tiles/sky/yellow.tile", "tiles/yellow.tile"},
		{"Cargo.toml", "Cargo.toml"},
		{"Tauri.toml", "Tauri.toml"},
		{"tauri.conf.json", "json/tauri.conf.json"},
		{"some-folder/some-file.txt", "some-target-folder/some-file.txt"},
		{"../src/style.css", "style.css"},
	}
	sort.Slice(want, func(i, j int) bool {
		if want[i][0] != want[j][0] {
			return want[i][0] < want[j][0]
		}
		return want[i][1] < want[j][1]
	})
	got := entryPairs(res.Entries)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("map entries mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	// Error cases matching tauri-utils resources.rs tests.
	for _, pat := range []string{
		"../non-existent-file",
		"../non-existent-dir",
		"../src", // dir with allowWalk=false
		"../non-existent-glob-dir/*",
		"../src/dir/*", // matches only directories
	} {
		if _, err := resolver.ResolveMap(map[string]string{pat: "dst"}, false); err == nil {
			t.Errorf("expected error for pattern %q with allowWalk=false", pat)
		}
	}
}

func TestResourcePathsStarDoesNotCrossSlashAndAbsRoot(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "assets", "a.txt")
	b := filepath.Join(root, "assets", "nested", "b.txt")
	for _, p := range []string{a, b} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resolver := defaultResourceResolver{cwd: root}
	res, err := resolver.ResolvePaths([]string{"assets/*.txt"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 1 || filepath.ToSlash(res.Entries[0].TargetPath) != "assets/a.txt" {
		t.Fatalf("expected only assets/a.txt, got %+v", res.Entries)
	}
	if !reflect.DeepEqual(res.RerunIfChanged, []string{"assets"}) {
		t.Fatalf("expected watch [assets], got %v", res.RerunIfChanged)
	}
	if _, err := resolver.ResolvePaths([]string{"assets/*.png"}, true); err == nil {
		t.Fatal("expected error for unmatched glob assets/*.png")
	}

	absRes, err := resolver.ResolvePaths([]string{a}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantAbsTarget := filepath.ToSlash(resourceRelpath(a))
	if filepath.ToSlash(absRes.Entries[0].TargetPath) != wantAbsTarget {
		t.Fatalf("expected %q, got %q", wantAbsTarget, absRes.Entries[0].TargetPath)
	}
}
