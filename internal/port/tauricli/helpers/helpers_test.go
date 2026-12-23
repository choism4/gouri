// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package helpers

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/port/handlebars"
)

func TestJsonMapAndRender(t *testing.T) {
	m := NewJsonMap()
	m.Insert("name", "demo")
	m.Insert("count", 2)

	fsys := fstest.MapFS{
		"hello.txt":                   {Data: []byte("hi {{name}} ({{count}})")},
		"nested/Cargo.crate-manifest": {Data: []byte("[package]\nname = \"{{name}}\"\n")},
		"bin.dat":                     {Data: []byte{0xff, 0xfe, 0x00, 0x01}},
	}
	outDir := t.TempDir()
	hbs := handlebars.New()
	if err := Render(hbs, m.Inner(), fsys, ".", outDir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(outDir, "hello.txt"))
	if err != nil || string(got) != "hi demo (2)" {
		t.Errorf("hello.txt = %q err=%v", string(got), err)
	}
	// .crate-manifest renamed to .toml
	manifest, err := os.ReadFile(filepath.Join(outDir, "nested", "Cargo.toml"))
	if err != nil || string(manifest) != "[package]\nname = \"demo\"\n" {
		t.Errorf("Cargo.toml = %q err=%v", string(manifest), err)
	}
	bin, err := os.ReadFile(filepath.Join(outDir, "bin.dat"))
	if err != nil || len(bin) != 4 || bin[0] != 0xff || bin[3] != 0x01 {
		t.Errorf("bin.dat = %v err=%v", bin, err)
	}
}

func TestCopyFileAndFindInDirectory(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "sub", "dst.txt")
	if err := os.WriteFile(src, []byte("payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CopyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "payload" {
		t.Errorf("dst = %q err=%v", string(got), err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o755 {
			t.Errorf("CopyFile mode = %o, want 0755", fi.Mode().Perm())
		}
	}
	if err := CopyFile(filepath.Join(dir, "nope"), dst); err == nil {
		t.Error("expected error for missing source")
	}
	if err := CopyFile(dir, dst); err == nil {
		t.Error("expected error for directory source")
	}

	proj := filepath.Join(dir, "demo.xcodeproj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	found, err := FindInDirectory(dir, "*.xcodeproj")
	if err != nil || found != proj {
		t.Errorf("FindInDirectory = %q err=%v, want %q", found, err, proj)
	}
	if _, err := FindInDirectory(dir, "*.missing"); err == nil {
		t.Error("expected error when nothing matches")
	}
}
