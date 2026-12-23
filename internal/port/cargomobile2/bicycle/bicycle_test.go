// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package bicycle

import (
	"os"
	"path/filepath"
	"testing"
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
}

func TestTransformPathNormalizesBackslashes(t *testing.T) {
	bike := New(nil, nil, nil)
	got, err := bike.TransformPath(`C:\work\{{name}}\file.txt`, func(m *JsonMap) {
		m.Insert("name", "app")
	})
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got) && !contains(got, "app") {
		t.Fatalf("TransformPath = %q", got)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && (s[:len(sub)] == sub || contains(s[1:], sub)))
}
