//go:build linux && !android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

// Only the dedicated GitHub Actions job may open a display.
func TestXvfbRustWindow(t *testing.T) {
	path := os.Getenv("TAO_XVFB_RECORDING")
	if path == "" || os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("requires the isolated Xvfb comparison job")
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var a tao.PlatformEventLoopAttributes = PlatformSpecificEventLoopAttributes{AnyThread: true}
	loop, err := (Backend{}).NewEventLoop(&a)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	attrs := tao.DefaultWindowAttributes()
	attrs.Title = "first"
	attrs.Visible = false
	opt := DefaultWindowBuilderAttributes()
	opt.DefaultVBox = false
	win, err := (Backend{}).NewWindow(loop.WindowTarget(), attrs, opt)
	if err != nil {
		t.Fatal(err)
	}
	defer win.Close()
	w := win.(*Window)
	var out strings.Builder
	snapshot := func() {
		fmt.Fprintln(&out, w.Title(), w.IsVisible(), w.IsDecorated(), w.IsClosable(), w.IsMinimizable(), w.IsMaximizable(), w.DefaultVBox() != 0)
	}
	snapshot()
	w.SetTitle("next")
	w.SetDecorations(false)
	w.SetClosable(false)
	w.SetVisible(true)
	code := loop.(*EventLoop).RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if _, ok := e.(tao.EventMainEventsCleared); ok && w.Title() == "next" && w.IsVisible() && !w.IsDecorated() && !w.IsClosable() {
			snapshot()
			*flow = tao.ControlFlowExitWithCode{Code: 7}
		}
	})
	fmt.Fprintln(&out, "exit", code)
	if code != 7 || out.String() != string(want) {
		t.Fatalf("Rust %q Go %q", want, out.String())
	}
}
