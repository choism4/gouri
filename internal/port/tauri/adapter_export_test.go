// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// HeadlessBuilder is NewBuilder without the parts that other slices still have to bring: the core
// plugins and the default menu. Only adapter_test.go uses it.
func HeadlessBuilder(factory rt.RuntimeType) *Builder {
	b := NewBuilder(factory)
	o := b.owner.Load()
	o.defaultMenu = false
	o.core = []func() (*Plugin, error){}
	return b
}

// HeadlessWindow makes a window with its webview on the real manager and runtime, and only the two
// wrappers of window/mod.rs and webview/mod.rs by hand.
func HeadlessWindow(h *AppHandle, c tauriutils.WindowConfig) (*WebviewWindow, error) {
	if h.GetWindow(c.Label) != nil {
		return nil, &Error{Kind: ErrKindWindowLabelAlreadyExists, Arg0: c.Label}
	}
	if _, _, err := fakePair(&App{managerRef: h.managerRef}, c.Label, c.Label); err != nil {
		return nil, err
	}
	return h.GetWebviewWindow(c.Label), nil
}
