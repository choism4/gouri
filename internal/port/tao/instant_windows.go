//go:build windows

package tao

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32DLL                   = syscall.NewLazyDLL("kernel32.dll")
	procQueryPerformanceCounter   = kernel32DLL.NewProc("QueryPerformanceCounter")
	procQueryPerformanceFrequency = kernel32DLL.NewProc("QueryPerformanceFrequency")
)

// performanceFrequency is the number of counts in a second. It never changes and is not
// 0 on any supported Windows.
var performanceFrequency = sync.OnceValue(func() int64 {
	var f int64
	_, _, _ = procQueryPerformanceFrequency.Call(uintptr(unsafe.Pointer(&f)))
	return f
})

func monotonicClock() time.Duration {
	var c int64
	_, _, _ = procQueryPerformanceCounter.Call(uintptr(unsafe.Pointer(&c)))
	return countsToDuration(c, performanceFrequency())
}
