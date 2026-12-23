package image

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/taurierr"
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
	dibW, dibH    []int32
	dibLinesColor uint32
	dibLinesMask  uint32
	dibFailOn     int
	dibCall       int
	dibErr        error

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

func (f *fakeWinIconSys) GetDIBits(_, hbm uintptr, lines uint32, dst []byte, width, height int32) (uint32, error) {
	f.dibCall++
	f.dibW = append(f.dibW, width)
	f.dibH = append(f.dibH, height)
	if height >= 0 {
		panic("expected negative biHeight for top-down DIB")
	}
	if f.dibFailOn > 0 && f.dibCall == f.dibFailOn {
		return 0, f.dibErr
	}
	if hbm == f.info.hbmColor {
		copy(dst, f.colorBits)
		if f.dibLinesColor != 0 {
			return f.dibLinesColor, f.dibErr
		}
		return lines, nil
	}
	copy(dst, f.maskBits)
	if f.dibLinesMask != 0 {
		return f.dibLinesMask, f.dibErr
	}
	return lines, nil
}

func (f *fakeWinIconSys) DeleteDC(hdc uintptr) {
	f.deletedDCs = append(f.deletedDCs, hdc)
	delete(f.openDCs, hdc)
}

func (f *fakeWinIconSys) DeleteObject(obj uintptr) {
	f.deletedObjects = append(f.deletedObjects, obj)
	delete(f.openObjects, obj)
}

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

func TestEncodeResourceNameHasNULTerminator(t *testing.T) {
	got := encodeResourceName("icon")
	want := []uint16{'i', 'c', 'o', 'n', 0}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d] = %d, want %d", i, got[i], want[i])
		}
	}
}

func TestFromIconResourceSuccessNonSquareAndSwap(t *testing.T) {
	f := newFakeWinIconSys()
	// 3x2 BGRA pixels with distinct values so width/height swaps are caught.
	f.colorBits = []byte{
		10, 20, 30, 200, 11, 21, 31, 201, 12, 22, 32, 202,
		13, 23, 33, 203, 14, 24, 34, 204, 15, 25, 35, 205,
	}
	installIconSys(t, f)

	img, err := FromIconResource(IconResourceFromName("app_icon"), 3, 2)
	if err != nil {
		t.Fatalf("FromIconResource: %v", err)
	}
	f.assertNoLeaks(t)
	if !f.loadRes.isName || f.loadRes.name != "app_icon" || f.loadW != 3 || f.loadH != 2 {
		t.Fatalf("unexpected load args: res=%+v size=%dx%d", f.loadRes, f.loadW, f.loadH)
	}
	if len(f.dibW) != 1 || f.dibW[0] != 3 || f.dibH[0] != -2 {
		t.Fatalf("GetDIBits size = %v x %v, want [3] x [-2]", f.dibW, f.dibH)
	}
	if img.Width() != 3 || img.Height() != 2 {
		t.Fatalf("Image dims = %dx%d, want 3x2", img.Width(), img.Height())
	}
	want := []byte{
		30, 20, 10, 200, 31, 21, 11, 201, 32, 22, 12, 202,
		33, 23, 13, 203, 34, 24, 14, 204, 35, 25, 15, 205,
	}
	if !bytes.Equal(img.RGBA(), want) {
		t.Fatalf("RGBA = %v, want %v", img.RGBA(), want)
	}
}

func TestFromIconResourceAlphaMaskRecovery(t *testing.T) {
	f := newFakeWinIconSys()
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

	// Failing mask read must return an error and release all handles.
	f.dibCall = 0
	f.dibFailOn = 2
	f.dibErr = syscall.Errno(87)
	_, err = FromIconResource(IconResourceFromID(tauriutils.WindowsAppIconResourceID), 2, 1)
	if err == nil || !strings.HasPrefix(err.Error(), "Can not load Image from icon resources: ") || !strings.Contains(err.Error(), "(0x80070057)") {
		t.Fatalf("mask read error = %v, want Can not load Image from icon resources: ... (0x80070057)", err)
	}
	f.assertNoLeaks(t)

	// FromAppIconResource passes WINDOWS_APP_ICON_RESOURCE_ID and (size, size).
	f.dibCall = 0
	f.dibFailOn = 0
	f.dibErr = nil
	f.colorBits = []byte{9, 8, 7, 255}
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

func TestFromIconResourceErrorsAndHandleReleases(t *testing.T) {
	t.Run("invalid dimensions and literal HRESULT", func(t *testing.T) {
		f := newFakeWinIconSys()
		installIconSys(t, f)
		for _, tc := range []struct {
			w, h uint32
		}{
			{0, 16},
			{16, 0},
			{math.MaxInt32 + 1, 16},
			{16, math.MaxInt32 + 1},
		} {
			_, err := FromIconResource(IconResourceFromID(1), tc.w, tc.h)
			want := "Can not load Image from icon resources: width and height must be between 1 and i32::MAX (0x80070057)"
			if err == nil || err.Error() != want {
				t.Fatalf("(%d,%d): got %v, want %q", tc.w, tc.h, err, want)
			}
			var te *taurierr.Error
			if !errors.As(err, &te) || te.Kind != taurierr.ErrKindImageFromResource {
				t.Fatalf("expected taurierr.ErrKindImageFromResource, got %T %v", err, err)
			}
		}
		f.assertNoLeaks(t)
	})

	t.Run("module handle failure", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.moduleErr = errors.New("no module")
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 1, 1)
		want := "Can not load Image from icon resources: no module (0x80004005)"
		if err == nil || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
		f.assertNoLeaks(t)
	})

	t.Run("GetIconInfo failure destroys HICON", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.infoErr = syscall.Errno(87)
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 1, 1)
		if err == nil || !strings.HasPrefix(err.Error(), "Can not load Image from icon resources: ") || !strings.Contains(err.Error(), "(0x80070057)") {
			t.Fatalf("got %v, want 0x80070057", err)
		}
		f.assertNoLeaks(t)
	})

	t.Run("monochrome icon destroys HICON and mask with 0x80070032", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.info = winIconInfo{hbmMask: 0x201, hbmColor: 0}
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 1, 1)
		want := "Can not load Image from icon resources: monochrome icons are not supported (0x80070032)"
		if err == nil || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
		var re *ResourceError
		if !errors.As(err, &re) || re.Code != 0x80070032 {
			t.Fatalf("expected HRESULT 0x80070032, got %v", err)
		}
		f.assertNoLeaks(t)
	})

	t.Run("GetDIBits returns errno directly from Call", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.colorBits = []byte{0, 0, 0, 0}
		f.dibFailOn = 1
		sentinel := syscall.Errno(87)
		f.dibErr = sentinel
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 1, 1)
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected errno 87, got %v", err)
		}
		if !strings.HasPrefix(err.Error(), "Can not load Image from icon resources: ") || !strings.Contains(err.Error(), "(0x80070057)") {
			t.Fatalf("got %q, want (0x80070057)", err.Error())
		}
		f.assertNoLeaks(t)
	})

	t.Run("GetDIBits partial scan lines with zero errno falls back to E_FAIL", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.colorBits = make([]byte, 2*2*4)
		f.dibLinesColor = 1
		f.dibErr = syscall.Errno(0)
		installIconSys(t, f)
		_, err := FromIconResource(IconResourceFromID(1), 2, 2)
		want := "Can not load Image from icon resources: GetDIBits copied 1 of 2 scan lines (0x80004005)"
		if err == nil || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
		f.assertNoLeaks(t)
	})

	t.Run("DefaultWindowIconFromAppIconResource distinct metrics and fallback", func(t *testing.T) {
		f := newFakeWinIconSys()
		f.smCX, f.smCY = 2, 3
		f.colorBits = make([]byte, 2*3*4)
		f.maskBits = make([]byte, 2*3*4)
		installIconSys(t, f)
		img, ok := DefaultWindowIconFromAppIconResource()
		if !ok || img.Width() != 2 || img.Height() != 3 {
			t.Fatalf("got ok=%v %dx%d, want true 2x3", ok, img.Width(), img.Height())
		}
		f.assertNoLeaks(t)

		f.smCX, f.smCY = 0, -1
		f.colorBits = make([]byte, 32*32*4)
		f.maskBits = make([]byte, 32*32*4)
		img, ok = DefaultWindowIconFromAppIconResource()
		if !ok || img.Width() != 32 || img.Height() != 32 {
			t.Fatalf("fallback got ok=%v %dx%d, want true 32x32", ok, img.Width(), img.Height())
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
	// Non-square 2x1 image catches width/height swaps.
	pixels := []byte{1, 2, 3, 255, 4, 5, 6, 255}
	img := New(pixels, 2, 1)

	mb := &fakeMudaIconBackend{}
	mi, err := ToMudaIcon(mb, img)
	if err != nil {
		t.Fatalf("ToMudaIcon: %v", err)
	}
	mi.Close()
	if mb.gotW != 2 || mb.gotH != 1 || !bytes.Equal(mb.gotRGBA, pixels) {
		t.Fatalf("muda backend got %dx%d %v", mb.gotW, mb.gotH, mb.gotRGBA)
	}

	tb := &fakeTrayIconBackend{}
	ti, err := ToTrayIcon(tb, img)
	if err != nil {
		t.Fatalf("ToTrayIcon: %v", err)
	}
	ti.Close()
	if tb.gotW != 2 || tb.gotH != 1 || !bytes.Equal(tb.gotRGBA, pixels) {
		t.Fatalf("tray backend got %dx%d %v", tb.gotW, tb.gotH, tb.gotRGBA)
	}

	// Size mismatch text.
	bad := New([]byte{1, 2, 3}, 1, 1)
	wantSizeErr := "invalid icon: RGBA buffer has 3 bytes but a 1x1 image needs 4"
	if _, err := ToMudaIcon(mb, bad); err == nil || err.Error() != wantSizeErr {
		t.Fatalf("ToMudaIcon size error = %v, want %q", err, wantSizeErr)
	}
	if _, err := ToTrayIcon(tb, bad); err == nil || err.Error() != wantSizeErr {
		t.Fatalf("ToTrayIcon size error = %v, want %q", err, wantSizeErr)
	}

	// Backend rejection error must propagate.
	mb.err = muda.BadIconOsError{Err: muda.OsError{Message: "muda refused"}}
	if _, err := ToMudaIcon(mb, img); err == nil || !strings.Contains(err.Error(), "muda refused") {
		t.Fatalf("ToMudaIcon backend error = %v", err)
	}
	tb.err = trayicon.BadIconOsError{Err: trayicon.OsError{Message: "tray refused"}}
	if _, err := ToTrayIcon(tb, img); err == nil || !strings.Contains(err.Error(), "tray refused") {
		t.Fatalf("ToTrayIcon backend error = %v", err)
	}
}
