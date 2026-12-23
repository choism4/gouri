// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build windows

package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/port/wry"
)

type refCounter struct{ refs int }

func (c *refCounter) AddRef()  { c.refs++ }
func (c *refCounter) Release() { c.refs-- }

// TestNativeLentEnvironment counts the references of an environment that is not a real one.
func TestNativeLentEnvironment(t *testing.T) {
	type rest struct{ nativeEnvironment } // nil; one level below, so that the methods of refCounter count
	environment := &struct {
		refCounter
		rest
	}{refCounter: refCounter{1}}
	lending := lend(systemWindows{}, nil)
	opener := systemWindows{}.LendOpener(wry.NewWindowOpener{WebView: "webview", Environment: environment}, lending)
	lent := opener.Environment.(lentEnvironment)
	if _, ok := opener.Environment.(nativeEnvironment); !ok || opener.WebView != "webview" {
		t.Error("the opener is another one")
	}
	taken, unused := lent.CloneNativeRef(), lent.CloneNativeRef()
	if environment.refs != 3 {
		t.Errorf("%d references", environment.refs)
	}
	lending.end()
	if lent.CloneNativeRef().Get() != nil || environment.refs != 3 {
		t.Error("a clone after the call")
	}
	owned, ok := taken.Take().(ownedEnvironment) // the type that the builder takes
	if !ok || owned.Get() != nativeEnvironment(environment) {
		t.Fatalf("%v", owned)
	}
	owned.Release()
	unused.Release()
	unused.Release()
	if environment.refs != 1 {
		t.Errorf("%d references", environment.refs)
	}
	if none := (systemWindows{}).LendOpener(wry.NewWindowOpener{}, lending); none != (wry.NewWindowOpener{}) {
		t.Errorf("%v", none)
	}
}
