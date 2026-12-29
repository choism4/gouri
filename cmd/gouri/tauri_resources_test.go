package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// Source/target pairs from tauri-utils 2.11.1 ResourcePaths::iter.
// The CLI resolves globs at build time, including files created after migration.
func TestTauriBundleResourcePaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project [demo]")
	src := filepath.Join(root, "src-tauri")
	backend := filepath.Join(root, "go-backend")
	for _, d := range []string{src, backend} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(t *testing.T, name, value string) {
		t.Helper()
		p := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, config string
		want         map[string]string
	}{
		{"array", `["assets/**/*.json","../shared.txt"]`, map[string]string{
			"assets/root.json": "root", "assets/ko/sub/item.json": "item", "_up_/shared.txt": "shared"}},
		{"flat", `["assets/*"]`, map[string]string{"assets/root.json": "root", "assets/hello.txt": "hello"}},
		{"parent within source", `["assets/ko/../root.json"]`, map[string]string{"assets/ko/_up_/root.json": "root"}},
		{"literal space", `{"assets/hello.txt":" my file.txt"}`, map[string]string{" my file.txt": "hello"}},
		{"glob map", `{"assets/**/*.json":"locale/"}`, map[string]string{"locale/root.json": "root", "locale/item.json": "item"}},
		{"directory map", `{"assets/ko":"locale/"}`, map[string]string{"locale/sub/item.json": "item"}},
		{"mapped files", `{"assets/root.json":"named/","assets/hello.txt":"","../shared.txt":"../common"}`, map[string]string{
			"named": "root", "hello.txt": "hello", "_up_/common": "shared"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write(t, "tauri.conf.json", `{"identifier":"org.example.viewer","bundle":{"resources":`+tc.config+`}}`)
			for _, dir := range []string{backend, src} {
				opts := migrate.ProjectConfigOptions{SrcTauriDir: src}
				if dir != src {
					opts.OutputDir = dir
				}
				result, err := migrate.TranslateProjectConfig(opts)
				if err != nil {
					t.Fatal(err)
				}
				cfg, err := core.ParseConfig(result.ConfigJSON)
				if err != nil {
					t.Fatal(err)
				}
				write(t, "assets/root.json", "root")
				write(t, "assets/ko/sub/item.json", "item")
				write(t, "assets/hello.txt", "hello")
				write(t, "../shared.txt", "shared")
				dst := t.TempDir()
				files, err := bundleResourcesTo(dir, cfg, dst, make(outputClaims))
				if err != nil {
					t.Fatal(err)
				}
				got := map[string]string{}
				for _, file := range files {
					rel, err := filepath.Rel(dst, file)
					if err != nil {
						t.Fatal(err)
					}
					b, err := os.ReadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					got[filepath.ToSlash(rel)] = string(b)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("from %s: %v, want %v", dir, got, tc.want)
				}
			}
		})
	}
}

func TestTauriBundleCopiesLinkedFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "original"), []byte("demo"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("original", filepath.Join(dir, "data.link")); err != nil {
		t.Skip(err)
	}
	cfg := core.Config{}
	cfg.App.TauriWindowDefaults = true
	cfg.Bundle.Resources = core.BundleResources{{Source: "data.link", Dest: "data.txt"}}
	out := t.TempDir()
	if _, err := bundleResourcesTo(dir, cfg, out, make(outputClaims)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(out, "data.txt")
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("resource was not copied as a file: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "demo" {
		t.Fatalf("data %q: %v", b, err)
	}
}

func TestTauriResourceOutputClaims(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "app"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
	claims := make(outputClaims)
	if err := claims.claim(filepath.Join(out, "app"), "app executable"); err != nil {
		t.Fatal(err)
	}
	cfg := core.Config{}
	cfg.App.TauriWindowDefaults = true
	cfg.Bundle.Resources = core.BundleResources{{Source: "**/*"}}
	if _, err := bundleResourcesTo(src, cfg, out, claims); err == nil || !strings.Contains(err.Error(), "app executable") {
		t.Fatalf("expected output collision, got %v", err)
	}
}

func TestTauriEmptyResourceSource(t *testing.T) {
	dir := t.TempDir()
	for _, raw := range []string{`[""]`, `["."]`, `{"./":"files"}`, `{"":"data"}`} {
		t.Run(raw, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "tauri.conf.json"), []byte(`{"identifier":"org.example.test","bundle":{"resources":`+raw+`}}`), 0644); err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			result, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: dir, OutputDir: dest})
			if err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			if _, err := bundleResourcesTo(dest, result.Config, out, make(outputClaims)); err == nil {
				t.Errorf("invalid resource %s accepted", raw)
			}
			if files, err := os.ReadDir(out); err != nil || len(files) != 0 {
				t.Fatalf("unexpected files %v, err %v", files, err)
			}
		})
	}
}
