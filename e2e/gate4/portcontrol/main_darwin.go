// Command portcontrol does what traycontrol does, step by step, with the translated crates and nothing else of Gouri.
package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	mudamacos "github.com/choism4/gouri/internal/port/muda/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/trayicon"
	traymacos "github.com/choism4/gouri/internal/port/trayicon/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/wkwebview"
)

func init() { runtime.LockOSThread() }

func must[T any](v T, err error) T {
	check(err)
	return v
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

type handle struct{ w *tao.Window }

func (h handle) WindowHandle() (any, error) {
	return wkwebview.AppKitWindowHandle{NSView: wkwebview.ID(h.w.Inner().(*macos.Window).NSView())}, nil
}

func main() {
	loop := must(tao.NewEventLoop(macos.Backend{}))
	menus := must(mudamacos.New())
	bar := must(muda.NewMenu(menus))
	file := must(muda.NewSubmenu(menus, "File", true))
	check(file.Append(muda.NewMenuItem(menus, "Something", true, nil)))
	check(bar.Append(file))
	check(mudamacos.InitForNSApp(bar))
	target := loop.WindowTarget()
	window := must(tao.NewWindowBuilder().WithInnerSize(dpi.LogicalSize{Width: 900, Height: 640}).Build(macos.Backend{}, &target))
	if os.Getenv("WEB") != "0" {
		web := must(wry.NewWebViewBuilder().WithHTML("<input autofocus>").BuildWith(wkwebview.Backend{}, handle{window}))
		defer runtime.KeepAlive(web)
	}
	trayicon.SetTrayIconEventHandler(func(e trayicon.TrayIconEvent) {
		if e.Kind == trayicon.TrayIconEventClick {
			fmt.Println("Click {", e.Button, e.ButtonState)
		} else {
			fmt.Println(e.Kind, "{")
		}
	})
	proxy := loop.CreateProxy()
	go func() {
		ms, err := strconv.Atoi(os.Getenv("AFTER"))
		if err != nil {
			ms = 1500
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		check(proxy.SendEvent("focus"))
		time.Sleep(200 * time.Millisecond)
		check(proxy.SendEvent("make"))
		if os.Getenv("NORECT") != "" {
			return
		}
		for range 6 {
			time.Sleep(100 * time.Millisecond)
			check(proxy.SendEvent("rect"))
		}
	}()
	trays := must(traymacos.New())
	var tray *trayicon.TrayIcon
	loop.Run(func(event tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		*flow = tao.ControlFlowWait{}
		user, ok := event.(tao.EventUser)
		if !ok {
			return
		}
		switch user.Event {
		case "focus":
			window.SetFocus()
		case "make":
			menu := must(muda.NewMenu(menus))
			for _, t := range []string{"Open", "Check", "Quit"} {
				check(menu.Append(muda.NewMenuItem(menus, t, true, nil)))
			}
			tray = must(trayicon.NewTrayIconBuilder().WithTooltip("Gate 4").WithMenu(menu).WithMenuOnLeftClick(true).WithTitle("G4").Build(trays))
		case "rect":
			if r, ok, err := tray.Rect(); ok && err == nil {
				s := window.ScaleFactor()
				fmt.Println("RECT", r.Position.X/s, r.Position.Y/s, float64(r.Size.Width)/s, float64(r.Size.Height)/s)
			}
		}
	})
}
