//go:build darwin && !ios

package macos

import (
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

// Call the registered implementations with the fake's receiver ID. No
// NSWindow, NSView or input method is created. Foundation arguments are real.
func TestViewNativeCallbacks(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := classes()
	if c.err != nil {
		t.Fatal(c.err)
	}
	a := setupView(t)
	self := obj(a.v.self)
	bind := func(fn any, name string) pureobjc.SEL {
		cmd := objc.Sel(name)
		imp := get[uintptr](ID(c.view), "instanceMethodForSelector:", cmd)
		if imp == 0 || imp == get[uintptr](class("NSView"), "instanceMethodForSelector:", cmd) {
			t.Fatalf("missing override %s", name)
		}
		purego.RegisterFunc(fn, imp)
		return cmd
	}
	objc.AutoreleasePool(func() {
		type id = pureobjc.ID
		type sel = pureobjc.SEL
		var mark func(id, sel, id, NSRange, NSRange)
		var marked func(id, sel) NSRange
		var has func(id, sel) bool
		var insert func(id, sel, id, NSRange)
		var attrs func(id, sel) id
		var action func(id, sel, id)
		var command func(id, sel, sel)
		var accepts func(id, sel, id) bool
		m := bind(&mark, "setMarkedText:selectedRange:replacementRange:")
		r := bind(&marked, "markedRange")
		h := bind(&has, "hasMarkedText")
		i := bind(&insert, "insertText:replacementRange:")
		at := bind(&attrs, "validAttributesForMarkedText")
		cmd := bind(&command, "doCommandBySelector:")
		s := objc.NSString("한😀")
		attributed := send(ID(send(class("NSAttributedString"), "alloc")), "initWithString:", s)
		defer objc.Release(attributed)
		mark(self, m, attributed, NSRange{}, emptyRange)
		if !has(self, h) || marked(self, r) != (NSRange{Length: 2}) || attrs(self, at) == 0 {
			t.Fatal("marked text")
		}
		command(self, cmd, objc.Sel("insertNewline:"))
		insert(self, i, attributed, emptyRange)
		if a.trace.String() != " ime=한😀" {
			t.Fatal(a.trace.String())
		}
		for _, name := range []string{"acceptsFirstMouse:", "_wantsKeyDownForEvent:"} {
			sel := bind(&accepts, name)
			if !accepts(self, sel, 0) {
				t.Fatal(name)
			}
		}
		for name := range viewEvents {
			bind(&action, name)
		}
		enter := bind(&action, "mouseEntered:")
		action(self, enter, 0)
		if len(a.events) != 2 {
			t.Fatal(a.events)
		}
	})
}
