package trayicon

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
)

type plainPlatformTray struct{}

func (plainPlatformTray) SetNativeIcon(*muda.NativeIconValue) error { return nil }

func (plainPlatformTray) SetIcon(*Icon) error                     { return nil }
func (plainPlatformTray) SetMenu(muda.ContextMenu) error          { return nil }
func (plainPlatformTray) SetTooltip(*string) error                { return nil }
func (plainPlatformTray) SetTitle(*string)                        {}
func (plainPlatformTray) SetVisible(bool) error                   { return nil }
func (plainPlatformTray) SetTempDirPath(*string)                  {}
func (plainPlatformTray) SetIconAsTemplate(bool)                  {}
func (plainPlatformTray) SetIconWithAsTemplate(*Icon, bool) error { return nil }
func (plainPlatformTray) SetShowMenuOnLeftClick(bool)             {}
func (plainPlatformTray) SetShowMenuOnRightClick(bool)            {}
func (plainPlatformTray) ShowMenu()                               {}
func (plainPlatformTray) Rect() (Rect, bool)                      { return Rect{}, false }
func (plainPlatformTray) Close()                                  {}

type appIndicatorPlatformTray struct {
	plainPlatformTray
	ptr uintptr
}

func (a appIndicatorPlatformTray) AppIndicator() uintptr { return a.ptr }

type appIndicatorTestBackend struct {
	tray PlatformTrayIcon
}

func (b appIndicatorTestBackend) IconFromRGBA([]byte, uint32, uint32) (PlatformIcon, BadIcon) {
	return nil, nil
}
func (b appIndicatorTestBackend) NewTrayIcon(TrayIconId, TrayIconAttributes) (PlatformTrayIcon, error) {
	return b.tray, nil
}

func TestTrayIconAppIndicator(t *testing.T) {
	tray, err := NewTrayIconWithID(appIndicatorTestBackend{tray: appIndicatorPlatformTray{ptr: 0xDEAD}}, NewTrayIconId("ai"), TrayIconAttributes{})
	if err != nil {
		t.Fatalf("NewTrayIconWithID: %v", err)
	}
	ptr, ok, err := tray.AppIndicator()
	if err != nil || !ok || ptr != 0xDEAD {
		t.Fatalf("got (%#x, %v, %v), want (0xDEAD, true, nil)", ptr, ok, err)
	}

	// Shared borrows may nest: AppIndicator must succeed under WithPlatform.
	if err := tray.WithPlatform(func(PlatformTrayIcon) {
		p, has, serr := tray.AppIndicator()
		if serr != nil || !has || p != 0xDEAD {
			t.Fatalf("under WithPlatform got (%#x, %v, %v), want (0xDEAD, true, nil)", p, has, serr)
		}
	}); err != nil {
		t.Fatalf("WithPlatform: %v", err)
	}

	if err := tray.WithPlatformMut(func(PlatformTrayIcon) {
		if _, _, berr := tray.AppIndicator(); !errors.Is(berr, ErrBusy) {
			t.Fatalf("expected ErrBusy under mutable borrow, got %v", berr)
		}
	}); err != nil {
		t.Fatalf("WithPlatformMut: %v", err)
	}

	tray.Close()
	if _, _, err := tray.AppIndicator(); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed after Close, got %v", err)
	}

	plain, err := NewTrayIconWithID(appIndicatorTestBackend{tray: plainPlatformTray{}}, NewTrayIconId("plain"), TrayIconAttributes{})
	if err != nil {
		t.Fatalf("NewTrayIconWithID: %v", err)
	}
	defer plain.Close()
	ptr, ok, err = plain.AppIndicator()
	if err != nil || ok || ptr != 0 {
		t.Fatalf("plain backend got (%#x, %v, %v), want (0, false, nil)", ptr, ok, err)
	}
}
