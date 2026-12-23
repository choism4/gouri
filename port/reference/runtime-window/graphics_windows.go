// SPDX-License-Identifier: Apache-2.0 OR MIT
package main

import (
	"bytes"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/win32"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"runtime"
)

func init() { graphicsStep = graphicsWindows }
func graphicsWindows(rec *recorder, typ rt.RuntimeType, handle rt.RuntimeHandle) {
	rec.cut("Windows graphics")
	ok := func(name string, err error) { rec.fact(name, "ok", err) }
	makeIcon := func(r byte) rt.Icon {
		return rt.Icon{RGBA: bytes.Repeat([]byte{r, 10, 32, 255}, 256), Width: 16, Height: 16}
	}
	builder := must(typ.NewWindowBuilder().Title("Paint").InnerSize(220, 160).Transparent(true).BackgroundColor(tauriutils.Color{R: 17, G: 34, B: 51, A: 255}).Icon(makeIcon(1)))
	created := make(chan uintptr, 1)
	window := must(handle.CreateWindow(must(rt.NewPendingWindow(builder, "paint")), func(raw rt.RawWindow) { created <- raw.HWND }))
	h := <-created
	rec.settle(event{})
	send := win32.User32DLL.NewProc("SendMessageW")
	getIcon := func(kind uintptr) uintptr { v, _, _ := send.Call(h, 0x7f, kind, 0); return v }
	first := getIcon(0)
	rec.fact("small", first != 0, nil)
	rec.fact("big", getIcon(1) != 0, nil)
	d := window.Dispatcher
	ok("replace", d.SetIcon(makeIcon(2)))
	overlay := makeIcon(3)
	rec.fact("overlay accepted", d.SetOverlayIcon(&overlay) == nil, nil)
	status := rt.ProgressBarStatusNormal
	value := uint64(125)
	rec.fact("progress accepted", d.SetProgressBar(rt.ProgressBarState{Status: &status, Progress: &value}) == nil, nil)
	ok("resize", d.SetSize(dpi.LogicalSize{Width: 340, Height: 260}))
	rec.settle(event{})
	second := getIcon(0)
	rec.fact("replaced", second != 0 && second != first, nil)
	runtime.LockOSThread()
	dc, _, _ := win32.User32DLL.NewProc("GetDC").Call(h)
	if dc == 0 {
		panic("GetDC failed")
	}
	pixel, _, _ := win32.Gdi32DLL.NewProc("GetPixel").Call(dc, 250, 180)
	win32.User32DLL.NewProc("ReleaseDC").Call(h, dc)
	runtime.UnlockOSThread()
	rec.fact("pixel", uint32(pixel), nil)
	status = rt.ProgressBarStatusNone
	ok("clear progress", d.SetProgressBar(rt.ProgressBarState{Status: &status}))
	ok("clear overlay", d.SetOverlayIcon(nil))
	ok("destroy paint", d.Destroy())
	rec.settle(event{"ExitRequested", nil})
}
