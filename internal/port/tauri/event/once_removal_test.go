// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package event

import "testing"

func TestOnceRemovesListenerIDAfterEmit(t *testing.T) {
	l := NewListeners()
	ev := EventNameFromStatic("once-remove")
	called := 0
	id := l.Once(ev, TargetOfAny(), func(Event) { called++ })
	if _, ok := l.handlers[ev][id]; !ok {
		t.Fatal("expected Once listener registered before emit")
	}
	if err := l.Emit(NewEmitArgsStr(ev, "null")); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("Once callback called %d times, want 1", called)
	}
	if _, ok := l.handlers[ev][id]; ok {
		t.Fatalf("Once listener ID %d stayed registered after emit", id)
	}
}
