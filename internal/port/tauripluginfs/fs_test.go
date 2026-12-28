package tauripluginfs

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

type client struct {
	t     *testing.T
	p     *plugin
	table *resources.ResourceTable
	dir   string // may be used by pages
	out   string // may not
}

// page is the page that calls.
type page struct{ ipc.Webview }

func (page) Eval(string) error                            { return nil }
func (page) ChannelInterceptor() ipc.ChannelInterceptorFn { return nil }

func newClient(t *testing.T, allow, deny []string) *client {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, p: &plugin{}, table: resources.NewTable(), dir: filepath.Join(root, "in"), out: filepath.Join(root, "out")}
	for _, d := range []string{c.dir, c.out} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c.p.paths = func() *path.PathResolver {
		r := path.NewPathResolver("com.example.fs", "fs")
		r.Override = &path.AppDirectoriesOverride{Root: &c.dir}
		return r
	}
	in := func(list []string) (all []string) {
		for _, s := range list {
			all = append(all, strings.NewReplacer("IN", c.dir, "/", string(filepath.Separator)).Replace(s))
		}
		return all
	}
	allow, deny = in(allow), in(deny)
	c.p.entries = func(ipc.Invoke) ([]string, []string, error) { return allow, deny, nil }
	if c.p.scope, err = c.p.newScope(nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.table.CloseAll)
	return c
}

func (c *client) run(command string, body ipc.InvokeBody, headers http.Header) (ipc.InvokeResponseBody, string) {
	c.t.Helper()
	run, ok := c.p.commands()[command]
	if !ok {
		c.t.Fatal(command)
	}
	out, err := run.Respond(&plugincommand.Call{Table: c.table, Invoke: ipc.Invoke{Message: ipc.NewInvokeMessage(page{}, command, body, headers)}})
	if err != nil {
		return out, "error " + err.Error()
	}
	return out, ""
}

func (c *client) fill(s string) string {
	quoted := func(s string) string { b, _ := json.Marshal(s); return strings.Trim(string(b), `"`) }
	return strings.NewReplacer("IN", quoted(c.dir), "OUT", quoted(c.out)).Replace(s)
}

// call returns the answer as JSON, or the text of an answer in bytes.
func (c *client) call(command, args string) string {
	c.t.Helper()
	body, fail := c.run(command, ipc.NewInvokeBodyJSON(json.RawMessage(c.fill(args))), nil)
	if fail != "" {
		return fail
	}
	if body.Kind == ipc.InvokeResponseBodyRaw {
		return string(body.Raw)
	}
	var v any
	if err := body.DeserializeInto(&v); err != nil {
		c.t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (c *client) expect(want, command, args string) {
	c.t.Helper()
	plain := strings.NewReplacer("IN", c.dir, "OUT", c.out).Replace(want)
	if got := c.call(command, args); got != plain {
		c.t.Errorf("%s %s:\n got %q\nwant %q", command, args, got, plain)
	}
}

func (c *client) write(command, name, options string, body ipc.InvokeBody) string {
	h := http.Header{}
	h.Set("path", strings.NewReplacer("IN", c.dir, "OUT", c.out).Replace(name))
	if options != "" {
		h.Set("options", options)
	}
	_, fail := c.run(command, body, h)
	return fail
}

const (
	noFile = "No such file or directory (os error 2)"
	all    = "IN/**"
)

func unix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("texts and rights of Unix")
	}
}

func TestFiles(t *testing.T) {
	unix(t)
	c := newClient(t, []string{all, "IN"}, nil)
	c.expect("false", "exists", `{"path":"IN/a.txt"}`)
	if got := c.write("write_text_file", "IN/a%20b.txt", "", ipc.NewInvokeBodyRaw([]byte("héllo"))); got != "" {
		t.Error(got)
	}
	c.expect("true", "exists", `{"path":"IN/a b.txt"}`)
	c.expect("héllo", "read_text_file", `{"path":"IN/a b.txt"}`)
	c.expect("héllo", "read_file", `{"path":"file://IN/a%20b.txt"}`)
	for _, w := range [][3]string{
		{"IN/a%20b.txt", `{"append":true}`, ""}, {"IN/a%20b.txt", "undefined", ""}, {"IN/a%20b.txt", `{"append":true}`, ""},
		{"IN/none.txt", `{"create":false}`, "error failed to open file at path: IN/none.txt with error: " + noFile},
		{"IN/a%20b.txt", `{"createNew":true}`, "error failed to open file at path: IN/a b.txt with error: File exists (os error 17)"},
		{"IN/m.txt", `{"mode":384}`, ""},
		{"IN/m.txt", `{"append":"yes"}`, "error invalid write file options {\"append\":\"yes\"}: invalid type: string \"yes\", expected a boolean"},
		{"IN/%ff", ``, "error path is not a valid UTF-8"},
		{"../x", ``, "error Unsafe PathBuf: cannot traverse directory, rewrite the path without the use of `../`"},
	} {
		if got, want := c.write("write_file", w[0], w[1], ipc.NewInvokeBodyJSON(json.RawMessage(`[49,50]`))), strings.ReplaceAll(w[2], "IN", c.dir); got != want {
			t.Errorf("%v: %q, want %q", w, got, want)
		}
	}
	c.expect("1212", "read_file", `{"path":"IN/a b.txt"}`)
	if info, err := os.Stat(filepath.Join(c.dir, "m.txt")); err != nil || info.Mode() != 0o600 {
		t.Error(info, err)
	}
	for body, want := range map[string]string{`[1,256]`: "error invalid byte in the data to write: 256", `[1,-1]`: "error invalid byte in the data to write: -1", `{}`: "error unexpected invoke body"} {
		if got := c.write("write_file", "IN/bad", "", ipc.NewInvokeBodyJSON(json.RawMessage(body))); got != want {
			t.Errorf("%s: %q", body, got)
		}
	}
	if _, got := c.run("write_file", ipc.NewInvokeBodyRaw(nil), nil); got != "error missing file path" {
		t.Error(got)
	}

	c.expect("null", "copy_file", `{"fromPath":"IN/a b.txt","toPath":"IN/copy"}`)
	c.expect("1212", "read_file", `{"path":"IN/copy"}`)
	c.expect("null", "copy_file", `{"fromPath":"IN/m.txt","toPath":"IN/copy"}`)
	c.expect("12", "read_file", `{"path":"IN/copy"}`)
	if info, err := os.Stat(filepath.Join(c.dir, "copy")); err != nil || info.Mode() != 0o600 {
		t.Error("the mode of a copy", info, err)
	}
	c.expect("error failed to copy file from path: IN/no, to path: IN/copy with error: "+noFile, "copy_file", `{"fromPath":"IN/no","toPath":"IN/copy"}`)
	c.expect("error failed to copy file from path: IN, to path: IN/copy with error: the source path is neither a regular file nor a symlink to a regular file", "copy_file", `{"fromPath":"IN","toPath":"IN/copy"}`)

	c.expect("null", "truncate", `{"path":"IN/a b.txt","len":3}`)
	c.expect("121", "read_file", `{"path":"IN/a b.txt"}`)
	c.expect("null", "truncate", `{"path":"IN/a b.txt"}`)
	c.expect("", "read_file", `{"path":"IN/a b.txt"}`)
	c.expect("error failed to open file at path: IN/no with error: "+noFile, "truncate", `{"path":"IN/no"}`)
	c.expect("error failed to truncate file at path: IN/copy with error: out of range integral type conversion attempted", "truncate", `{"path":"IN/copy","len":18446744073709551615}`)

	c.expect("null", "rename", `{"oldPath":"IN/copy","newPath":"IN/moved"}`)
	c.expect("error failed to rename old path: IN/copy to new path: IN/x with error: "+noFile, "rename", `{"oldPath":"IN/copy","newPath":"IN/x"}`)
	c.expect("error failed to read file as text at path: IN with error: Is a directory (os error 21)", "read_file", `{"path":"IN"}`)
	c.expect("error failed to open file at path: IN/no with error: "+noFile, "read_file", `{"path":"IN/no"}`)
	c.expect("2", "size", `{"path":"IN/moved"}`)
	c.expect("error "+noFile, "size", `{"path":"IN/no"}`)
	c.expect("null", "remove", `{"path":"IN/moved"}`)
	c.expect("error failed to get metadata of path: IN/moved with error: "+noFile, "remove", `{"path":"IN/moved"}`)
	c.expect("error URL is not a valid path", "exists", `{"path":"https://example.com/a"}`)
	c.expect("error invalid args `path` for command `exists`: invalid type: integer `5`, expected a string representing an file URL or a path", "exists", `{"path":5}`)
	c.expect("error invalid args `path` for command `exists`: invalid value: string \"IN/../x\", expected Unsafe PathBuf: cannot traverse directory, rewrite the path without the use of `../`", "exists", `{"path":"IN/../x"}`)
	c.expect("null", "start_accessing_security_scoped_resource", `{"path":"IN"}`)
}

func TestFolders(t *testing.T) {
	unix(t)
	c := newClient(t, []string{all, "IN"}, nil)
	c.expect("null", "mkdir", `{"path":"IN/d"}`)
	c.expect("error failed to create directory at path: IN/d with error: File exists (os error 17)", "mkdir", `{"path":"IN/d"}`)
	c.expect("error failed to create directory at path: IN/e/f with error: "+noFile, "mkdir", `{"path":"IN/e/f"}`)
	c.expect("null", "mkdir", `{"path":"IN/e/f/g","options":{"recursive":true,"mode":448}}`)
	c.expect("null", "mkdir", `{"path":"IN/e/f","options":{"recursive":true}}`)
	if info, err := os.Stat(filepath.Join(c.dir, "e", "f")); err != nil || info.Mode().Perm() != 0o700 {
		t.Error(info, err)
	}
	for _, f := range []string{"d/1", "d/2", "e/3"} {
		if err := os.WriteFile(filepath.Join(c.dir, f), []byte("four"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("d", filepath.Join(c.dir, "l")); err != nil {
		t.Fatal(err)
	}
	var entries []dirEntry
	if err := json.Unmarshal([]byte(c.call("read_dir", `{"path":"IN"}`)), &entries); err != nil || len(entries) != 3 { // d, e, l
		t.Fatal(entries, err)
	}
	for _, e := range entries {
		if want := (dirEntry{Name: e.Name, IsDirectory: e.Name != "l", IsSymlink: e.Name == "l"}); e != want {
			t.Errorf("%+v", e)
		}
	}
	c.expect("12", "size", `{"path":"IN"}`)
	c.expect("error failed to read directory at path: IN/none with error: "+noFile, "read_dir", `{"path":"IN/none"}`)
	c.expect("error failed to read directory at path: IN/d/1 with error: Not a directory (os error 20)", "read_dir", `{"path":"IN/d/1"}`)
	c.expect("error failed to remove path: IN/d with error: Directory not empty (os error "+map[string]string{"darwin": "66", "linux": "39"}[runtime.GOOS]+")", "remove", `{"path":"IN/d"}`)
	c.expect("null", "remove", `{"path":"IN/l","options":{"recursive":true}}`)
	c.expect("true", "exists", `{"path":"IN/d/1"}`)
	c.expect("null", "remove", `{"path":"IN/d","options":{"recursive":true}}`)
	c.expect("false", "exists", `{"path":"IN/d"}`)
	c.expect("null", "remove", `{"path":"IN/e/f/g"}`)
	c.expect("null", "mkdir", `{"path":"IN/empty"}`)
	c.expect("null", "rename", `{"oldPath":"IN/e","newPath":"IN/empty"}`) // onto an empty folder
}

func TestInfo(t *testing.T) {
	unix(t)
	c := newClient(t, []string{all, "IN"}, nil)
	name := filepath.Join(c.dir, "f")
	if err := os.WriteFile(name, []byte("12345"), 0o440); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("f", filepath.Join(c.dir, "l")); err != nil {
		t.Fatal(err)
	}
	info := func(command, args string) (i fileInfo) {
		t.Helper()
		if err := json.Unmarshal([]byte(c.call(command, args)), &i); err != nil {
			t.Fatal(err)
		}
		return i
	}
	st, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	rid := c.call("open", `{"path":"IN/f"}`)
	for i, f := range []fileInfo{info("stat", `{"path":"IN/l"}`), info("lstat", `{"path":"IN/f"}`), info("fstat", `{"rid":`+rid+`}`)} {
		if !f.IsFile || f.IsDirectory || f.IsSymlink || f.Size != 5 || !f.Readonly || *f.Mode != 0o100440 || *f.Mtime != uint64(st.ModTime().UnixMilli()) || f.FileAttributes != nil || *f.Nlink != 1 || *f.Ino == 0 || *f.UID != uint32(os.Getuid()) {
			t.Errorf("%d: %+v", i, f)
		}
		if f.Birthtime != nil && *f.Birthtime > *f.Mtime {
			t.Errorf("%d: %d after %d", i, *f.Birthtime, *f.Mtime)
		} else if f.Birthtime == nil && runtime.GOOS == "darwin" {
			t.Errorf("%d: no birthtime", i)
		}
	}
	if l := info("lstat", `{"path":"IN/l"}`); !l.IsSymlink || l.IsFile || l.IsDirectory {
		t.Errorf("%+v", l)
	}
	if d := info("stat", `{"path":"IN"}`); !d.IsDirectory || d.Readonly {
		t.Errorf("%+v", d)
	}
	if got := c.call("stat", `{"path":"IN/f"}`); !strings.Contains(got, `"fileAttribues":null`) {
		t.Error(got)
	}
	c.expect("error failed to get metadata of path: IN/no with error: "+noFile, "stat", `{"path":"IN/no"}`)
}

func TestHandle(t *testing.T) {
	unix(t)
	c := newClient(t, []string{all}, nil)
	rid := c.call("create", `{"path":"IN/f"}`)
	on := func(rest string) string { return `{"rid":` + rid + rest + `}` }
	c.expect("4", "write", on(`,"data":[97,98,99,100]`))
	c.expect("error failed to read bytes from file with error: Bad file descriptor (os error 9)", "read", on(`,"len":1`))
	c.expect("null", "ftruncate", on(`,"len":6`))
	rid = c.call("open", `{"path":"IN/f","options":{"write":true}}`)
	read := func(want string, n int) {
		t.Helper()
		c.expect(want+string(binary.BigEndian.AppendUint64(nil, uint64(len(want)))), "read", on(`,"len":`+string(rune('0'+n))))
	}
	read("ab", 2)
	c.expect("3", "seek", on(`,"offset":1,"whence":1`))
	read("d\x00\x00", 9)
	read("", 9)
	c.expect("4", "seek", on(`,"offset":-2,"whence":2`))
	c.expect("0", "seek", on(`,"offset":0,"whence":0`))
	c.expect("error invalid seek offset -1: it must not be negative with SeekMode.Start", "seek", on(`,"offset":-1,"whence":0`))
	c.expect("error failed to seek file with error: Invalid argument (os error 22)", "seek", on(`,"offset":-9,"whence":1`))
	c.expect("error invalid args `whence` for command `seek`: invalid value: 3, expected one of: 0, 1, 2", "seek", on(`,"offset":0,"whence":3`))
	c.expect("null", "ftruncate", on(``))
	read("", 1)
	c.expect("error The resource id 7 is invalid.", "read", `{"rid":7,"len":1}`)
	c.expect("error failed to open file at path: IN/f with error: must specify at least one of read, write, or append access", "open", `{"path":"IN/f","options":{"read":false}}`)
	c.expect("error failed to open file at path: IN/f with error: creating or truncating a file requires write or append access", "open", `{"path":"IN/f","options":{"create":true}}`)
	c.expect("error failed to open file at path: IN/f with error: append and truncate cannot both be enabled", "open", `{"path":"IN/f","options":{"append":true,"truncate":true}}`)

	big := filepath.Join(c.dir, "big")
	if err := os.WriteFile(big, make([]byte, 2*minReadLen), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(big)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := &file{File: f}
	if a, b := h.cappedReadLen(10), h.cappedReadLen(1<<63); a != 10 || b != 2*minReadLen {
		t.Error(a, b)
	}
	_, _ = f.Seek(0, io.SeekEnd)
	if a := h.cappedReadLen(1 << 63); a != minReadLen {
		t.Error(a)
	}
}

func TestFileAPIVersions(t *testing.T) {
	c := newClient(t, []string{all}, nil)
	c.p.api = apiForVersion("2.0.1")
	c.expect("null", "write_text_file", `{"path":"IN/f","data":"a"}`)
	c.expect("null", "write_text_file", `{"path":"IN/f","data":"b","options":{"append":true}}`)
	c.expect(`"ab"`, "read_text_file", `{"path":"IN/f"}`)
	c.expect("ab", "read_file", `{"path":"IN/f"}`)
	if got := c.call("write_text_file", `{"path":"OUT/f","data":"no"}`); !strings.HasPrefix(got, "error forbidden path") {
		t.Fatalf("legacy text write outside the scope returned %q", got)
	}
	for _, tc := range []struct {
		version, first, eof string
	}{
		{"2.0.0", "[[97,98,0],2]", "[[0,0,0],0]"},
		{"2.0.1", "[[97,98,0],2]", "[[0,0,0],0]"},
		{"2.0.2", "ab\x00" + string(binary.BigEndian.AppendUint64(nil, 2)), strings.Repeat("\x00", 11)},
		{"2.6.0", "ab\x00" + string(binary.BigEndian.AppendUint64(nil, 2)), strings.Repeat("\x00", 11)},
		{"2.7.0", "ab" + string(binary.BigEndian.AppendUint64(nil, 2)), strings.Repeat("\x00", 8)},
	} {
		t.Run(tc.version, func(t *testing.T) {
			c.p.api = apiForVersion(tc.version)
			rid := c.call("open", `{"path":"IN/f"}`)
			args := `{"rid":` + rid + `,"len":3}`
			c.expect(tc.first, "read", args)
			c.expect(tc.eof, "read", args)
		})
	}
}

func TestLineAPIVersions(t *testing.T) {
	c := newClient(t, []string{all}, nil)
	if err := os.WriteFile(filepath.Join(c.dir, "text"), []byte("a\r\n\n\xff\n끝"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version string
		lines   []string
	}{
		{"2.0.3", []string{`["a",false]`, `["",false]`, `[null,false]`, `["끝",false]`, `[null,true]`}},
		{"2.1.0", []string{"a\x00", "\x00", "\xff\x00", "끝\x00", "\x01"}},
		{"2.4.5", []string{"a\x00", "\x00", "\xff\x00", "끝\x00", "\x01"}},
	} {
		c.p.api = apiForVersion(tc.version)
		rid := c.call("read_text_file_lines", `{"path":"IN/text","options":{"encoding":"utf-16le"}}`)
		for _, want := range tc.lines {
			c.expect(want, "read_text_file_lines_next", `{"rid":`+rid+`}`)
		}
	}
	c.p.api = apiForVersion("2.0.3")
	if got := c.call("read_text_file", `{"path":"IN/text"}`); !strings.HasSuffix(got, "stream did not contain valid UTF-8") {
		t.Fatal(got)
	}
	c.p.api = apiForVersion("2.1.0")
	c.expect("a\r\n\n\xff\n끝", "read_text_file", `{"path":"IN/text"}`)
}

func TestWriteAPIVersions(t *testing.T) {
	c := newClient(t, []string{all}, nil)
	for _, version := range []string{"2.4.2", "2.4.3"} {
		c.p.api = apiForVersion(version)
		if got := c.write("write_file", "IN/file", "", ipc.NewInvokeBodyJSON(json.RawMessage(`{}`))); got != "error unexpected invoke body" {
			t.Fatalf("%s: %s", version, got)
		}
		want := "false"
		if version == "2.4.3" {
			want = "true"
		}
		c.expect(want, "exists", `{"path":"IN/file"}`)
	}
	bytes := ipc.NewInvokeBodyJSON(json.RawMessage(`[65,322,-1,"C",null]`))
	c.p.api = apiForVersion("2.5.2")
	if got := c.write("write_text_file", "IN/file", `{"append":"yes"}`, bytes); got != "" {
		t.Fatal(got)
	}
	c.expect("AB", "read_file", `{"path":"IN/file"}`)
	c.p.api = apiForVersion("2.6.0")
	if got := c.write("write_text_file", "IN/file", "", bytes); got != "error invalid byte in the data to write: 322" {
		t.Fatal(got)
	}
}

func TestLines(t *testing.T) {
	encode := func(s string, order binary.ByteOrder) (b []byte) {
		if order == nil {
			return []byte(s)
		}
		for _, u := range utf16.Encode([]rune(s)) {
			b = order.(binary.AppendByteOrder).AppendUint16(b, u)
		}
		return b
	}
	for name, order := range map[string]binary.ByteOrder{"utf-8": nil, "utf-16le": binary.LittleEndian, "utf-16be": binary.BigEndian} {
		for text, want := range map[string][]string{
			"line 1\nline2\nline 3\r\nline 4": {"line 1", "line2", "line 3", "line 4"},
			"a\n\nb\n":                        {"a", "", "b"},
			"line2ਗ\nx":                       {"line2ਗ", "x"},
			"ਗĀ\nnext\r\nlast\n":              {"ਗĀ", "next", "last"},
			"Āਗ\nnext":                        {"Āਗ", "next"},
			"a\rb\r\n":                        {"a\rb"},
			"":                                nil,
		} {
			lf, cr := lfCRBytes(&name)
			l := &lines{r: bufio.NewReaderSize(bytes.NewReader(encode(text, order)), 16), lf: lf, cr: cr}
			for _, w := range want {
				if got, err := l.next(); err != nil || !bytes.Equal(got, encode(w, order)) {
					t.Errorf("%s %q: %q %v, want %q", name, text, got, err, w)
				}
			}
			if got, err := l.next(); !errors.Is(err, io.EOF) {
				t.Errorf("%s %q: %q %v at the end", name, text, got, err)
			}
		}
	}
	unix(t)
	c := newClient(t, []string{all, "IN"}, nil)
	if err := os.WriteFile(filepath.Join(c.dir, "l"), []byte("one\ntwo"), 0o600); err != nil {
		t.Fatal(err)
	}
	rid := c.call("read_text_file_lines", `{"path":"IN/l","options":{"encoding":"utf-8"}}`)
	for _, want := range []string{"one\x00", "two\x00", "\x01", "error The resource id " + rid + " is invalid."} {
		c.expect(want, "read_text_file_lines_next", `{"rid":`+rid+`}`)
	}
	rid = c.call("read_text_file_lines", `{"path":"IN"}`)
	c.expect("error failed to read line with error: Is a directory (os error 21)", "read_text_file_lines_next", `{"rid":`+rid+`}`)
	c.expect("error The resource id "+rid+" is invalid.", "read_text_file_lines_next", `{"rid":`+rid+`}`)
}

func TestScope(t *testing.T) {
	unix(t)
	c := newClient(t, []string{"IN/*", "IN/deep/**", "IN/named-link"}, []string{"IN/secret", "IN/deep/no/**"})
	for _, d := range []string{"in/deep/no", "in/sub", "in/secret"} {
		if err := os.MkdirAll(filepath.Join(filepath.Dir(c.dir), d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{c.dir + "/f", c.dir + "/.hidden", c.dir + "/sub/f", c.dir + "/deep/a", c.dir + "/deep/no/a", c.dir + "/secret/f", c.out + "/f"} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"to-out": c.out + "/f", "to-out-dir": c.out, "to-new": "../out/new", "to-secret": "secret", "loop": "loop", "good": "f", "deep/up": ".."} {
		if err := os.Symlink(to, filepath.Join(c.dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, ok := range []string{"IN/f", "IN/good", "IN/deep/a", "IN/deep/x/y/z", "IN/not-there", "IN/deep/./a"} {
		if got := c.call("exists", `{"path":"`+ok+`"}`); strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", ok, got)
		}
	}
	for _, no := range []string{
		"IN/sub/f", "IN/.hidden", "IN/secret", "IN/secret/f", "IN/to-secret", "IN/deep/no/a", "OUT/f", "IN/to-out", "IN/to-out-dir/f", "IN/to-out-dir/new/f",
		"IN/to-new", "IN/loop", "IN/loop/x", "IN/deep/up/sub/f", "/etc/passwd", "relative",
	} {
		c.expect("error forbidden path: "+no, "exists", `{"path":"`+no+`"}`)
	}
	c.expect("error forbidden path: OUT/x/../f", "exists", `{"path":"file://OUT/x%2F..%2Ff"}`)
	if got := c.write("write_file", "IN/to-new", "", ipc.NewInvokeBodyRaw(nil)); got != "error forbidden path: "+c.dir+"/to-new" {
		t.Error(got)
	}
	c.expect("error forbidden path: OUT/f", "copy_file", `{"fromPath":"IN/f","toPath":"OUT/f"}`)
	c.expect("error forbidden path: OUT/f", "rename", `{"oldPath":"OUT/f","newPath":"IN/g"}`)

	c.p.dev = true
	c.expect("error forbidden path: OUT/f, maybe it is not allowed on the scope for `allow-read-text-file-lines` permission in your capability file", "read_text_file_lines", `{"path":"OUT/f"}`)
	c.expect("error forbidden path: IN/secret", "stat", `{"path":"IN/secret"}`)

	// What a person drops on a window, or chooses in a dialog.
	c.p.dropped([]string{c.out + "/f", c.dir + "/sub"})
	c.expect("x", "read_file", `{"path":"OUT/f"}`)
	c.expect("x", "read_file", `{"path":"IN/sub/f"}`)
	no := false
	c.p.scopeDroppedPaths = &no
	c.p.dropped([]string{c.out})
	if got := c.call("read_dir", `{"path":"OUT"}`); !strings.HasPrefix(got, "error forbidden") {
		t.Error(got)
	}

	c = newClient(t, []string{"IN/*"}, nil)
	c.p.requireLiteralLeadingDot = &no
	c.expect("false", "exists", `{"path":"IN/.hidden"}`)
}

func TestBaseDir(t *testing.T) {
	unix(t)
	c := newClient(t, []string{"$APPDATA/**"}, nil)
	const appData = `"options":{"baseDir":14}`
	c.expect("false", "exists", `{"path":"x/y",`+appData+`}`)
	c.expect("null", "mkdir", `{"path":"x/y","options":{"baseDir":14,"recursive":true}}`)
	c.expect("true", "exists", `{"path":"x/y",`+appData+`}`)
	if got := c.call("exists", `{"path":"x","options":{"baseDir":99}}`); !strings.HasPrefix(got, "error invalid args `options` for command `exists`: invalid value: 99, expected one of: 1, 2, 3") {
		t.Error(got)
	}
}

func TestConfig(t *testing.T) {
	for in, want := range map[string]string{
		`null`: "", `{}`: "", `{"requireLiteralLeadingDot":false,"scopeDroppedPaths":false}`: "", `{"scopeDroppedPaths":null}`: "",
		`{"x":1}`:                 "unknown field `x`, expected `requireLiteralLeadingDot` or `scopeDroppedPaths`",
		`{"scopeDroppedPaths":1}`: "invalid type: integer `1`, expected a boolean",
	} {
		var c config
		got := ""
		if err := c.read(json.RawMessage(in)); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	if p := Init(); p.Name != "fs" || p.GlobalAPI == "" {
		t.Error(p.Name)
	}
}

func TestWithoutWatchFeature(t *testing.T) {
	p := InitWithOptions(false, false)
	invoke := ipc.Invoke{Message: ipc.NewInvokeMessage(page{}, "watch", ipc.InvokeBody{}, nil)}
	if p.ExtendAPI(invoke) {
		t.Fatal("watch registered without the Cargo feature")
	}
}

func TestWatch(t *testing.T) {
	c := newClient(t, []string{all}, nil)
	events := make(chan string, 100)
	delay := uint64(20)
	for name, delay := range map[string]*uint64{"plain": nil, "debounced": &delay, "batched": &delay} {
		w := &watcher{debounce08: name == "batched", onEvent: ipc.NewChannel(func(b ipc.InvokeResponseBody) error { events <- string(b.JSON); return nil })}
		if err := w.start([]string{c.dir}, watchOptions{recursive: true, delayMs: delay}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(c.dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case e := <-events:
				if !strings.Contains(e, `{"type":{"create":{"kind":`) {
					continue
				}
			case <-time.After(10 * time.Second):
				t.Fatal("no event")
			}
			break
		}
		w.Close()
	}
	args := func(path, options string) string {
		return `{"paths":["` + path + `"],"options":` + options + `,"onEvent":"__CHANNEL__:1"}`
	}
	c.expect("error forbidden path: OUT", "watch", args("OUT", "{}"))
	c.expect("error invalid args `options` for command `watch`: invalid type: null, expected a boolean", "watch", args("IN", `{"recursive":null}`))
	c.expect("error invalid args `options` for command `watch`: invalid type: integer `1`, expected struct WatchOptions", "watch", args("IN", `1`))
	c.expect("error invalid args `onEvent` for command `watch`: command watch missing required key onEvent", "watch", `{"paths":[],"options":{}}`)
}
