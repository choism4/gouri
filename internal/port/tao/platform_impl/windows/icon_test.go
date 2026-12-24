// SPDX-License-Identifier: Apache-2.0 OR MIT
package windows

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

func TestWinIconRecording(t *testing.T) {
	file, err := os.Open("testdata/winicon/pixels.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var freed int
	b := IconBackend{iconAPI{create: func(w, h uint32, mask, pix []byte) (HICON, error) {
		var got [5]byte
		if _, err := fmt.Fscan(file, &got[0], &got[1], &got[2], &got[3], &got[4]); err != nil {
			t.Fatal(err)
		}
		if len(mask) != 2 || mask[0] != got[0] || mask[1] != 0 || !slices.Equal(pix, got[1:]) || w != 1 || h != 1 {
			t.Fatal(mask, pix, got)
		}
		return 7, nil
	}, destroy: func(h HICON) {
		if h != 7 {
			t.Fatal(h)
		}
		freed++
	}}}
	for a := 0; a < 256; a++ {
		data := []byte{1, 2, 3, byte(a)}
		icon, bad := tao.IconFromRGBA(b, data, 1, 1)
		if bad != nil || data[0] != 1 {
			t.Fatal(bad)
		}
		raw := icon.Inner().(WinIcon)
		held := icon.Clone()
		icon.Close()
		if raw.AsRawHandle() != 7 || freed != a {
			t.Fatal("early release")
		}
		held.Close()
		raw.Close()
		if raw.AsRawHandle() != 0 || freed != a+1 {
			t.Fatal("bad release")
		}
	}
	if _, bad := b.IconFromRGBA(nil, 0, 1); bad == nil {
		t.Fatal("zero size")
	}
}
func TestWinIconLoad(t *testing.T) {
	calls := 0
	b := IconBackend{iconAPI{load: func(path *string, id uint16, w, h int32) (HICON, error) {
		calls++
		if calls == 1 && (path == nil || *path != "한.ico" || id != 0 || w != 32 || h != 16) {
			t.Fatal("path")
		}
		if calls == 2 && (path != nil || id != 42 || w != 0 || h != 0) {
			t.Fatal("resource")
		}
		if calls == 3 {
			return 0, errors.New("missing")
		}
		return 8, nil
	}, destroy: func(HICON) {}}}
	p, e := b.IconFromPath("한.ico", &dpi.PhysicalSize{Width: 32, Height: 16})
	if e != nil {
		t.Fatal(e)
	}
	p.Close()
	r, e := b.IconFromResource(42, nil)
	if e != nil {
		t.Fatal(e)
	}
	r.Close()
	if _, e := b.IconFromResource(0, nil); e == nil {
		t.Fatal("missing resource")
	}

	bErr := IconBackend{iconAPI{load: func(*string, uint16, int32, int32) (HICON, error) {
		return 0, syscall.Errno(0)
	}, destroy: func(HICON) {}}}
	if _, e := bErr.IconFromResource(99, nil); !errors.Is(e, ErrInvalidIcon) {
		t.Fatalf("null handle with Errno(0): got %T %v, want ErrInvalidIcon", e, e)
	}
	bOSErr := IconBackend{iconAPI{load: func(*string, uint16, int32, int32) (HICON, error) {
		return 0, syscall.Errno(2)
	}, destroy: func(HICON) {}}}
	var bad tao.BadIconOsError
	if _, e := bOSErr.IconFromPath("missing.ico", nil); !errors.As(e, &bad) || !errors.Is(e, syscall.Errno(2)) {
		t.Fatalf("null handle with Errno(2): got %T %v", e, e)
	}
	if s := (WinIcon{}).String(); s != "HICON(0x0)" {
		t.Fatalf("zero WinIcon.String() = %q, want HICON(0x0)", s)
	}
	live, _ := b.IconFromResource(42, nil)
	if s := live.Inner().(WinIcon).String(); s != "HICON(0x8)" {
		t.Fatalf("live WinIcon.String() = %q, want HICON(0x8)", s)
	}
	live.Close()
	if s := live.Inner().(WinIcon).String(); s != "HICON(0x0)" {
		t.Fatalf("closed WinIcon.String() = %q, want HICON(0x0)", s)
	}
}

type fakeShell struct {
	calls   []string
	during  func()
	initErr error
	tabErr  error
}

func (s *fakeShell) hrInit() error {
	s.calls = append(s.calls, "hrInit")
	if s.during != nil {
		s.during()
	}
	return s.initErr
}
func (s *fakeShell) addTab(h HWND) error {
	s.calls = append(s.calls, fmt.Sprint("addTab=", h))
	if s.during != nil {
		s.during()
	}
	return s.tabErr
}
func (s *fakeShell) deleteTab(h HWND) error {
	s.calls = append(s.calls, fmt.Sprint("deleteTab=", h))
	if s.during != nil {
		s.during()
	}
	return s.tabErr
}
func (s *fakeShell) state(h HWND, v uint32) {
	s.calls = append(s.calls, fmt.Sprint("state=", v))
	if s.during != nil {
		s.during()
	}
}
func (s *fakeShell) value(_ HWND, v, total uint64) {
	s.calls = append(s.calls, fmt.Sprintf("%d/%d", v, total))
}
func (s *fakeShell) overlay(_ HWND, h HICON) {
	s.calls = append(s.calls, fmt.Sprint("overlay=", h))
	if s.during != nil {
		s.during()
	}
}
func (s *fakeShell) release() { s.calls = append(s.calls, "release") }
func TestShellLifetime(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	s := &fakeShell{}
	bar := Taskbar{func() (taskbarList, error) { s.calls = append(s.calls, "open"); return s, nil }}
	n := uint64(101)
	for state, want := range map[tao.ProgressState]string{tao.ProgressStateNone: "state=0", tao.ProgressStateNormal: "state=2", tao.ProgressStatePaused: "state=8", tao.ProgressStateError: "state=4", tao.ProgressStateIndeterminate: "state=1"} {
		s.calls = nil
		if err := bar.SetProgressBar(w, tao.ProgressBarState{State: &state, Progress: &n}); err != nil || !slices.Equal(s.calls, []string{"open", want, "100/100", "release"}) {
			t.Fatal(s.calls, err)
		}
	}
	s.calls = nil
	n = 37
	if err := bar.SetProgressBar(w, tao.ProgressBarState{Progress: &n}); err != nil || !slices.Equal(s.calls, []string{"open", "37/100", "release"}) {
		t.Fatal(s.calls, err)
	}
	raw, icon := f.icon(55)
	s.calls = nil
	s.during = func() {
		icon.Close()
		if raw.closed.Load() != 0 {
			t.Fatal("overlay freed inside call")
		}
	}
	if err := bar.SetOverlayIcon(w, &icon); err != nil || raw.closed.Load() != 1 {
		t.Fatal(err)
	}
	s.during = nil
	if err := bar.SetOverlayIcon(w, nil); err != nil || !slices.Equal(s.calls, []string{"open", "overlay=55", "release", "open", "overlay=0", "release"}) {
		t.Fatal(s.calls, err)
	}
	s.calls = nil
	s.during = func() { w.OnNCDestroy() }
	state := tao.ProgressStateNormal
	if err := bar.SetProgressBar(w, tao.ProgressBarState{State: &state, Progress: &n}); !errors.Is(err, ErrWindowClosed) || !slices.Equal(s.calls, []string{"open", "state=2", "release"}) {
		t.Fatal(s.calls, err)
	}
	if err := bar.SetOverlayIcon(w, nil); !errors.Is(err, ErrWindowClosed) || len(s.calls) != 3 {
		t.Fatal("used stale HWND")
	}
}

func TestSkipTaskbarLifetime(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	s := &fakeShell{}
	var openErr error
	bar := Taskbar{func() (taskbarList, error) {
		s.calls = append(s.calls, "open")
		if openErr != nil {
			return nil, openErr
		}
		return s, nil
	}}

	// skip=true calls open -> hrInit -> deleteTab(hwnd) -> release.
	if err := bar.SetSkipTaskbar(w, true); err != nil {
		t.Fatalf("SetSkipTaskbar(true): %v", err)
	}
	wantTrue := []string{"open", "hrInit", fmt.Sprint("deleteTab=", w.hwnd), "release"}
	if !slices.Equal(s.calls, wantTrue) {
		t.Fatalf("skip=true calls = %v, want %v", s.calls, wantTrue)
	}

	// skip=false calls open -> hrInit -> addTab(hwnd) -> release.
	s.calls = nil
	if err := bar.SetSkipTaskbar(w, false); err != nil {
		t.Fatalf("SetSkipTaskbar(false): %v", err)
	}
	wantFalse := []string{"open", "hrInit", fmt.Sprint("addTab=", w.hwnd), "release"}
	if !slices.Equal(s.calls, wantFalse) {
		t.Fatalf("skip=false calls = %v, want %v", s.calls, wantFalse)
	}

	// Before the taskbar exists: CoCreateInstance error still stores skipTaskbar=true.
	s.calls = nil
	openErr = errors.New("no taskbar yet")
	if err := bar.SetSkipTaskbar(w, true); err == nil || !w.state.skipTaskbar {
		t.Fatalf("openErr: err=%v skipTaskbar=%v", err, w.state.skipTaskbar)
	}
	if !slices.Equal(s.calls, []string{"open"}) {
		t.Fatalf("openErr calls = %v, want [open]", s.calls)
	}
	openErr = nil

	// HrInit error releases COM, returns error, and preserves skipTaskbar=true.
	s.calls = nil
	s.initErr = errors.New("hrInit failed")
	if err := bar.SetSkipTaskbar(w, true); err == nil || !w.state.skipTaskbar {
		t.Fatalf("initErr: err=%v skipTaskbar=%v", err, w.state.skipTaskbar)
	}
	if !slices.Equal(s.calls, []string{"open", "hrInit", "release"}) {
		t.Fatalf("initErr calls = %v, want [open hrInit release]", s.calls)
	}
	s.initErr = nil

	// DeleteTab error releases COM and returns error.
	s.calls = nil
	s.tabErr = errors.New("deleteTab failed")
	if err := bar.SetSkipTaskbar(w, true); err == nil {
		t.Fatal("expected deleteTab error")
	}
	if !slices.Equal(s.calls, wantTrue) {
		t.Fatalf("tabErr calls = %v, want %v", s.calls, wantTrue)
	}
	s.tabErr = nil

	// TaskbarCreated replays DeleteTab(hwnd) when skipTaskbar=true.
	s.calls = nil
	if err := bar.applySkipTaskbar(w, true); err != nil || !slices.Equal(s.calls, wantTrue) {
		t.Fatalf("replay calls=%v err=%v", s.calls, err)
	}

	// Window closed during hrInit skips DeleteTab and still releases COM.
	s.calls = nil
	s.during = func() { w.OnNCDestroy() }
	if err := bar.SetSkipTaskbar(w, true); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("closed during hrInit err=%v, want ErrWindowClosed", err)
	}
	if !slices.Equal(s.calls, []string{"open", "hrInit", "release"}) {
		t.Fatalf("closed during hrInit calls=%v", s.calls)
	}
	if err := bar.SetSkipTaskbar(w, false); !errors.Is(err, ErrWindowClosed) || len(s.calls) != 3 {
		t.Fatalf("closed window touched COM: calls=%v err=%v", s.calls, err)
	}
}

func TestIconClass(t *testing.T) {
	f := installW1Fake(t)
	registerWindowClass("Icons", testProc)
	if f.lastClassName != "Icons" || f.lastClass.HIcon != 0 || f.lastClass.HIconSm != 0 {
		t.Fatal(f.lastClass)
	}
}
