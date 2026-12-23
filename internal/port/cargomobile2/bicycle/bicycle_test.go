// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package bicycle

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/rustpath"
)

func TestBicycleRenderAndStrictMode(t *testing.T) {
	bike := New(nil, nil, nil)
	got, err := bike.Render("Hello {{name}}!", func(m *JsonMap) {
		m.Insert("name", "<World>")
	})
	if err != nil || got != "Hello <World>!" {
		t.Fatalf("got %q err %v", got, err)
	}
	if _, err := bike.Render("{{missing}}", nil); err == nil {
		t.Fatal("expected strict mode error on missing var")
	}
}

func TestBicycleTraverseAndProcess(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	sub := filepath.Join(src, "{{sub}}")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "msg.txt.hbs"), []byte("hi {{name}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "run.sh"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bike := New(nil, nil, nil)
	err := bike.Process(src, dst, func(m *JsonMap) {
		m.Insert("sub", "nested")
		m.Insert("name", "go")
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "nested", "msg.txt"))
	if err != nil || string(got) != "hi go" {
		t.Fatalf("rendered = %q err %v", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(dst, "run.sh")); err != nil {
		t.Fatalf("copied file missing: %v", err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(dst, "run.sh")); err != nil || info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("run.sh must preserve executable mode, err=%v mode=%v", err, info.Mode())
		}
	}
	// Parent directory CreateDirectory action must precede child directory.
	acts, err := Traverse(src, dst, nil, DefaultTemplateExt)
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, a := range acts {
		if a.IsCreateDirectory() {
			dirs = append(dirs, a.Dest)
		}
	}
	// Mirror Rust VecDeque::push_front order: child directory precedes parent directory.
	if len(dirs) < 2 || dirs[0] != filepath.Join(dst, "{{sub}}") || dirs[1] != dst {
		t.Fatalf("directory order wrong (expected child before parent matching VecDeque::push_front): %v", dirs)
	}
}

func TestTransformPathNormalizesBackslashes(t *testing.T) {
	bike := New(nil, nil, nil)
	// Windows preserves \\?\ prefix and converts backslashes.
	gotWin, err := bike.TransformPathForOS(`\\?\C:\work\{{name}}\file.txt`, func(m *JsonMap) {
		m.Insert("name", "app")
	}, "windows")
	if err != nil || gotWin != `\\?\C:\work\app\file.txt` {
		t.Fatalf("TransformPath windows = %q err %v", gotWin, err)
	}
	// Unix leaves backslashes untouched (so `\{{` escapes handlebars) and keeps ".." and empty results.
	gotUnix, err := bike.TransformPathForOS(`a\b/{{up}}`, func(m *JsonMap) {
		m.Insert("up", "..")
	}, "linux")
	if err != nil || gotUnix != `a\b/..` {
		t.Fatalf("TransformPath unix = %q err %v", gotUnix, err)
	}
	gotEsc, err := bike.TransformPathForOS(`a\b\{{up}}`, func(m *JsonMap) {
		m.Insert("up", "..")
	}, "linux")
	if err != nil || gotEsc != `a\b{{up}}` {
		t.Fatalf("TransformPath unix escaped = %q err %v", gotEsc, err)
	}
	gotEmpty, err := bike.TransformPathForOS(`{{empty}}`, func(m *JsonMap) {
		m.Insert("empty", "")
	}, "linux")
	if err != nil || gotEmpty != "" {
		t.Fatalf("TransformPath empty = %q err %v", gotEmpty, err)
	}
	gotDot, err := bike.TransformPathForOS(`/a/./{{name}}//`, func(m *JsonMap) {
		m.Insert("name", "N")
	}, "linux")
	if err != nil || gotDot != "/a/N" {
		t.Fatalf("TransformPath dot/slashes = %q err %v, want /a/N", gotDot, err)
	}
	// Network share preserves both leading separators; PathBuf::collect pushes each component and re-splits slashes.
	if got := collectRustPath(`\\srv\shr\a\b`, rustpath.Windows); got != `\\srv\shr\a\b` {
		t.Fatalf("collectRustPath UNC = %q, want \\\\srv\\shr\\a\\b", got)
	}
	if got := collectRustPath(`\\?\C:\work\a/b\c`, rustpath.Windows); got != `\\?\C:\work\a\b\c` {
		t.Fatalf("collectRustPath verbatim slash = %q, want \\\\?\\C:\\work\\a\\b\\c", got)
	}
	// Verbatim disk path with reserved name stays verbatim.
	gotVerb, err := bike.TransformPathForOS(`\\?\C:\con\{{name}}\file.txt`, func(m *JsonMap) {
		m.Insert("name", "app")
	}, "windows")
	if err != nil || gotVerb != `\\?\C:\con\app\file.txt` {
		t.Fatalf("TransformPath verbatim reserved = %q err %v", gotVerb, err)
	}
}

func TestTraverseSymlinkDotHBSAndInvalidUTF8(t *testing.T) {
	src := t.TempDir()
	realDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(realDir, "inside.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, filepath.Join(src, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".hbs"), []byte("dot"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	bike := New(nil, nil, nil)
	if err := bike.Process(src, dst, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "linked", "inside.txt")); err != nil || string(data) != "ok" {
		t.Fatalf("symlinked dir not followed: %q err %v", string(data), err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, ".hbs")); err != nil || string(data) != "dot" {
		t.Fatalf(".hbs file mismatch: %q err %v", string(data), err)
	}
	// Invalid UTF-8 template must be rejected.
	badSrc := t.TempDir()
	if err := os.WriteFile(filepath.Join(badSrc, "bad.hbs"), []byte{0xff, 0xfe}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := bike.Process(badSrc, t.TempDir(), nil); err == nil {
		t.Fatal("expected invalid UTF-8 template error")
	}
}
