package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type fsTestRouter struct {
	t *testing.T
	r *ipc.Router
}

func newFSTestRouter(t *testing.T, opts ...FSOption) fsTestRouter {
	t.Helper()
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if err := NewFSPlugin(opts...).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	return fsTestRouter{t, r}
}

func (f fsTestRouter) try(cmd string, args any) core.InvokeResponse {
	f.t.Helper()
	rawArgs, _ := json.Marshal(args)
	rawReq, _ := json.Marshal(map[string]any{"id": "1", "cmd": cmd, "args": json.RawMessage(rawArgs)})
	return f.r.HandleRaw(context.Background(), rawReq)
}

func (f fsTestRouter) call(cmd string, args any) any {
	f.t.Helper()
	resp := f.try(cmd, args)
	if !resp.OK {
		f.t.Fatalf("%s(%v): %s", cmd, args, resp.Error)
	}
	return resp.Data
}

func (f fsTestRouter) rid(cmd string, args any) uint64 {
	f.t.Helper()
	rid, ok := f.call(cmd, args).(uint64)
	if !ok {
		f.t.Fatalf("%s did not return a rid", cmd)
	}
	return rid
}

func binaryData(t *testing.T, v any) []byte {
	t.Helper()
	m, ok := v.(map[string]string)
	if !ok {
		t.Fatalf("not a binary response: %#v", v)
	}
	b, err := base64.StdEncoding.DecodeString(m[ipc.BinaryResponseKey])
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// upstream plugins/fs/src/commands.rs create: File::create, write-only,
// truncating an existing file.
func TestFSCreate(t *testing.T) {
	dir := t.TempDir()
	f := newFSTestRouter(t, WithFSAllowedDirs(dir))
	p := filepath.Join(dir, "new.txt")
	if err := os.WriteFile(p, []byte("old contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	rid := f.rid(CmdFSCreate, map[string]any{"path": p})
	if got, _ := os.ReadFile(p); len(got) != 0 {
		t.Fatalf("create did not truncate: %q", got)
	}
	f.call(CmdFSWrite, map[string]any{"rid": rid, "dataBase64": base64.StdEncoding.EncodeToString([]byte("hi"))})
	if resp := f.try(CmdFSRead, map[string]any{"rid": rid, "len": 2}); resp.OK {
		t.Fatalf("a created handle is write-only upstream, read = %+v", resp)
	}
	f.call(CmdFSClose, map[string]any{"rid": rid})
	if got, _ := os.ReadFile(p); string(got) != "hi" {
		t.Fatalf("file = %q", got)
	}
	f.call(CmdFSClose, map[string]any{"rid": f.rid(CmdFSCreate, map[string]any{"path": filepath.Join(dir, "fresh")})})
	if _, err := os.Stat(filepath.Join(dir, "fresh")); err != nil {
		t.Fatal(err)
	}
}

func TestFSTruncate(t *testing.T) {
	dir := t.TempDir()
	f := newFSTestRouter(t, WithFSAllowedDirs(dir))
	p := filepath.Join(dir, "t.txt")
	_ = os.WriteFile(p, []byte("0123456789"), 0o644)
	f.call(CmdFSTruncate, map[string]any{"path": p, "len": 4})
	if got, _ := os.ReadFile(p); string(got) != "0123" {
		t.Fatalf("truncate(4) = %q", got)
	}
	f.call(CmdFSTruncate, map[string]any{"path": p, "len": 6})
	if got, _ := os.ReadFile(p); !bytes.Equal(got, []byte("0123\x00\x00")) {
		t.Fatalf("truncate(6) = %q, want zero extension", got)
	}
	f.call(CmdFSTruncate, map[string]any{"path": p})
	if got, _ := os.ReadFile(p); len(got) != 0 {
		t.Fatalf("truncate() = %q, want empty", got)
	}
	if resp := f.try(CmdFSTruncate, map[string]any{"path": filepath.Join(dir, "missing")}); resp.OK {
		t.Fatal("truncate created a missing file")
	}
	if _, err := os.Stat(filepath.Join(dir, "missing")); !os.IsNotExist(err) {
		t.Fatal("truncate created a missing file")
	}

	rid := f.rid(CmdFSOpen, map[string]any{"path": p, "write": true})
	f.call(CmdFSWrite, map[string]any{"rid": rid, "dataBase64": base64.StdEncoding.EncodeToString([]byte("abcdef"))})
	f.call(CmdFSFtruncate, map[string]any{"rid": rid, "len": 2})
	if got, _ := os.ReadFile(p); string(got) != "ab" {
		t.Fatalf("ftruncate(2) = %q", got)
	}
	f.call(CmdFSFtruncate, map[string]any{"rid": rid})
	if got, _ := os.ReadFile(p); len(got) != 0 {
		t.Fatalf("ftruncate() = %q", got)
	}
	f.call(CmdFSClose, map[string]any{"rid": rid})
	if resp := f.try(CmdFSFtruncate, map[string]any{"rid": rid}); resp.OK {
		t.Fatal("ftruncate on a closed rid succeeded")
	}
}

func TestFSSize(t *testing.T) {
	dir := t.TempDir()
	f := newFSTestRouter(t, WithFSAllowedDirs(dir))
	_ = os.WriteFile(filepath.Join(dir, "a"), make([]byte, 10), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "sub", "deep"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "sub", "b"), make([]byte, 20), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sub", "deep", "c"), make([]byte, 30), 0o644)
	if runtime.GOOS != "windows" {
		// upstream get_dir_size uses DirEntry::metadata, which does not
		// follow symlinks: a link is neither a file nor a dir and adds 0.
		_ = os.Symlink(filepath.Join(dir, "a"), filepath.Join(dir, "sub", "link"))
	}
	if got := f.call(CmdFSSize, map[string]any{"path": filepath.Join(dir, "a")}); got != uint64(10) {
		t.Fatalf("size(file) = %v", got)
	}
	if got := f.call(CmdFSSize, map[string]any{"path": filepath.Join(dir, "sub")}); got != uint64(50) {
		t.Fatalf("size(sub) = %v, want 50", got)
	}
	if got := f.call(CmdFSSize, map[string]any{"path": dir}); got != uint64(60) {
		t.Fatalf("size(dir) = %v, want 60", got)
	}
	if resp := f.try(CmdFSSize, map[string]any{"path": filepath.Join(dir, "missing")}); resp.OK {
		t.Fatal("size of a missing path succeeded")
	}
}

func readAllLines(t *testing.T, f fsTestRouter, args map[string]any) []string {
	t.Helper()
	rid := f.rid(CmdFSReadTextFileLines, args)
	var lines []string
	for i := 0; ; i++ {
		if i > 100 {
			t.Fatal("no end of iteration")
		}
		b := binaryData(t, f.call(CmdFSReadTextFileLinesNext, map[string]any{"rid": rid}))
		if len(b) == 0 {
			t.Fatal("empty next response")
		}
		if b[len(b)-1] == 1 {
			if len(b) != 1 {
				t.Fatalf("done response carries data: %v", b)
			}
			break
		}
		lines = append(lines, string(b[:len(b)-1]))
	}
	if resp := f.try(CmdFSReadTextFileLinesNext, map[string]any{"rid": rid}); resp.OK {
		t.Fatal("the reader was not closed at the end of iteration")
	}
	return lines
}

func TestFSReadTextFileLines(t *testing.T) {
	dir := t.TempDir()
	f := newFSTestRouter(t, WithFSAllowedDirs(dir))
	p := filepath.Join(dir, "lines.txt")
	_ = os.WriteFile(p, []byte("one\r\ntwo\n\nlast\rstill last"), 0o644)
	got := readAllLines(t, f, map[string]any{"path": p})
	if want := []string{"one", "two", "", "last\rstill last"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("lines = %q, want %q", got, want)
	}

	_ = os.WriteFile(p, []byte("a\n"), 0o644)
	if got := readAllLines(t, f, map[string]any{"path": p}); len(got) != 1 || got[0] != "a" {
		t.Fatalf("trailing newline: %q", got)
	}
	_ = os.WriteFile(p, nil, 0o644)
	if got := readAllLines(t, f, map[string]any{"path": p}); len(got) != 0 {
		t.Fatalf("empty file: %q", got)
	}

	// UTF-16LE: "ਊ" is 0x0A 0x0A, not a line feed; the split is
	// on aligned code units only.
	utf16le := []byte{'x', 0, 0x0a, 0x0a, 0x0d, 0, 0x0a, 0, 'y', 0}
	_ = os.WriteFile(p, utf16le, 0o644)
	got = readAllLines(t, f, map[string]any{"path": p, "encoding": "utf-16le"})
	if len(got) != 2 || got[0] != "x\x00\x0a\x0a" || got[1] != "y\x00" {
		t.Fatalf("utf-16le lines = %q", got)
	}
	utf16be := []byte{0, 'x', 0, 0x0d, 0, 0x0a, 0, 'y'}
	_ = os.WriteFile(p, utf16be, 0o644)
	got = readAllLines(t, f, map[string]any{"path": p, "encoding": "utf-16be"})
	if len(got) != 2 || got[0] != "\x00x" || got[1] != "\x00y" {
		t.Fatalf("utf-16be lines = %q", got)
	}

	// An early close (for await ... break) releases the reader.
	_ = os.WriteFile(p, []byte("1\n2\n3\n"), 0o644)
	rid := f.rid(CmdFSReadTextFileLines, map[string]any{"path": p})
	f.call(CmdFSReadTextFileLinesNext, map[string]any{"rid": rid})
	f.call(CmdFSClose, map[string]any{"rid": rid})
	if resp := f.try(CmdFSReadTextFileLinesNext, map[string]any{"rid": rid}); resp.OK {
		t.Fatal("next after close succeeded")
	}

	// A read error (a directory) closes the reader instead of looping.
	if runtime.GOOS != "windows" {
		rid = f.rid(CmdFSReadTextFileLines, map[string]any{"path": dir})
		if resp := f.try(CmdFSReadTextFileLinesNext, map[string]any{"rid": rid}); resp.OK {
			t.Fatal("reading lines of a directory succeeded")
		}
		if resp := f.try(CmdFSReadTextFileLinesNext, map[string]any{"rid": rid}); resp.OK || !strings.Contains(resp.Error, "not found") {
			t.Fatalf("the reader survived a read error: %+v", resp)
		}
	}
}

// Every new path command honours the allowed dirs like the rest of the plugin.
func TestFSNewPathCommandsStayInScope(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	_ = os.WriteFile(victim, []byte("keep me"), 0o644)
	f := newFSTestRouter(t, WithFSAllowedDirs(dir))
	for _, c := range []struct {
		cmd  string
		args map[string]any
	}{
		{CmdFSCreate, map[string]any{"path": victim}},
		{CmdFSTruncate, map[string]any{"path": victim}},
		{CmdFSSize, map[string]any{"path": outside}},
		{CmdFSReadTextFileLines, map[string]any{"path": victim}},
		{CmdFSCreate, map[string]any{"path": filepath.Join(dir, "..", filepath.Base(outside), "victim.txt")}},
	} {
		if resp := f.try(c.cmd, c.args); resp.OK || !strings.Contains(resp.Error, "outside allowed") {
			t.Errorf("%s(%v) = %+v, want outside allowed directories", c.cmd, c.args, resp)
		}
	}
	if got, _ := os.ReadFile(victim); string(got) != "keep me" {
		t.Fatalf("victim changed: %q", got)
	}
}
