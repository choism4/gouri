//go:build darwin && !ios

package macos

import (
	"os"
	"runtime"
	"sync/atomic"
	"time"

	o "github.com/ebitengine/purego/objc"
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
	println("EVENT", time.Now().UnixMilli(), "kind", get[uint](ID(event), "type"), "lag us", int(lag*1e6))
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
