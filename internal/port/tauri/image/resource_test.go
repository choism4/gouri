package image

import (
	"bytes"
	"errors"
	"math"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/trayicon"
)

type fakeWinIconSys struct {
	smCX, smCY    int32
	module        uintptr
	moduleErr     error
	loadRes       IconResource
	loadW, loadH  int32
	loadFlags     uint32
	loadHandle    uintptr
	loadErr       error
	info          winIconInfo
	infoErr       error
	nextDC        uintptr
	colorBits     []byte
	maskBits      []byte
	dibLinesColor uint32
	dibLinesMask  uint32
	dibFailOn     int
	dibCall       int
	lastErr       error

	destroyedIcons []uintptr
	deletedObjects []uintptr
	deletedDCs     []uintptr
	openIcons      map[uintptr]bool
	openObjects    map[uintptr]bool
	openDCs        map[uintptr]bool
}

func newFakeWinIconSys() *fakeWinIconSys {
	return &fakeWinIconSys{
		smCX:        32,
		smCY:        32,
		module:      0x400000,
		loadHandle:  0x101,
		info:        winIconInfo{hbmMask: 0x201, hbmColor: 0x202},
		nextDC:      0x301,
		openIcons:   map[uintptr]bool{},
		openObjects: map[uintptr]bool{},
		openDCs:     map[uintptr]bool{},
	}
}

func (f *fakeWinIconSys) GetSystemMetrics(index int32) int32 {
	if index == winSMCXIcon {
		return f.smCX
	}
	return f.smCY
}

func (f *fakeWinIconSys) GetModuleHandle() (uintptr, error) {
	return f.module, f.moduleErr
}

func (f *fakeWinIconSys) LoadImageIcon(_ uintptr, resource IconResource, width, height int32, flags uint32) (uintptr, error) {
	f.loadRes = resource
	f.loadW = width
	f.loadH = height
	f.loadFlags = flags
	if f.loadErr != nil {
		return 0, f.loadErr
	}
	f.openIcons[f.loadHandle] = true
	return f.loadHandle, nil
}

func (f *fakeWinIconSys) DestroyIcon(hicon uintptr) {
	f.destroyedIcons = append(f.destroyedIcons, hicon)
	delete(f.openIcons, hicon)
}

func (f *fakeWinIconSys) GetIconInfo(uintptr) (winIconInfo, error) {
	if f.infoErr != nil {
		return winIconInfo{}, f.infoErr
	}
	if f.info.hbmMask != 0 {
		f.openObjects[f.info.hbmMask] = true
	}
	if f.info.hbmColor != 0 {
		f.openObjects[f.info.hbmColor] = true
	}
	return f.info, nil
}

func (f *fakeWinIconSys) CreateCompatibleDC() uintptr {
	dc := f.nextDC
	f.nextDC++
	f.openDCs[dc] = true
	return dc
}

func (f *fakeWinIconSys) GetDIBits(_, hbm uintptr, lines uint32, dst []byte, _, height int32) uint32 {
	f.dibCall++
	if height >= 0 {
		panic("expected negative biHeight for top-down DIB")
	}
	if f.dibFailOn > 0 && f.dibCall == f.dibFailOn {
		return 0
	}
	if hbm == f.info.hbmColor {
		copy(dst, f.colorBits)
		if f.dibLinesColor != 0 {
			return f.dibLinesColor
		}
		return lines
	}
	copy(dst, f.maskBits)
	if f.dibLinesMask != 0 {
		return f.dibLinesMask
	}
	return lines
}

func (f *fakeWinIconSys) DeleteDC(hdc uintptr) {
	// Simulate DeleteDC clearing thread last error; readBGRA must capture it first.
	f.lastErr = nil
	f.deletedDCs = append(f.deletedDCs, hdc)
	delete(f.openDCs, hdc)
}

func (f *fakeWinIconSys) DeleteObject(obj uintptr) {
	f.deletedObjects = append(f.deletedObjects, obj)
	delete(f.openObjects, obj)
}

func (f *fakeWinIconSys) LastError() error { return f.lastErr }

func (f *fakeWinIconSys) assertNoLeaks(t *testing.T) {
	t.Helper()
	if len(f.openIcons) != 0 || len(f.openObjects) != 0 || len(f.openDCs) != 0 {
		t.Fatalf("handle leak: icons=%v objects=%v dcs=%v", f.openIcons, f.openObjects, f.openDCs)
	}
}

func installIconSys(t *testing.T, f *fakeWinIconSys) {
	t.Helper()
	prev := iconSys
	iconSys = f
	t.Cleanup(func() { iconSys = prev })
}

func TestFromIconResourceSuccessAndSwap(t *testing.T) {
	f := newFakeWinIconSys()
	// 1x1 BGRA pixel: B=10, G=20, R=30, A=200 -> RGBA: 30, 20, 10, 200.
	f.colorBits = []byte{10, 20, 30, 200}
	installIconSys(t, f)

	img, err := FromIconResource(IconResourceFromName("app_icon"), 1, 1)
	if err != nil {
		t.Fatalf("FromIconResource: %v", err)
	}
	f.assertNoLeaks(t)
	if !f.loadRes.isName || f.loadRes.name != "app_icon" || f.loadW != 1 || f.loadH != 1 {
		t.Fatalf("unexpected load args: res=%+v size=%dx%d", f.loadRes, f.loadW, f.loadH)
	}
	want := []byte{30, 20, 10, 200}
	if !bytes.Equal(img.RGBA(), want) {
		t.Fatalf("RGBA = %v, want %v", img.RGBA(), want)
	}
}

func TestFromIconResourceAlphaMaskRecovery(t *testing.T) {
	f := newFakeWinIconSys()
	// 2x1 BGRA with all-zero alpha: opaque pixel (mask=0), transparent pixel (mask=255).
	f.colorBits = []byte{1, 2, 3, 0, 4, 5, 6, 0}
	f.maskBits = []byte{0, 0, 0, 0, 255, 255, 255, 0}
	installIconSys(t, f)

	img, err := FromIconResource(IconResourceFromID(tauriutils.WindowsAppIconResourceID), 2, 1)
	if err != nil {
		t.Fatalf("FromIconResource: %v", err)
	}
	f.assertNoLeaks(t)
	if f.loadRes.isName || f.loadRes.id != tauriutils.WindowsAppIconResourceID {
		t.Fatalf("unexpected resource: %+v", f.loadRes)
	}
	want := []byte{3, 2, 1, 0xFF, 6, 5, 4, 0}
	if !bytes.Equal(img.RGBA(), want) {
		t.Fatalf("RGBA = %v, want %v", img.RGBA(), want)
	}

	// FromAppIconResource passes WINDOWS_APP_ICON_RESOURCE_ID and (size, size).
	f.colorBits = []byte{9, 8, 7, 255}
	f.dibCall = 0
	appImg, err := FromAppIconResource(1)
	if err != nil {
		t.Fatalf("FromAppIconResource: %v", err)
	}
	f.assertNoLeaks(t)
	if f.loadRes.isName || f.loadRes.id != tauriutils.WindowsAppIconResourceID || f.loadW != 1 || f.loadH != 1 {
		t.Fatalf("unexpected FromAppIconResource load args: res=%+v %dx%d", f.loadRes, f.loadW, f.loadH)
	}
	if !bytes.Equal(appImg.RGBA(), []byte{7, 8, 9, 255}) {
		t.Fatalf("FromAppIconResource RGBA = %v, want [7 8 9 255]", appImg.RGBA())
	}
}

func TestFromIconResourceReleasesHandlesOnEveryError(t *testing.T) {
	t.Run("invalid dimensions", func(t *testing.T) {
		f := newFakeWinIconSys()
		installIconSys(t, f)
		if _, err := FromIconResource(IconResourceFromID(1), 0, 16); err == nil {
			t.Fatal("expected error for width 0")
		}
		if _, err := FromIconResource(IconResourceFromID(1), math.MaxInt32+1, 16); err == nil {
			t.Fatal("expected error for width > i32::MAX")
		}
		f.assertNoLeaks(t)
	})

	t.Run("module handle failure", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.moduleErr = errors.New("no module")
		installIconSys(t, f)
		if _, err := FromIconResource(IconResourceFromID(1), 1, 1); err == nil {
			t.Fatal("expected error")
		}
		f.assertNoLeaks(t)
	})

	t.Run("GetIconInfo failure destroys HICON", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.infoErr = errors.New("bad icon")
		installIconSys(t, f)
		if _, err := FromIconResource(IconResourceFromID(1), 1, 1); err == nil {
			t.Fatal("expected error")
		}
		f.assertNoLeaks(t)
	})

	t.Run("monochrome icon destroys HICON and mask", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.info = winIconInfo{hbmMask: 0x201, hbmColor: 0}
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 1, 1)
		var re ResourceError
		if !errors.As(err, &re) || re.Code != hresultFromWin32(winErrNotSupported) {
			t.Fatalf("expected ERROR_NOT_SUPPORTED ResourceError, got %v", err)
		}
		f.assertNoLeaks(t)
	})

	t.Run("GetDIBits failure captures LastError before DeleteDC", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.colorBits = []byte{0, 0, 0, 0}
		f.dibFailOn = 1
		sentinel := syscall.Errno(14)
		f.lastErr = sentinel
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 1, 1)
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected errno 14 captured before DeleteDC, got %v", err)
		}
		f.assertNoLeaks(t)
	})

	t.Run("GetDIBits zero LastError falls back to E_FAIL", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.colorBits = []byte{0, 0, 0, 0}
		f.dibFailOn = 1
		f.lastErr = syscall.Errno(0)
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 1, 1)
		var re ResourceError
		if !errors.As(err, &re) || re.Code != winEFail {
			t.Fatalf("expected E_FAIL fallback, got %v", err)
		}
		f.assertNoLeaks(t)
	})

	t.Run("DefaultWindowIconFromAppIconResource metric fallback and error", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.smCX, f.smCY = 0, -1
		f.colorBits = make([]byte, 32*32*4)
		f.maskBits = make([]byte, 32*32*4)
		installIconSys(t, f)
		img, ok := DefaultWindowIconFromAppIconResource()
		if !ok || img.Width() != 32 || img.Height() != 32 {
			t.Fatalf("got ok=%v %dx%d, want true 32x32", ok, img.Width(), img.Height())
		}
		f.assertNoLeaks(t)

		f.loadErr = errors.New("missing")
		if _, ok := DefaultWindowIconFromAppIconResource(); ok {
			t.Fatal("expected false on load error")
		}
		f.assertNoLeaks(t)
	})
}

type fakeMudaIconBackend struct {
	gotW, gotH uint32
	gotRGBA    []byte
	err        muda.BadIcon
}

type fakeMudaIcon struct{}

func (fakeMudaIcon) Close()         {}
func (fakeMudaIcon) String() string { return "fakeMudaIcon" }

func (b *fakeMudaIconBackend) IconFromRGBA(rgba []byte, w, h uint32) (muda.PlatformIcon, muda.BadIcon) {
	if b.err != nil {
		return nil, b.err
	}
	b.gotW, b.gotH = w, h
	b.gotRGBA = append([]byte(nil), rgba...)
	return fakeMudaIcon{}, nil
}

type fakeTrayIconBackend struct {
	gotW, gotH uint32
	gotRGBA    []byte
	err        trayicon.BadIcon
}

type fakeTrayIcon struct{}

func (fakeTrayIcon) Close()         {}
func (fakeTrayIcon) String() string { return "fakeTrayIcon" }

func (b *fakeTrayIconBackend) IconFromRGBA(rgba []byte, w, h uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	if b.err != nil {
		return nil, b.err
	}
	b.gotW, b.gotH = w, h
	b.gotRGBA = append([]byte(nil), rgba...)
	return fakeTrayIcon{}, nil
}

func TestImageToMudaAndTrayIcon(t *testing.T) {
	img := New([]byte{1, 2, 3, 255}, 1, 1)

	mb := &fakeMudaIconBackend{}
	mi, err := ToMudaIcon(mb, img)
	if err != nil {
		t.Fatalf("ToMudaIcon: %v", err)
	}
	mi.Close()
	if mb.gotW != 1 || mb.gotH != 1 || !bytes.Equal(mb.gotRGBA, []byte{1, 2, 3, 255}) {
		t.Fatalf("muda backend got %dx%d %v", mb.gotW, mb.gotH, mb.gotRGBA)
	}

	tb := &fakeTrayIconBackend{}
	ti, err := ToTrayIcon(tb, img)
	if err != nil {
		t.Fatalf("ToTrayIcon: %v", err)
	}
	ti.Close()
	if tb.gotW != 1 || tb.gotH != 1 || !bytes.Equal(tb.gotRGBA, []byte{1, 2, 3, 255}) {
		t.Fatalf("tray backend got %dx%d %v", tb.gotW, tb.gotH, tb.gotRGBA)
	}

	bad := New([]byte{1, 2, 3}, 1, 1)
	if _, err := ToMudaIcon(mb, bad); err == nil {
		t.Fatal("expected size error for ToMudaIcon")
	}
	if _, err := ToTrayIcon(tb, bad); err == nil {
		t.Fatal("expected size error for ToTrayIcon")
	}
}
