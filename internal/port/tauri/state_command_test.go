package tauri

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

type fakeStateWebview struct {
	sm *StateManager
}

func (f fakeStateWebview) Label() string                                { return "main" }
func (f fakeStateWebview) IsRegistered() bool                           { return true }
func (f fakeStateWebview) Eval(string) error                            { return nil }
func (f fakeStateWebview) ChannelQueue() *ipc.ChannelDataIpcQueue       { return nil }
func (f fakeStateWebview) ChannelInterceptor() ipc.ChannelInterceptorFn { return nil }
func (f fakeStateWebview) StateManager() any                            { return f.sm }

func TestStateFromCommand(t *testing.T) {
	sm := NewStateManager()
	msg := ipc.NewInvokeMessage(fakeStateWebview{sm: sm}, "my_cmd", ipc.NewInvokeBodyJSON(json.RawMessage(`{}`)), nil)
	cmd := ipc.CommandItem{
		Name:    "my_cmd",
		Key:     "cfg",
		Message: &msg,
	}

	// Missing state returns exact upstream error text.
	if _, err := StateFromCommand[string](cmd); err == nil {
		t.Fatal("expected InvokeError when state is unmanaged")
	} else {
		var got string
		if uerr := json.Unmarshal(err.Value, &got); uerr != nil {
			t.Fatalf("InvokeError.Value = %s: %v", err.Value, uerr)
		}
		if want := StateFromCommandError("cfg", "my_cmd").Error(); got != want {
			t.Fatalf("error = %q, want %q", got, want)
		}
	}

	// Managed state returns shared cell.
	SetState[string](sm, "hello")
	st, err := StateFromCommand[string](cmd)
	if err != nil {
		t.Fatalf("StateFromCommand unexpected error: %v", err)
	}
	if *st.Get() != "hello" {
		t.Fatalf("state = %q, want hello", *st.Get())
	}
	*st.Get() = "updated"
	if got := *GetState[string](sm).Get(); got != "updated" {
		t.Fatalf("shared cell not updated: got %q", got)
	}

	// Nil message returns the same unmanaged error message.
	if _, err := StateFromCommand[string](ipc.CommandItem{Name: "my_cmd", Key: "cfg"}); err == nil {
		t.Fatal("expected InvokeError for nil message")
	}
}
