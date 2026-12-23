//go:build darwin && !ios

package main

import (
	"fmt"
	"runtime"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsWindowStyleTitled      = 1
	nsBackingStoreBuffered   = 2
	nsDragOperationCopy      = 1
	nsActivationPolicyNormal = 0
	srcSize                  = 140.0
)

// run shows a window in the primary display's bottom-left corner whose view
// begins an NSDraggingSession carrying the file URL on mouseDown:.
func run(path string) error {
	runtime.LockOSThread()
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	nsApp.Send(objc.Sel("setActivationPolicy:"), nsActivationPolicyNormal)

	var proto []*pureobjc.Protocol
	if p := pureobjc.GetProtocol("NSDraggingSource"); p != nil {
		proto = append(proto, p)
	}
	cls, err := pureobjc.RegisterClass("Gate4FileDragSourceView", pureobjc.GetClass("NSView"), proto, nil, []pureobjc.MethodDef{
		{
			Cmd: objc.Sel("acceptsFirstMouse:"),
			Fn:  func(self pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID) bool { return true },
		},
		{
			Cmd: objc.Sel("mouseDown:"),
			Fn: func(self pureobjc.ID, _ pureobjc.SEL, event pureobjc.ID) {
				objc.AutoreleasePool(func() {
					url := pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString(path))
					item := pureobjc.ID(objc.Class("NSDraggingItem")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithPasteboardWriter:"), url)
					icon := pureobjc.ID(objc.Class("NSWorkspace")).Send(objc.Sel("sharedWorkspace")).Send(objc.Sel("iconForFile:"), objc.NSString(path))
					item.Send(objc.Sel("setDraggingFrame:contents:"), objc.NSMakeRect(0, 0, 48, 48), icon)
					items := objc.NSArray(item)
					session := self.Send(objc.Sel("beginDraggingSessionWithItems:event:source:"), items, event, self)
					emit(map[string]any{"began": session != 0})
					item.Send(objc.Sel("release"))
				})
			},
		},
		{
			Cmd: objc.Sel("draggingSession:sourceOperationMaskForDraggingContext:"),
			Fn: func(_ pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID, _ int) uintptr {
				return nsDragOperationCopy
			},
		},
		{
			Cmd: objc.Sel("draggingSession:endedAtPoint:operation:"),
			Fn: func(_ pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID, pt objc.NSPoint, op uintptr) {
				emit(map[string]any{"ended": true, "operation": op, "x": pt.X, "y": pt.Y})
			},
		},
	})
	if err != nil {
		return fmt.Errorf("register drag source view: %w", err)
	}

	screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
	primary := screens.Send(objc.Sel("firstObject"))
	if primary == 0 {
		return fmt.Errorf("no primary screen")
	}
	ph := objc.SendRect(primary, objc.Sel("frame")).Size.Height
	visible := objc.SendRect(primary, objc.Sel("visibleFrame"))

	// Bottom-left of the visible area (Cocoa coordinates, origin bottom-left).
	rect := objc.NSMakeRect(visible.Origin.X+10, visible.Origin.Y+10, srcSize, srcSize)
	win := pureobjc.ID(objc.Class("NSWindow")).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithContentRect:styleMask:backing:defer:"),
		rect, uintptr(nsWindowStyleTitled), uintptr(nsBackingStoreBuffered), false)
	if win == 0 {
		return fmt.Errorf("create NSWindow failed")
	}
	win.Send(objc.Sel("setTitle:"), objc.NSString("drag source"))
	view := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithFrame:"), objc.NSMakeRect(0, 0, srcSize, srcSize))
	win.Send(objc.Sel("setContentView:"), view)
	win.Send(objc.Sel("setLevel:"), 3) // NSFloatingWindowLevel: stay visible over the app under test
	win.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
	nsApp.Send(objc.Sel("activateIgnoringOtherApps:"), true)

	frame := objc.SendRect(win, objc.Sel("frame"))
	content := objc.SendRectWithRect(win, objc.Sel("contentRectForFrameRect:"), frame)
	cx := content.Origin.X + content.Size.Width/2
	cy := ph - (content.Origin.Y + content.Size.Height/2)
	emit(map[string]any{"x": cx, "y": cy})

	nsApp.Send(objc.Sel("run"))
	return nil
}
