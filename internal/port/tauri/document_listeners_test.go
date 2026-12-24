// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri/event"
)

type navigatingDispatch struct {
	*viewDispatch
	end func()
}

func (d navigatingDispatch) EvalScript(string) error { d.end(); return nil }

func TestDocumentChangesDuringListen(t *testing.T) {
	guitest.Headless(t, "an in-memory dispatcher ends the document during eval")
	v, d := testView(t)
	v.detached.Dispatcher = navigatingDispatch{d, func() { v.ClearDocumentListeners() }}
	name := event.EventNameFromStatic("progress")
	if _, err := v.ListenJS(name, event.TargetOfAny(), 5); err == nil || v.manager().listeners.HasJSListener(name, func(event.EventTarget) bool { return true }) {
		t.Fatal("registration survived navigation")
	}
}
