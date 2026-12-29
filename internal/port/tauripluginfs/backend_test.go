package tauripluginfs

import (
	fsfile "github.com/choism4/gouri/internal/port/tauripluginfs/filepath"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBackendFiles(t *testing.T) {
	fs := &FileSystem{}
	name := filepath.Join(t.TempDir(), "메모 #%1.txt")
	local := fsfile.Local(name)
	if f, err := fs.Open(local, NewOpenOptions()); err != errNoAccess || f != nil {
		t.Fatal(f, err)
	}
	if _, err := fs.Open(local, NewOpenOptions().Append(true).Truncate(true)); err != errAppendZero {
		t.Fatal(err)
	}
	write := func(opts *OpenOptions, data string) {
		t.Helper()
		f, err := fs.Open(local, opts)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(data)
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
	opts := NewOpenOptions().Write(true).CreateNew(true).Mode(0600).CustomFlags(0)
	write(opts, "first\n")
	if f, err := fs.Open(local, opts); err == nil || f != nil {
		t.Fatal("replaced a file")
	}
	if info, err := os.Stat(name); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		t.Fatal(info, err)
	}
	write(NewOpenOptions().Append(true), "끝")
	path := filepath.ToSlash(name)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	u := fsfile.Parse((&url.URL{Scheme: "file", Path: path}).String())
	if s, err := fs.ReadToString(u); err != nil || s != "first\n끝" {
		t.Fatal(s, err)
	}
	write(NewOpenOptions().Write(true).Create(true).Truncate(true), "\xff\x00")
	if b, err := fs.Read(local); err != nil || string(b) != "\xff\x00" {
		t.Fatal(b, err)
	}
	if _, err := fs.ReadToString(local); err == nil || err.Error() != "stream did not contain valid UTF-8" {
		t.Fatal(err)
	}
	if _, err := fs.Read(fsfile.Parse("https://example.invalid/file")); err == nil || err.Error() != "cannot use a URL to load files on desktop and iOS" {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if _, err := fs.Read(fsfile.Parse("file://example.invalid/no")); err == nil || err.Error() != "invalid file URL" {
			t.Fatal(err)
		}
	}
}
