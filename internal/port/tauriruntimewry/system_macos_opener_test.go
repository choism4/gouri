// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package tauriruntimewry

import (
	"testing"

	o "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/wry"
)

// TestNativeLentConfiguration counts the references of a plain NSObject in the place of a configuration.
func TestNativeLentConfiguration(t *testing.T) {
	object := o.ID(objc.Class("NSObject")).Send(objc.Sel("new"))
	defer objc.Release(object)
	count := func(what string, want uint) {
		t.Helper()
		if n := o.Send[uint](object, objc.Sel("retainCount")); n != want {
			t.Errorf("%s: %d references, not %d", what, n, want)
		}
	}
	lent := newNativeObject(uintptr(objc.Retain(object)))
	lending := lend(systemMacOS{}, nil)
	opener := systemMacOS{}.LendOpener(wry.NewWindowOpener{WebView: "webview", TargetConfiguration: lent}, lending)
	if opener.WebView != "webview" {
		t.Error("the web view is another one")
	}
	configuration := opener.TargetConfiguration.(lentConfiguration)
	taken, unused := configuration.CloneNativeRef(), configuration.CloneNativeRef()
	count("two clones", 4)
	lent.Release() // wkwebview, after the handler
	lending.end()
	count("after the call", 3)
	if configuration.CloneNativeRef().Get() != nil {
		t.Error("a clone after the call")
	}
	owned, ok := taken.Take().(nativeObject) // the type that the builder takes
	if !ok || uintptr(owned.Get()) != uintptr(object) {
		t.Fatalf("%v", owned)
	}
	owned.Release()
	unused.Release()
	unused.Release()
	count("released", 1)

	empty := systemMacOS{}.LendOpener(wry.NewWindowOpener{TargetConfiguration: lent}, lend(systemMacOS{}, nil))
	if empty.TargetConfiguration.(lentConfiguration).CloneNativeRef().Get() != nil {
		t.Error("a clone of nothing")
	}
	if none := (systemMacOS{}).LendOpener(wry.NewWindowOpener{}, lending); none != (wry.NewWindowOpener{}) {
		t.Errorf("%v", none)
	}
}
