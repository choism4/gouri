// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauriruntime"
)

func TestDOMFocus(t *testing.T) {
	for focused, name := range map[bool]string{true: "focus", false: "blur"} {
		n, p := pageEvent(tauriruntime.WindowEventFocused{Focused: focused})
		if n != name || p != focused {
			t.Errorf("focused=%t got (%s, %v)", focused, n, p)
		}
	}
}
