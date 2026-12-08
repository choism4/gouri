package ipc

import "testing"

func TestWebviewResetListeners(t *testing.T) {
	var l WebviewResetListeners
	if !l.Empty() {
		t.Fatal("new list is not empty")
	}
	var got []string
	l.Add(nil)
	l.Add(func(label string) { panic("listener panic") })
	l.Add(func(label string) { got = append(got, label) })
	if l.Empty() {
		t.Fatal("list is empty after Add")
	}
	l.Notify("main")
	if len(got) != 1 || got[0] != "main" {
		t.Fatalf("listeners after a panicking one got %v", got)
	}
}
