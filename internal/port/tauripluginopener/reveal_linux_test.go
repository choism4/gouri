//go:build linux && !android

package tauripluginopener

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/dbus"
	"github.com/choism4/gouri/internal/port/dbus/dbustest"
)

func TestRevealAsksTheFileManager(t *testing.T) {
	dbustest.Session(t)
	var got []string
	manager, err := dbus.Session(func(c dbus.Call) error {
		if c.Path != "/org/freedesktop/FileManager1" || c.Interface != "org.freedesktop.FileManager1" || c.Member != "ShowItems" || c.Signature != "ass" {
			return c.UnknownMethod()
		}
		got = c.Body.Strings()
		return c.Body.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.RequestName("org.freedesktop.FileManager1"); err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var paths, want []string
	for _, name := range []string{"a b#?%.txt", "ü", "!(test)'^\\%"} {
		paths = append(paths, filepath.Join(dir, name))
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a%20b%23%3F%25.txt", "%C3%BC", "!(test)'%5E%5C%25"} {
		want = append(want, "file://"+dir+"/"+name)
	}
	if err := RevealItemsInDir(paths); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%q %v, want %q", got, err, want)
	}
}
