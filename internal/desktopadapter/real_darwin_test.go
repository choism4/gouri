//go:build darwin && !ios

package desktopadapter_test

import (
	"errors"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/sys/objc"
)

type (
	methods struct{ desktopadapter.DarwinApp }
	real    struct {
		window
		methods
	}
)

func system(app *desktopadapter.App) realApp {
	return real{window{port: app}, methods{desktopadapter.DarwinApp{App: app}}}
}

func newChild() (uintptr, func()) {
	view := pureobjc.ID(objc.Class("NSView")).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	return uintptr(view), func() { objc.Release(view) }
}

// over looks at the subviews of the window. The last one is in front.
func over(child, view, webview uintptr) (bool, error) {
	views := pureobjc.ID(view).Send(objc.Sel("subviews"))
	at := map[uintptr]int{}
	for i := range int(objc.SendUintptr(views, objc.Sel("count"))) {
		at[uintptr(views.Send(objc.Sel("objectAtIndex:"), i))] = i + 1
	}
	if at[child] == 0 || at[webview] == 0 {
		return false, errors.New("the view and the webview are not in the content view")
	}
	return at[child] > at[webview], nil
}
