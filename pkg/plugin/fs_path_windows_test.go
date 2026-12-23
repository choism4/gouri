package plugin

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWindowsScopeNames(t *testing.T) {
	for _, name := range []string{"report.", "report ", "report:stream", "CON", "NUL", "COM1", "LPT1"} {
		if validFSPath(filepath.Join(t.TempDir(), name)) {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestWindowsScopeExtensions(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"nul.txt", "LPT1.log", "CON.txt", "COM1.txt"} {
		path := filepath.Join(root, name)
		if !validFSPath(path) {
			continue
		}
		if err := os.WriteFile(path, []byte("ordinary"), 0600); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, entry := range entries {
			if entry.Name() == name && entry.Type().IsRegular() {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q missing from listing", name)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "ordinary" {
			t.Fatalf("read %q: %q %v", name, data, err)
		}
	}
}

func TestWindowsScopeShortName(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Long document name.txt")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wide, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf [32768]uint16
	n, err := syscall.GetShortPathName(wide, &buf[0], uint32(len(buf)))
	if err != nil || n >= uint32(len(buf)) {
		t.Fatalf("short path: %d %v", n, err)
	}
	short := syscall.UTF16ToString(buf[:n])
	if filepath.Base(short) == filepath.Base(path) {
		t.Skip("8.3 names disabled")
	}
	got, err := resolvePathWithSymlinks(short)
	if err != nil || filepath.Base(got) != filepath.Base(path) {
		t.Fatalf("long name: %q %v", got, err)
	}
}

func TestWindowsJunctionScope(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "docs")
	link := filepath.Join(root, "junction")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", "junction", "docs")
	cmd.Dir = root
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, output)
	}
	p := NewFSPlugin()
	allow := filepath.Join(root, "**")
	for _, path := range []string{link, filepath.Join(link, "note")} {
		got, err := p.resolveAndValidatePath(scopeContext(allow, ""), path, nil)
		if err != nil || !isPathWithinRoot(got, dir) {
			t.Fatalf("junction path %q %v", got, err)
		}
		if _, err := p.resolveAndValidatePath(scopeContext(allow, filepath.Join(dir, "**")), path, nil); err == nil {
			t.Fatal("expected refusal for denied directory")
		}
	}
	raw, _ := json.Marshal(link)
	for _, run := range []func(context.Context, json.RawMessage) (any, error){p.handleReadDir, p.handleStat} {
		if _, err := run(scopeContext(allow, filepath.Join(dir, "**")), raw); err == nil {
			t.Fatal("expected refusal for junction")
		}
	}
	if info, err := p.handleLstat(context.Background(), raw); err != nil || !info.(FSFileInfo).IsSymlink {
		t.Fatalf("junction lstat: %v %v", info, err)
	}
	listing, _ := json.Marshal(root)
	entries, err := p.handleReadDir(context.Background(), listing)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries.([]FSDirEntry) {
		if e.Name == "junction" && (!e.IsSymlink || e.IsDirectory || e.IsFile) {
			t.Fatalf("junction entry: %+v", e)
		}
	}
	watch, _ := json.Marshal(map[string]any{"paths": []string{link}})
	if _, err := p.handleWatchImmediate(scopeContext(allow, filepath.Join(dir, "**")), watch); err == nil {
		p.Close()
		t.Fatal("expected refusal for watch")
	}
}
