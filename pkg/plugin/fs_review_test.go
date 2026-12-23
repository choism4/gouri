package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func scopeContext(allow, deny string) context.Context {
	entry := func(path string) json.RawMessage { b, _ := json.Marshal(map[string]string{"path": path}); return b }
	return ipc.WithCommandScope(context.Background(), &ipc.CommandScope{Allow: []json.RawMessage{entry(allow)}, Deny: []json.RawMessage{entry(deny)}})
}

func TestScopeRecursiveGrant(t *testing.T) {
	root := t.TempDir()
	pattern := filepath.Join(root, "**")
	allow := NewFSScope(core.FsScopeConfig{Allow: []string{pattern}}, nil)
	if allow.IsAllowed(root) || !allow.IsAllowed(filepath.Join(root, "child")) {
		t.Fatal("recursive grant must start below the directory")
	}
	deny := NewFSScope(core.FsScopeConfig{Allow: []string{root}, Deny: []string{pattern}}, nil)
	if deny.IsAllowed(root) {
		t.Fatal("recursive deny includes the directory")
	}
	p := NewFSPlugin()
	if _, err := p.resolveAndValidatePath(scopeContext(pattern, ""), root, nil); err == nil {
		t.Fatal("directory included in recursive grant")
	}
}

func TestScopeCasePolicy(t *testing.T) {
	for _, tc := range []struct{ pattern, name string }{{"Report", "report"}, {"[a-z]", "A"}, {"[Z]", "z"}, {"*.txt", "a.TXT"}} {
		if (scopeGlob{allow: true}).match(tc.pattern, tc.name, true) != (runtime.GOOS != "linux") {
			t.Errorf("allow %q", tc.pattern)
		}
		if !(scopeGlob{}).match(tc.pattern, tc.name, true) {
			t.Errorf("deny %q", tc.pattern)
		}
	}
}

func TestFSRenameSpelling(t *testing.T) {
	for _, pair := range [][2]string{{"report.txt", "Report.txt"}, {"notes", "Notes"}, {"café", "cafe\u0301"}} {
		t.Run(pair[0], func(t *testing.T) {
			root := t.TempDir()
			old, name := filepath.Join(root, pair[0]), filepath.Join(root, pair[1])
			var err error
			if pair[0] == "notes" {
				err = os.Mkdir(old, 0700)
			} else {
				err = os.WriteFile(old, nil, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(renameArgs{OldPath: old, NewPath: name})
			if _, err := NewFSPlugin().handleRename(scopeContext(filepath.Join(root, "*"), ""), raw); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 || entries[0].Name() != pair[1] {
				t.Fatalf("entries: %v, %v", entries, err)
			}
		})
	}
}

func TestFSExistsMissing(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(file, "child"), filepath.Join(root, strings.Repeat("x", 256))} {
		raw, _ := json.Marshal(path)
		if got, err := NewFSPlugin(WithFSAllowedDirs(root)).handleExists(context.Background(), raw); err != nil || got != false {
			t.Errorf("exists = %v %v", got, err)
		}
	}
}

func TestScopeLinkNames(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "docs")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "note")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "shortcut")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	allow := filepath.Join(root, "**")
	p := NewFSPlugin()
	for _, deny := range []string{filepath.Join(dir, "**"), filepath.Join(root, "short*")} {
		ctx := scopeContext(allow, deny)
		if _, err := p.resolveAndValidatePath(ctx, link, nil); err == nil {
			t.Errorf("expected refusal for %q", deny)
		}
		scope := NewFSScope(core.FsScopeConfig{Allow: []string{allow}, Deny: []string{deny}}, nil)
		if scope.IsAllowed(link) {
			t.Errorf("asset allowed by %q", deny)
		}
		raw, _ := json.Marshal(renameArgs{OldPath: link, NewPath: filepath.Join(root, "moved")})
		if _, err := p.handleRename(ctx, raw); err == nil {
			t.Fatal("renamed disallowed entry")
		}
	}
}

func TestLinkComponents(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "docs")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, target string
		valid        bool
	}{
		{"parent", filepath.Join("..", "file"), true}, {"loop", "loop", false}, {"missing", "unknown" + string(filepath.Separator) + ".." + string(filepath.Separator) + "file", false},
	} {
		path := filepath.Join(dir, tc.name)
		if err := os.Symlink(tc.target, path); err != nil {
			t.Fatal(err)
		}
		got, err := resolvePathWithSymlinks(path)
		if tc.valid && (err != nil || got != filepath.Join(root, "file")) || !tc.valid && err == nil {
			t.Errorf("%s: %q %v", tc.name, got, err)
		}
	}
}

func TestScopeLinkLimit(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := "note"
	for i := 1; i <= 41; i++ {
		name := "entry" + strconv.Itoa(i)
		path := filepath.Join(root, name)
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		target = name
		if i >= 40 {
			got, err := resolvePathWithSymlinks(path)
			if i == 40 && (err != nil || got != filepath.Join(root, "note")) {
				t.Fatalf("40 links: %q %v", got, err)
			}
			if i == 41 && err == nil {
				t.Fatal("expected link limit")
			}
		}
	}
}

func TestRenameReplacesLinkEntry(t *testing.T) {
	root := t.TempDir()
	a, b, link := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "link")
	for _, path := range []string{a, b} {
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(renameArgs{OldPath: a, NewPath: link})
	if _, err := NewFSPlugin(WithFSAllowedDirs(root)).handleRename(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{b: "b", link: "a"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("read %q: %q %v", path, data, err)
		}
	}
}

func TestSearchOnlyFolderCommands(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("Unix search permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0311); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	p := NewFSPlugin(WithFSAllowedDirs(dir))
	path := filepath.Join(dir, "note")
	raw, _ := json.Marshal(map[string]string{"path": path, "contents": "test"})
	ctx := context.Background()
	if _, err := p.handleWriteTextFile(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if ok, err := p.handleExists(ctx, raw); err != nil || ok != true {
		t.Fatalf("exists %v %v", ok, err)
	}
	if _, err := p.handleStat(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := p.handleRemove(ctx, raw); err != nil {
		t.Fatal(err)
	}
}
