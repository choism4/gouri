// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

type namedProfileView struct {
	wry.InnerWebView
	name string
}

func (v namedProfileView) ProfileName() (string, error) { return v.name, nil }

func TestWebView2Profiles(t *testing.T) {
	guitest.Headless(t, "WebView2 directory layout in temporary app folders")
	r := newRuntime(t, newFakeSystem(OSWindows))
	defer r.Close()
	h := r.Handle()
	a, b := t.TempDir(), t.TempDir()
	dirs := []string{b, filepath.Join(a, "missing"), a, b}
	id, other := [16]byte{0x0a, 1, 15: 0xcd}, [16]byte{0x0b}
	name := hex.EncodeToString(id[:])
	mkdir := func(dir, sub string) string {
		t.Helper()
		path := filepath.Join(dir, browserDataDir, sub)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	pa, pb := mkdir(a, profileDirPrefix+name), mkdir(b, profileDirPrefix+name)
	kept := []string{
		mkdir(a, profileDirPrefix+strings.ToUpper(hex.EncodeToString(other[:]))),
		mkdir(a, "Default"), mkdir(b, profileDirPrefix+"other"),
		mkdir(b, profileDirPrefix+"+"+name[1:]), mkdir(b, profileDirPrefix+name+"0"),
	}
	file := filepath.Join(b, browserDataDir, profileDirPrefix+strings.Repeat("f", 32))
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, file)
	retired := mkdir(a, removedProfileDirPrefix+name+"_123")
	list := func(want ...[16]byte) {
		t.Helper()
		var got [][16]byte
		if err := h.FetchProfileIdentifiers(dirs, func(ids [][16]byte) { got = ids }); err != nil || !slices.Equal(got, want) {
			t.Fatalf("profiles = %x (%v), want %x", got, err, want)
		}
	}
	list(id, other)
	active := wry.NewWebView(namedProfileView{name: strings.ToUpper(name)})
	store := windowsStore{windows: map[tauriruntime.WindowID]*windowWrapper{1: {webviews: []*webviewWrapper{{label: "viewer", WebView: active}}}}}
	done := make(chan error, 1)
	store.removeProfile(dirs, id, func(err error) { done <- err })
	if err := <-done; err != (tauriruntime.ProfileInUseError{Label: "viewer"}) || err.Error() != "profile is in use by webview `viewer`" {
		t.Fatalf("active profile = %v", err)
	}
	list(id, other)
	for _, p := range []string{pa, pb, retired} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("changed active data: %v", err)
		}
	}
	for range 2 {
		if err := h.RemoveProfile(dirs, id, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no completion")
		}
		list(other)
	}
	for _, p := range []string{pa, pb, retired} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still present (%v)", p, err)
		}
	}
	for _, p := range kept {
		if _, err := os.Stat(p); err != nil {
			t.Error(err)
		}
	}
}
