// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package app_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/app"
)

type fakeWin struct {
	focused bool
	log     *[]string
}

func (w *fakeWin) IsFocused() bool { return w.focused }
func (w *fakeWin) SetFocus() error {
	*w.log = append(*w.log, "SetFocus")
	return nil
}

type fakeHost struct {
	osName   string
	log      []string
	windows  []app.FocusedWindow
	iconID   app.ResourceID
	bundle   app.BundleType
	exitCode int32
	theme    *app.Theme
}

func (h *fakeHost) OS() string { return h.osName }
func (h *fakeHost) PackageInfo() app.PackageInfo {
	return app.PackageInfo{Name: "demo", Version: "1.2.3"}
}
func (h *fakeHost) Config() app.AppPluginConfig {
	return app.AppPluginConfig{Identifier: "com.example.demo"}
}
func (h *fakeHost) TauriVersion() string          { return "2.12.7" }
func (h *fakeHost) BundleType() *app.BundleType   { return &h.bundle }
func (h *fakeHost) SupportsMultipleWindows() bool { return true }
func (h *fakeHost) Show() error                   { h.log = append(h.log, "Show"); return nil }
func (h *fakeHost) Hide() error                   { h.log = append(h.log, "Hide"); return nil }
func (h *fakeHost) Exit(code int32)               { h.exitCode = code; h.log = append(h.log, "Exit") }
func (h *fakeHost) FetchDataStoreIdentifiers() ([]app.UUID16, error) {
	return []app.UUID16{{1, 2, 3}}, nil
}
func (h *fakeHost) RemoveDataStore(app.UUID16) error {
	h.log = append(h.log, "RemoveDataStore")
	return nil
}
func (h *fakeHost) DefaultWindowIconID() *app.ResourceID { return &h.iconID }
func (h *fakeHost) SetTheme(th *app.Theme)               { h.theme = th }
func (h *fakeHost) SetDockVisibility(bool) error {
	h.log = append(h.log, "SetDockVisibility")
	return nil
}
func (h *fakeHost) Windows() []app.FocusedWindow { return h.windows }

func TestAppPluginCommandsAndValidation(t *testing.T) {
	if _, err := app.Version(nil); !errors.Is(err, app.ErrMissingHost) {
		t.Fatalf("nil host err = %v", err)
	}
	h := &fakeHost{osName: "darwin", iconID: 7, bundle: app.BundleTypeApp}
	h.windows = []app.FocusedWindow{&fakeWin{focused: false, log: &h.log}, &fakeWin{focused: true, log: &h.log}}

	if v, _ := app.Version(h); v != "1.2.3" {
		t.Fatal(v)
	}
	if n, _ := app.Name(h); n != "demo" {
		t.Fatal(n)
	}
	if tv, _ := app.TauriVersion(h); tv != "2.12.7" {
		t.Fatal(tv)
	}
	if id, _ := app.Identifier(h); id != "com.example.demo" {
		t.Fatal(id)
	}
	_ = app.AppShow(h)
	_ = app.AppHide(h)
	_ = app.Exit(h, 5)
	if h.exitCode != 5 {
		t.Fatal(h.exitCode)
	}
	if ids, _ := app.FetchDataStoreIdentifiers(h); len(ids) != 1 || ids[0].String() != "01020300000000000000000000000000" {
		t.Fatal(ids)
	}
	if err := app.RemoveDataStore(h, make([]byte, 15)); err == nil {
		t.Fatal("expected uuid length error")
	}
	if err := app.RemoveDataStore(h, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	if icon, _ := app.DefaultWindowIcon(h); icon == nil || *icon != 7 {
		t.Fatal(icon)
	}
	// Theme parsing matches tauri-utils/src/lib.rs:244-255: nil->nil, dark (any case)->Dark, else->Light.
	if err := app.SetAppTheme(h, nil); err != nil || h.theme != nil {
		t.Fatalf("nil theme got (%v, %v)", h.theme, err)
	}
	for _, tc := range []struct {
		raw  string
		want app.Theme
	}{
		{"dark", app.ThemeDark},
		{"DARK", app.ThemeDark},
		{"Dark", app.ThemeDark},
		{"Light", app.ThemeLight},
		{"light", app.ThemeLight},
		{"auto", app.ThemeLight},
		{"sepia", app.ThemeLight},
	} {
		raw := tc.raw
		if err := app.SetAppTheme(h, &raw); err != nil || h.theme == nil || *h.theme != tc.want {
			t.Fatalf("theme(%q) got (%v, %v) want %v", tc.raw, h.theme, err, tc.want)
		}
	}
	_ = app.SetDockVisibility(h, false)
	if bt, _ := app.BundleTypeCmd(h); bt == nil || *bt != app.BundleTypeApp {
		t.Fatal(bt)
	}
	if ok, _ := app.SupportsMultipleWindows(h); !ok {
		t.Fatal("expected multi-window true")
	}
	wantLog := []string{"Show", "Hide", "Exit", "RemoveDataStore", "SetDockVisibility", "SetFocus"}
	if !reflect.DeepEqual(h.log, wantLog) {
		t.Fatalf("macOS log = %v want %v", h.log, wantLog)
	}

	// Non-macOS skips macOS-only calls.
	hl := &fakeHost{osName: "linux"}
	_ = app.AppShow(hl)
	_ = app.AppHide(hl)
	_ = app.SetDockVisibility(hl, true)
	if ids, _ := app.FetchDataStoreIdentifiers(hl); len(ids) != 0 {
		t.Fatal(ids)
	}
	if err := app.RemoveDataStore(hl, make([]byte, 16)); err != nil || len(hl.log) != 0 {
		t.Fatalf("linux log = %v err = %v", hl.log, err)
	}
	if !app.CheckCommandArgs("version") || app.CheckCommandArgs("unknown") {
		t.Fatal("CheckCommandArgs mismatch")
	}
}
