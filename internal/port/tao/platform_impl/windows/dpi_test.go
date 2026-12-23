// Tests written for the Go translation; upstream has no unit tests for dpi.rs.

package windows

import (
	"errors"
	"sync"
	"testing"
)

type dpiFake struct {
	fakeUser32
	ctxV2Supported bool
	ctxV2OK        bool
	awareSupported bool
	dpiAwareSup    bool
	nonClientSup   bool
	hasMonDPI      bool
	monDPISup      bool
	monDPIOK       bool
	monDPIVal      uint32
	winDPISup      bool
	winDPIVal      uint32
	isAware        bool
	dc             HDC
	deviceCapsDPI  int32
	monForWin      MonitorHandle
}

func installDPIFake(t *testing.T) *dpiFake {
	t.Helper()
	f := &dpiFake{monForWin: leftMonitor, dc: 0xDC1, deviceCapsDPI: 144}
	old := sys
	sys = f
	dpiAwarenessOnce = sync.Once{}
	t.Cleanup(func() {
		sys = old
		dpiAwarenessOnce = sync.Once{}
	})
	return f
}

func (f *dpiFake) SetProcessDpiAwarenessContext(ctx uintptr) (bool, bool) {
	f.log("SetCtx(%d)", int(ctx))
	if !f.ctxV2Supported {
		return false, false
	}
	if ctx == DPI_AWARENESS_CONTEXT_PER_MONITOR_V2 {
		return f.ctxV2OK, true
	}
	return true, true
}
func (f *dpiFake) SetProcessDpiAwareness(v int32) (int32, bool) {
	f.log("SetAwareness(%d)", v)
	if !f.awareSupported {
		return 0, false
	}
	return 0, true
}
func (f *dpiFake) SetProcessDPIAware() (bool, bool) {
	f.log("SetDPIAware")
	return f.dpiAwareSup, f.dpiAwareSup
}
func (f *dpiFake) EnableNonClientDpiScaling(h HWND) (bool, bool) {
	f.log("EnableNonClient(%#x)", h)
	return f.nonClientSup, f.nonClientSup
}
func (f *dpiFake) HasGetDpiForMonitor() bool { return f.hasMonDPI }
func (f *dpiFake) GetDpiForMonitor(m MonitorHandle, dt int32) (uint32, uint32, bool, bool) {
	f.log("GetDpiForMonitor(%d,%d)", m, dt)
	return f.monDPIVal, f.monDPIVal, f.monDPIOK, f.monDPISup
}
func (f *dpiFake) GetDpiForWindow(h HWND) (uint32, bool) {
	f.log("GetDpiForWindow(%#x)", h)
	return f.winDPIVal, f.winDPISup
}
func (f *dpiFake) MonitorFromWindow(h HWND, flags uint32) MonitorHandle {
	f.log("MonitorFromWindow(%#x,%d)", h, flags)
	return f.monForWin
}
func (f *dpiFake) IsProcessDPIAware() bool {
	f.log("IsProcessDPIAware")
	return f.isAware
}
func (f *dpiFake) GetDC(h HWND) HDC {
	f.log("GetDC(%#x)", h)
	return f.dc
}
func (f *dpiFake) GetDeviceCaps(hdc HDC, idx int32) int32 {
	f.log("GetDeviceCaps(%#x,%d)", hdc, idx)
	return f.deviceCapsDPI
}
func (f *dpiFake) ReleaseDC(h HWND, hdc HDC) int32 {
	f.log("ReleaseDC(%#x,%#x)", h, hdc)
	return 1
}

func TestBecomeDpiAware(t *testing.T) {
	t.Run("V2 succeeds and runs only once", func(t *testing.T) {
		f := installDPIFake(t)
		f.ctxV2Supported, f.ctxV2OK = true, true
		BecomeDpiAware()
		BecomeDpiAware()
		wantCalls(t, "V2 once", f.take(), "SetCtx(-4)")
	})
	t.Run("V2 fails falls back to V1", func(t *testing.T) {
		f := installDPIFake(t)
		f.ctxV2Supported, f.ctxV2OK = true, false
		BecomeDpiAware()
		wantCalls(t, "V2->V1", f.take(), "SetCtx(-4)", "SetCtx(-3)")
	})
	t.Run("Win8.1 SetProcessDpiAwareness", func(t *testing.T) {
		f := installDPIFake(t)
		f.awareSupported = true
		BecomeDpiAware()
		wantCalls(t, "Win8.1", f.take(), "SetCtx(-4)", "SetAwareness(2)")
	})
	t.Run("Vista SetProcessDPIAware", func(t *testing.T) {
		f := installDPIFake(t)
		f.dpiAwareSup = true
		BecomeDpiAware()
		wantCalls(t, "Vista", f.take(), "SetCtx(-4)", "SetAwareness(2)", "SetDPIAware")
	})
	t.Run("none available", func(t *testing.T) {
		f := installDPIFake(t)
		BecomeDpiAware()
		wantCalls(t, "none", f.take(), "SetCtx(-4)", "SetAwareness(2)", "SetDPIAware")
	})
}

func TestEnableNonClientDpiScalingAndGetMonitorDPI(t *testing.T) {
	f := installDPIFake(t)
	f.nonClientSup = true
	EnableNonClientDpiScaling(testWindow)
	wantCalls(t, "enable non client", f.take(), "EnableNonClient(0x100)")

	f.monDPISup, f.monDPIOK, f.monDPIVal = true, true, 144
	dpi, ok := GetMonitorDPI(leftMonitor)
	if !ok || dpi != 144 {
		t.Fatalf("GetMonitorDPI = (%d, %v), want (144, true)", dpi, ok)
	}
	f.monDPIOK = false
	if _, ok := GetMonitorDPI(leftMonitor); ok {
		t.Fatal("expected ok=false when GetDpiForMonitor fails")
	}
	f.monDPISup = false
	if _, ok := GetMonitorDPI(leftMonitor); ok {
		t.Fatal("expected ok=false when GetDpiForMonitor unsupported")
	}
}

func TestHwndDPI(t *testing.T) {
	t.Run("GetDpiForWindow valid", func(t *testing.T) {
		f := installDPIFake(t)
		f.winDPISup, f.winDPIVal = true, 120
		got, err := HwndDPI(testWindow)
		if err != nil || got != 120 {
			t.Fatalf("got (%d,%v), want (120,nil)", got, err)
		}
		wantCalls(t, "win dpi", f.take(), "GetDpiForWindow(0x100)")
	})
	t.Run("GetDpiForWindow zero defaults to 96", func(t *testing.T) {
		f := installDPIFake(t)
		f.winDPISup, f.winDPIVal = true, 0
		got, err := HwndDPI(testWindow)
		if err != nil || got != 96 {
			t.Fatalf("got (%d,%v), want (96,nil)", got, err)
		}
	})
	t.Run("fallback GetDpiForMonitor order", func(t *testing.T) {
		f := installDPIFake(t)
		f.hasMonDPI, f.monDPISup, f.monDPIOK, f.monDPIVal = true, true, true, 168
		got, err := HwndDPI(testWindow)
		if err != nil || got != 168 {
			t.Fatalf("got (%d,%v), want (168,nil)", got, err)
		}
		wantCalls(t, "mon fallback order", f.take(),
			"GetDpiForWindow(0x100)",
			"MonitorFromWindow(0x100,2)",
			"GetDpiForMonitor(1,0)",
		)
	})
	t.Run("fallback GetDpiForMonitor invalid monitor", func(t *testing.T) {
		f := installDPIFake(t)
		f.hasMonDPI, f.monForWin = true, 0
		got, err := HwndDPI(testWindow)
		if err != nil || got != 96 {
			t.Fatalf("got (%d,%v), want (96,nil)", got, err)
		}
		wantCalls(t, "invalid mon", f.take(), "GetDpiForWindow(0x100)", "MonitorFromWindow(0x100,2)")
	})
	t.Run("fallback GetDpiForMonitor fails", func(t *testing.T) {
		f := installDPIFake(t)
		f.hasMonDPI, f.monDPISup, f.monDPIOK = true, true, false
		got, err := HwndDPI(testWindow)
		if err != nil || got != 96 {
			t.Fatalf("got (%d,%v), want (96,nil)", got, err)
		}
	})
	t.Run("fallback Vista aware GetDC", func(t *testing.T) {
		f := installDPIFake(t)
		f.isAware, f.dc, f.deviceCapsDPI = true, 0xDC2, 192
		got, err := HwndDPI(testWindow)
		if err != nil || got != 192 {
			t.Fatalf("got (%d,%v), want (192,nil)", got, err)
		}
		wantCalls(t, "GetDC order", f.take(),
			"GetDpiForWindow(0x100)",
			"IsProcessDPIAware",
			"GetDC(0x100)",
			"GetDeviceCaps(0xdc2,88)",
			"ReleaseDC(0x100,0xdc2)",
		)
	})
	t.Run("fallback Vista aware GetDC null returns error", func(t *testing.T) {
		f := installDPIFake(t)
		f.isAware, f.dc = true, 0
		_, err := HwndDPI(testWindow)
		if !errors.Is(err, ErrGetDCFailed) {
			t.Fatalf("err = %v, want ErrGetDCFailed", err)
		}
	})
	t.Run("fallback Vista unaware returns 96", func(t *testing.T) {
		f := installDPIFake(t)
		f.isAware = false
		got, err := HwndDPI(testWindow)
		if err != nil || got != 96 {
			t.Fatalf("got (%d,%v), want (96,nil)", got, err)
		}
		wantCalls(t, "unaware", f.take(), "GetDpiForWindow(0x100)", "IsProcessDPIAware")
	})
}
