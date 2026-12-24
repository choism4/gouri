package ipc

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestMisspeltPermissions(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)

	const file = "sub/main.json"
	for _, tc := range []struct{ entry, wantErr, wantLog string }{
		{`"permissions":["fs:deny-remvoe"]`, `did you mean \"remove\"`, ""},
		{`"permissions":[{"identifier":"fs:deny-remvoe","deny":[{"path":"$HOME/**"}]}]`, `fs:deny-remvoe`, ""},
		{`"permissions":["sf:deny-remove"]`, `no plugin \"sf\" (did you mean \"fs\"?)`, ""},
		{`"permissions":["window:deny-clse"]`, `did you mean \"close\"`, ""},
		{`"permissions":["core:window:deny-clse"]`, `core:window:deny-clse`, ""},
		{`"permissions":["fs-deny-remove"]`, `<plugin>:deny-<command>`, ""},
		{`"permissions":["fs:dney-remove"]`, `fs:dney-remove`, ""},
		{`"platforms":["windws"],"permissions":["fs:deny-remove"]`, `windws`, ""},
		{`"permissions":["fs:allow-remvoe"]`, "", `fs:allow-remvoe`},
		{`"permissions":["billing:allow-pay"]`, "", `no plugin`},
		// Right names, also those Gouri has besides Tauri's.
		{`"permissions":["fs:deny-remove","fs:deny-write-file","fs:deny-writeFile","window:deny-close","path:deny-home-dir","dialog:deny-ask","clipboard:deny-write-text","deny-own-command","allow-own-command"]`, "", ""},
		{`"platforms":["macOS","windows","linux","android","iOS","MACOS"],"permissions":["core:default"]`, "", ""},
	} {
		log.Reset()
		_, err := ParseTauriCapabilitiesFS(fstest.MapFS{file: {Data: []byte(`{"identifier":"main","windows":["main"],` + tc.entry + `}`)}}, ".")
		want := strings.ReplaceAll(tc.wantErr, `\"`, `"`)
		if (err != nil) != (want != "") || (err != nil && (!strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), file))) {
			t.Errorf("%s: error %v, want %q", tc.entry, err, want)
		}
		if (log.Len() > 0) != (tc.wantLog != "") || !strings.Contains(log.String(), tc.wantLog) || (log.Len() > 0 && !strings.Contains(log.String(), file)) {
			t.Errorf("%s: log %q, want %q", tc.entry, log.String(), tc.wantLog)
		}
	}
}

// unreadable fails to read one file, as a file without read permission does.
type unreadable struct{ fstest.MapFS }

func (u unreadable) ReadFile(name string) ([]byte, error) {
	if name == "closed.json" {
		return nil, fs.ErrPermission
	}
	return u.MapFS.ReadFile(name)
}

// No capability file is left out without a word: it can hold a deny.
func TestCapabilityFilesAreNeverSkipped(t *testing.T) {
	file := &fstest.MapFile{Data: []byte(`{"identifier":"a","windows":["main"],"permissions":["core:default"]}`)}
	if _, err := ParseTauriCapabilitiesFS(unreadable{fstest.MapFS{"a.json": file, "closed.json": file}}, "."); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a file that cannot be read: %v", err)
	}
	dir, elsewhere := t.TempDir(), t.TempDir()
	for _, name := range []string{filepath.Join(dir, "a.json"), filepath.Join(elsewhere, "b.json")} {
		if err := os.WriteFile(name, file.Data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(elsewhere, filepath.Join(dir, "linked")); err != nil {
		t.Skip(err)
	}
	if _, err := ParseTauriCapabilitiesDir(dir); err == nil || !strings.Contains(err.Error(), "linked") {
		t.Errorf("a linked folder: %v", err)
	}
}
