// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Outside-package compile and runtime contract test proving platform packages
// can implement every muda interface and use all exported constructors and
// helpers without package-internal access.
package muda_test

import (
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
)

type extIcon struct{ closed bool }

func (i *extIcon) String() string { return "ext-icon" }
func (i *extIcon) Close()         { i.closed = true }

type extIconBackend struct{}

func (extIconBackend) IconFromRGBA(rgba []byte, w, h uint32) (muda.PlatformIcon, muda.BadIcon) {
	if _, err := muda.NewRgbaIconFromRGBA(rgba, w, h); err != nil {
		return nil, err
	}
	return &extIcon{}, nil
}

type extMenu struct{ closed bool }

func (m *extMenu) Attach(muda.MenuItemKind, muda.AddOp) error { return nil }
func (m *extMenu) RemoveAt(int, muda.MenuItemKind)            {}
func (m *extMenu) Destroy([]muda.MenuItemKind)                {}
func (m *extMenu) Close()                                     { m.closed = true }

type extMenuItem struct {
	action muda.MenuItemAction
	closed bool
}

func (i *extMenuItem) Text() (string, bool)                  { return "", false }
func (i *extMenuItem) SetText(string, *muda.MenuAccelerator) {}
func (i *extMenuItem) SetStyledText(string, []muda.StyledTextPart, *muda.MenuAccelerator) {
}
func (i *extMenuItem) IsEnabled() (bool, bool)                            { return false, false }
func (i *extMenuItem) SetEnabled(bool)                                    {}
func (i *extMenuItem) SetAccelerator(string, *muda.MenuAccelerator) error { return nil }
func (i *extMenuItem) IsChecked() (bool, bool)                            { return false, false }
func (i *extMenuItem) SetChecked(bool)                                    {}
func (i *extMenuItem) SetIcon(*muda.IconType)                             {}
func (i *extMenuItem) Attach(muda.MenuItemKind, muda.AddOp) error         { return nil }
func (i *extMenuItem) RemoveAt(int, muda.MenuItemKind)                    {}
func (i *extMenuItem) Destroy([]muda.MenuItemKind)                        {}
func (i *extMenuItem) Close()                                             { i.closed = true }

type extBackend struct{}

func (extBackend) NewMenu() muda.PlatformMenu { return &extMenu{} }
func (extBackend) NewMenuItem(a muda.MenuItemAction) muda.PlatformMenuItem {
	return &extMenuItem{action: a}
}
func (extBackend) NewSubmenu(a muda.MenuItemAction) muda.PlatformMenuItem {
	return &extMenuItem{action: a}
}
func (extBackend) AppName() (string, bool)        { return "ExtApp", true }
func (extBackend) DispatchOnMainThread(fn func()) { fn() }

func TestExternalPlatformContract(t *testing.T) {
	b := extBackend{}
	var _ muda.PlatformBackend = b
	var _ muda.IconBackend = extIconBackend{}

	ic, err := muda.IconFromRGBA(extIconBackend{}, []byte{255, 0, 0, 255}, 1, 1)
	if err != nil {
		t.Fatalf("IconFromRGBA: %v", err)
	}
	defer ic.Close()

	item := muda.NewMenuItemBuilder().
		ID(muda.NewMenuId("open")).
		Text("&Open").
		Enabled(true).
		Accelerator(func() *muda.Accelerator {
			a := muda.NewAccelerator(muda.CmdOrCtrlFor(muda.TargetOSMacOS), kt.CodeKeyO)
			return &a
		}()).
		Build(b)
	defer item.Close()

	chk := muda.NewCheckMenuItemBuilder().
		Text("Toggle").
		Checked(true).
		Build(b)
	defer chk.Close()

	ico := muda.NewIconMenuItemBuilder().
		Text("WithIcon").
		Icon(&ic).
		Build(b)
	defer ico.Close()

	sub, buildErr := muda.NewSubmenuBuilder().
		Text("File").
		Item(item).
		Items([]muda.IsMenuItem{chk, ico}).
		Build(b)
	if buildErr != nil {
		t.Fatalf("SubmenuBuilder.Build: %v", buildErr)
	}
	defer sub.Close()

	menu := muda.NewMenu(b)
	defer menu.Close()
	if appendErr := menu.Append(sub); appendErr != nil {
		t.Fatalf("menu.Append: %v", appendErr)
	}
	if _, cmErr := muda.ContextMenuAsMenuUnchecked(menu); cmErr != nil {
		t.Fatalf("ContextMenuAsMenuUnchecked: %v", cmErr)
	}
	if snap := menu.SnapshotHandle().Items(); len(snap) != 1 {
		t.Fatalf("SnapshotHandle.Items len = %d, want 1", len(snap))
	}
}
