//go:build windows

package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/pkg/runtime/windows/winui"
)

func requireWindowsE2E(t *testing.T) {
	t.Helper()
	if os.Getenv("GOURI_WINDOWS_E2E") != "1" {
		t.Skip("set GOURI_WINDOWS_E2E=1 on an interactive Windows desktop")
	}
}

func testPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestIconBitsFromImageBGRAAndMask(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 17, 2))
	img.Set(0, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	// (1,0) stays fully transparent.
	bgra, mask, w, h := IconBitsFromImage(img)
	if w != 17 || h != 2 || len(bgra) != 17*2*4 {
		t.Fatalf("size = %dx%d, %d color bytes", w, h, len(bgra))
	}
	if bgra[0] != 30 || bgra[1] != 20 || bgra[2] != 10 || bgra[3] != 255 {
		t.Fatalf("pixel 0 = %v, want BGRA 30,20,10,255", bgra[:4])
	}
	// Rows are WORD aligned: 17 px -> 4 bytes per row.
	if len(mask) != 4*2 {
		t.Fatalf("mask length = %d, want 8", len(mask))
	}
	if mask[0]&0x80 != 0 || mask[0]&0x40 == 0 {
		t.Fatalf("mask byte 0 = %08b: opaque pixel must be 0, transparent pixel 1", mask[0])
	}
}

// Regression: the tray "window" was a STATIC control created on whatever goroutine
// handled tray.new. Its window procedure never handled the notify-icon callback
// message and the thread pumped no messages, so clicks never produced events or
// menus. SetIcon was a no-op that reported success.
func TestWindowsTrayRoutesCallbacksAndAppliesIcons(t *testing.T) {
	requireWindowsE2E(t)
	b := defaultBackend().(*windowsBackend)
	icon, err := New(Options{ID: "e2e-tray", Tooltip: "Gouri E2E", Icon: testPNG(t, 32, 32, color.NRGBA{R: 200, A: 255}), Backend: b})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() {
		if err := icon.Remove(); err != nil {
			t.Errorf("Remove: %v", err)
		}
	}()
	events := make(chan Event, 16)
	icon.OnClick(func(ev Event) { events <- ev })

	icon.mu.RLock()
	handle := icon.handle
	icon.mu.RUnlock()
	st, err := b.lookup(handle)
	if err != nil {
		t.Fatal(err)
	}
	post := func(mouseMsg uintptr) {
		if r, _, err := procPostMessageW.Call(b.ui.HWND(), uintptr(wmTrayCallback), uintptr(st.uid), mouseMsg); r == 0 {
			t.Fatalf("PostMessage: %v", err)
		}
	}
	expect := func(want Event) {
		t.Helper()
		select {
		case ev := <-events:
			if ev.Type != want.Type || ev.Button != want.Button || ev.ButtonState != want.ButtonState {
				t.Fatalf("event = %+v, want %+v", ev, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %+v event within 5s", want)
		}
	}
	post(wmLButtonDown)
	expect(Event{Type: EventClick, Button: "Left", ButtonState: "Down"})
	post(wmLButtonDblClk)
	expect(Event{Type: EventDoubleClick, Button: "Left"})

	if err := icon.SetIcon(testPNG(t, 16, 16, color.NRGBA{G: 200, A: 255})); err != nil {
		t.Fatalf("SetIcon(png): %v", err)
	}
	if err := icon.SetIcon([]byte("not an image")); err == nil {
		t.Fatal("SetIcon(garbage) reported success")
	}
	if err := icon.SetTooltip("updated"); err != nil {
		t.Fatalf("SetTooltip: %v", err)
	}
}

// Regression: after Explorer restarts every notify icon is gone; nothing listened for
// the "TaskbarCreated" broadcast, so the tray icon vanished for the rest of the run.
func TestWindowsTrayReaddsIconAfterTaskbarCreated(t *testing.T) {
	requireWindowsE2E(t)
	b := defaultBackend().(*windowsBackend)
	icon, err := New(Options{ID: "e2e-tray-restart", Tooltip: "restart", Backend: b})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = icon.Remove() }()
	icon.mu.RLock()
	handle := icon.handle
	icon.mu.RUnlock()
	st, err := b.lookup(handle)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate Explorer dropping the icon.
	if err := b.ui.Call(func() error {
		nid := b.buildNID(st, 0)
		return shellNotifyIcon(nimDelete, &nid)
	}); err != nil {
		t.Fatalf("NIM_DELETE: %v", err)
	}
	exists := func() bool {
		var ok bool
		_ = b.ui.Call(func() error {
			nid := b.buildNID(st, nifTip)
			ok = shellNotifyIcon(nimModify, &nid) == nil
			return nil
		})
		return ok
	}
	if exists() {
		t.Fatal("icon still present after NIM_DELETE")
	}
	msg, err := winui.RegisterWindowMessage("TaskbarCreated")
	if err != nil {
		t.Fatal(err)
	}
	if r, _, err := procPostMessageW.Call(b.ui.HWND(), uintptr(msg), 0, 0); r == 0 {
		t.Fatalf("PostMessage(TaskbarCreated): %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if exists() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("icon was not re-added after TaskbarCreated")
}

func TestNotifyIconDataSizeMatchesWin64(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(notifyIconDataW{}) != 976 {
		t.Fatalf("sizeof(NOTIFYICONDATAW) = %d, want 976", unsafe.Sizeof(notifyIconDataW{}))
	}
}
