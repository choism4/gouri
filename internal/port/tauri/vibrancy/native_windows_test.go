// SPDX-License-Identifier: Apache-2.0 OR MIT

package vibrancy

import (
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

// TestNativeEffects gives a hidden window an effect and takes it away, the way that Window.SetEffects does.
func TestNativeEffects(t *testing.T) {
	guitest.Require(t)
	const popup = 0x80000000
	class := []uint16{'S', 'T', 'A', 'T', 'I', 'C', 0}
	hwnd, _, err := win32.ProcCreateWindowExW.Call(0, uintptr(unsafe.Pointer(&class[0])), 0, popup, 0, 0, 100, 100, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer win32.User32DLL.NewProc("DestroyWindow").Call(hwnd)
	mica := &tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectMica}}
	for _, step := range []struct {
		effects *tauriutils.WindowEffectsConfig
		want    uint32
	}{{mica, windowvibrancy.DwmSBTMainWindow}, {nil, windowvibrancy.DwmSBTNone}} {
		if err := SetWindowEffects(hwnd, step.effects); err != nil {
			t.Error(err)
		}
		if windowvibrancy.NativeWindows().OSVersion().Build < windowvibrancy.MinBuildBackdropType {
			continue // no system before that tells what it has
		}
		var got uint32
		hr, _, _ := win32.DwmapiDLL.NewProc("DwmGetWindowAttribute").Call(hwnd, uintptr(windowvibrancy.DwmWASystemBackdropType), uintptr(unsafe.Pointer(&got)), 4)
		if hr != 0 || got != step.want {
			t.Errorf("%+v: %#x, backdrop %d, not %d", step.effects, hr, got, step.want)
		}
	}
}
