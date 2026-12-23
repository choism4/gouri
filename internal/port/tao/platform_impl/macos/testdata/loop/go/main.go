// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
)

func init() { runtime.LockOSThread() }
func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" || runtime.GOOS != "darwin" {
		panic("macOS Actions only")
	}
	el, err := tao.NewEventLoop(macos.Backend{})
	if err != nil {
		panic(err)
	}
	defer el.Close()
	a := tao.DefaultWindowAttributes()
	a.Visible = false
	w, err := macos.NewWindow(a, macos.DefaultPlatformSpecificWindowBuilderAttributes())
	if err != nil {
		panic(err)
	}
	defer w.Close()
	p := el.CreateProxy()
	stage := 0
	code := el.Platform().(*macos.EventLoop).RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventNewEvents:
			switch c := v.Cause.(type) {
			case tao.StartCauseInit:
				fmt.Println("init")
				*flow = tao.ControlFlowWait{}
			case tao.StartCauseWaitCancelled:
				if stage == 1 && c.RequestedResume == nil {
					fmt.Println("wait-cancelled")
					stage = 2
				}
			case tao.StartCauseResumeTimeReached:
				if stage == 3 {
					fmt.Println("deadline")
					*flow = tao.ControlFlowPoll{}
					w.RequestRedraw()
					stage = 4
				}
			}
		case tao.EventUser:
			if stage != 2 || v.Event != 7 {
				panic("user event order")
			}
			fmt.Println("user", v.Event)
			*flow = tao.ControlFlowWaitUntil{Instant: tao.InstantNow().Add(150 * time.Millisecond)}
			stage = 3
		case tao.EventMainEventsCleared:
			if stage == 4 {
				fmt.Println("main-cleared")
				stage = 5
			}
		case tao.EventRedrawRequested:
			if stage == 5 {
				fmt.Println("redraw")
				w.Close()
				stage = 6
			}
		case tao.EventRedrawEventsCleared:
			switch stage {
			case 0:
				fmt.Println("wait")
				stage = 1
				go func() {
					time.Sleep(100 * time.Millisecond)
					if err := p.SendEvent(7); err != nil {
						panic(err)
					}
				}()
			case 6:
				fmt.Println("redraw-cleared")
				stage = 7
			}
		case tao.EventWindow:
			if _, ok := v.Event.(tao.WindowEventDestroyed); ok {
				if stage != 7 {
					panic("destroy order")
				}
				fmt.Println("destroyed")
				*flow = tao.ControlFlowExitWithCode{Code: 23}
				stage = 8
			}
		case tao.EventLoopDestroyed:
			if stage != 8 {
				panic("exit order")
			}
			fmt.Println("loop-destroyed")
			stage = 9
		}
	})
	if stage != 9 || code != 23 {
		panic("incomplete")
	}
	fmt.Println("return", code)
}
