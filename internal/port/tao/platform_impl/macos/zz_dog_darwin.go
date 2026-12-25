//go:build darwin && !ios

package macos

import (
	"os"
	"runtime"
	"sync/atomic"
	"time"

	o "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

var busySince atomic.Int64

func dogObserve(activity uintptr) {
	now := time.Now().UnixMicro()
	if activity == 64 {
		busySince.Store(now)
		return
	}
	if t := busySince.Swap(0); t != 0 && now-t > 4000 {
		println("BUSY", now/1000, "for us", now-t)
	}
}

func dogEvent(event o.ID) {
	up := get[float64](ID(send(class("NSProcessInfo"), "processInfo")), "systemUptime")
	lag := up - get[float64](ID(event), "timestamp")
	kind := get[uint](ID(event), "type")
	println("EVENT", time.Now().UnixMilli(), "kind", kind, "lag us", int(lag*1e6))
	if kind == 1 || kind == 2 {
		w := o.ID(send(ID(event), "window"))
		if w == 0 {
			println("TREE no window")
			return
		}
		name := objc.GoString(w.Send(objc.Sel("className")))
		app := o.ID(send(class("NSApplication"), "sharedApplication"))
		at := get[struct{ X, Y float64 }](ID(event), "locationInWindow")
		hit := w.Send(objc.Sel("contentView")).Send(objc.Sel("superview"))
		if hit == 0 {
			hit = w.Send(objc.Sel("contentView"))
		}
		hit = o.Send[o.ID](hit, objc.Sel("hitTest:"), at)
		who := "nobody"
		if hit != 0 {
			who = objc.GoString(hit.Send(objc.Sel("className")))
		}
		println("HIT", time.Now().UnixMilli(), "kind", kind, "number", get[int](ID(event), "windowNumber"), "of", get[int](ID(w), "windowNumber"), "active", get[bool](ID(app), "isActive"),
			"at", int(at.X), int(at.Y), "would reach", who, "occluded", get[uint](ID(w), "occlusionState"))
		println("TREE window", name)
		if name == "NSStatusBarWindow" {
			println("TREE", objc.GoString(w.Send(objc.Sel("contentView")).Send(objc.Sel("_subtreeDescription"))))
		}
	}
}

func init() {
	if os.Getenv("DOG") == "" {
		return
	}
	go func() {
		var told int64
		for range time.Tick(5 * time.Millisecond) {
			if t := busySince.Load(); t != 0 && t != told && time.Now().UnixMicro()-t > 25000 {
				told = t
				buf := make([]byte, 1<<16)
				os.Stderr.Write(append([]byte("DOG busy\n"), buf[:runtime.Stack(buf, true)]...))
			}
		}
	}()
}
