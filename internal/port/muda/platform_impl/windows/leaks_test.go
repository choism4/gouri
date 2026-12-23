// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import "testing"

// checkNothingLeft fails if the package still knows a handle of sys. All menus have to be closed.
func checkNothingLeft(t testing.TB, sys Sys) {
	t.Helper()
	handles.Lock()
	defer handles.Unlock()
	for key, w := range handles.windows {
		if key.sys == sys && !w.kept {
			t.Errorf("window %#x is still watched, with %d owners", key.handle, w.owners)
		}
	}
	for _, w := range handles.watched {
		if w.sys == sys && !w.kept {
			t.Errorf("window %#x still has reference data", w.hwnd)
		}
	}
	for key, c := range handles.menus {
		if key.sys == sys {
			t.Errorf("menu %#x is still known, gone %v", key.handle, c.gone)
		}
	}
	for _, target := range handles.targets {
		var of Sys
		switch target := target.(type) {
		case *PlatformMenu:
			of = target.sys
		case *PlatformMenuItem:
			of = target.sys
		}
		if of == sys {
			t.Errorf("%T still has reference data", target)
		}
	}
}

func ptr[T any](v T) *T { return &v }
