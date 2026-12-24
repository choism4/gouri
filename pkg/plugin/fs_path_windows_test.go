package plugin

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/scopedfile"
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
	// The temporary folder can have a short name (RUNNER~1); results have the long one.
	long, err := resolvePathWithSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := NewFSPlugin()
	allow := filepath.Join(root, "**")
	for _, path := range []string{link, filepath.Join(link, "note")} {
		got, err := p.resolveAndValidatePath(scopeContext(allow, ""), path, nil)
		if err != nil || !isPathWithinRoot(got, long) {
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

func TestWindowsReparseKinds(t *testing.T) {
	const cloud = 0x9000001a
	const folder = syscall.FILE_ATTRIBUTE_DIRECTORY
	for _, tc := range []struct {
		tag, attrs uint32
		mounted    bool
		want       os.FileMode
	}{
		{cloud, folder, false, os.ModeDir}, {cloud, 0, false, 0}, {mountPointTag, folder, false, os.ModeSymlink}, {mountPointTag, folder, true, os.ModeDir},
	} {
		if got := reparseMode(os.ModeIrregular, tc.tag, tc.attrs, tc.mounted); got != tc.want {
			t.Errorf("%#x: %v want %v", tc.tag, got, tc.want)
		}
	}
}

func TestWindowsSubstScope(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_OS") != "Windows" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("temporary subst mapping only on a GitHub-hosted Windows runner")
	}
	root := t.TempDir()
	real := filepath.Join(root, "note.txt")
	if err := os.WriteFile(real, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	var drive string
	for letter := 'Z'; letter >= 'D'; letter-- {
		candidate := string(letter) + ":"
		if err := exec.Command("subst", candidate, root).Run(); err == nil {
			drive = candidate
			break
		}
	}
	if drive == "" {
		t.Fatal("could not assign a temporary drive")
	}
	defer func() {
		if err := exec.Command("subst", drive, "/D").Run(); err != nil {
			t.Errorf("remove temporary drive: %v", err)
		}
	}()
	base := drive + string(filepath.Separator)
	alias := filepath.Join(base, "note.txt")
	p := NewFSPlugin()
	raw, _ := json.Marshal(alias)
	allow := filepath.Join(base, "**")
	if got, err := p.handleReadTextFile(scopeContext(allow, ""), raw); err != nil || got != "ok" {
		t.Fatalf("read %v, %v", got, err)
	}
	for _, deny := range []string{real, alias} {
		if _, err := p.handleReadTextFile(scopeContext(allow, deny), raw); err == nil {
			t.Errorf("did not apply %q", deny)
		}
	}
}

type goneEntry struct{ os.DirEntry }

func (goneEntry) Type() os.FileMode { return os.ModeIrregular }
func (goneEntry) Name() string      { return "gone" }

func TestWindowsListingAfterRemoval(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	got, e := fsDirectoryEntries(dir, dir, append([]os.DirEntry{goneEntry{}}, entries...))
	if e != nil || len(got) != 1 || got[0].Name != "keep" {
		t.Fatal(got, e)
	}
}

// Use only a share explicitly supplied by the test host.
func TestWindowsShareRoot(t *testing.T) {
	share := os.Getenv("GOURI_TEST_UNC_ROOT")
	if share == "" {
		t.Skip("set GOURI_TEST_UNC_ROOT to a readable network share")
	}
	root, _ := splitFSRoot(share)
	if len(filepath.VolumeName(root)) <= 2 {
		t.Fatal("expected a UNC share")
	}
	expected, err := scopedfile.FinalDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolvePathWithSymlinks(root)
	if err != nil || got != expected {
		t.Fatalf("resolved %q, %v, want %q", got, err, expected)
	}
}
