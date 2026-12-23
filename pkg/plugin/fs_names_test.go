package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestScopeNameMatching(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		pattern, name string
		want          bool
	}{
		{"*.txt", "Report.TXT", true}, {"[a-z].txt", "Q.txt", true}, {"[!A].txt", "a.txt", false}, {"Ä", "ä", false},
	} {
		if got := fsGlobMatch(tc.pattern, tc.name, true); got != tc.want {
			t.Errorf("%q matching %q = %v", tc.pattern, tc.name, got)
		}
	}
	scope := NewFSScope(core.FsScopeConfig{Allow: []string{filepath.Join(root, "*.txt")}, Deny: []string{filepath.Join(root, "draft*.txt")}}, nil)
	if scope.IsAllowed(filepath.Join(root, "Report.TXT")) != (runtime.GOOS != "linux") || scope.IsAllowed(filepath.Join(root, "Draft.txt")) {
		t.Error("unexpected scope decision")
	}
}

func TestScopeDiskNames(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS disk spelling")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"Résumé", "Re\u0301sume\u0301"}, {"Ångstrom", "A\u030angstrom"}, {"Folder", "folder"}} {
		dir := filepath.Join(root, pair[0])
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(root, pair[1])
		if _, err := os.Stat(alias); os.IsNotExist(err) {
			continue
		}
		got, err := resolvePathWithSymlinks(filepath.Join(alias, "new"))
		want := filepath.Join(dir, "new")
		if err != nil || got != want {
			t.Errorf("got %q %v want %q", got, err, want)
		}
	}
}

func TestScopeLinkResolution(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range [][2]string{{"one", "two"}, {"two", "future"}} {
		if err := os.Symlink(link[1], filepath.Join(root, link[0])); err != nil {
			t.Fatal(err)
		}
	}
	got, err := resolvePathWithSymlinks(filepath.Join(root, "one", "child"))
	if err != nil || got != filepath.Join(root, "future", "child") {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestFSLinkOperations(t *testing.T) {
	for _, op := range []string{"lstat", "rename", "remove", "recursive", "readDir"} {
		t.Run(op, func(t *testing.T) {
			root := t.TempDir()
			file, link, moved := filepath.Join(root, "file"), filepath.Join(root, "link"), filepath.Join(root, "moved")
			if err := os.WriteFile(file, nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(file, link); err != nil {
				t.Fatal(err)
			}
			p := NewFSPlugin(WithFSAllowedDirs(root))
			ctx := context.Background()
			args, _ := json.Marshal(map[string]any{"path": link, "oldPath": link, "newPath": moved, "recursive": op == "recursive"})
			switch op {
			case "lstat":
				info, err := p.handleLstat(ctx, args)
				if err != nil || !info.(FSFileInfo).IsSymlink {
					t.Fatalf("lstat = %+v %v", info, err)
				}
			case "rename":
				if _, err := p.handleRename(ctx, args); err != nil {
					t.Fatal(err)
				}
				if info, err := os.Lstat(moved); err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Fatal("expected moved link")
				}
			case "readDir":
				payload, _ := json.Marshal(map[string]string{"path": root})
				entries, err := p.handleReadDir(ctx, payload)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries.([]FSDirEntry) {
					if e.Name == "link" && (!e.IsSymlink || e.IsFile || e.IsDirectory) {
						t.Errorf("entry = %+v", e)
					}
				}
			default:
				if _, err := p.handleRemove(ctx, args); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(link); !os.IsNotExist(err) {
					t.Error("link remains")
				}
			}
			if _, err := os.Stat(file); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFSCreateThroughDirectoryLink(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Documents")
	link := filepath.Join(root, "Current")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	p := NewFSPlugin(WithFSAllowedDirs(root))
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		run  func(context.Context, json.RawMessage) (any, error)
		args map[string]any
	}{
		{"text", p.handleWriteTextFile, map[string]any{"contents": "hello"}},
		{"binary", p.handleWriteFile, map[string]any{"data": []int{1, 2}}},
		{"open", p.handleOpen, map[string]any{"write": true, "create": true}},
		{"folder", p.handleMkdir, map[string]any{}},
		{"copied", p.handleCopyFile, map[string]any{"fromPath": filepath.Join(link, "text")}},
		{"renamed", p.handleRename, map[string]any{"oldPath": filepath.Join(link, "copied")}},
	} {
		target := filepath.Join(link, tc.name)
		tc.args["path"], tc.args["toPath"], tc.args["newPath"] = target, target, target
		raw, err := json.Marshal(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		result, err := tc.run(ctx, raw)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.name == "open" {
			f, err := p.lookupOpenFile(result.(uint64))
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Lstat(filepath.Join(dir, tc.name)); err != nil {
			t.Fatal(err)
		}
	}
}
