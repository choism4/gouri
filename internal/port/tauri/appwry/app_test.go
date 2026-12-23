// SPDX-License-Identifier: Apache-2.0 OR MIT

package appwry

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/taurierr"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
)

var _ Manager = (*tauri.AppHandle)(nil)

// windowID is the ID of a native window.
type windowID int

func (id windowID) Equal(other tao.PlatformWindowId) bool  { return other == tao.PlatformWindowId(id) }
func (id windowID) Compare(other tao.PlatformWindowId) int { return cmp.Compare(id, other.(windowID)) }
func (id windowID) String() string                         { return fmt.Sprint(int(id)) }

var known, unknown = tao.NewWindowId(windowID(1)), tao.NewWindowId(windowID(2))

// fakeHandle has the methods of WryHandle, for one window, and writes down what it gets.
type fakeHandle struct {
	rt.RuntimeHandle
	err error
	log []string
}

func (h *fakeHandle) CreateTaoWindow(f func() (string, tauriruntimewry.TaoWindowBuilder)) (tauriruntimewry.WeakWindow, error) {
	label, _ := f()
	h.log = append(h.log, "create "+label)
	return tauriruntimewry.WeakWindow{}, h.err
}
func (h *fakeHandle) WindowID(id tao.WindowId) (rt.WindowID, bool) { return 7, id.Equal(known) }
func (h *fakeHandle) SendEvent(m tauriruntimewry.Message) error {
	h.log = append(h.log, fmt.Sprintf("send %#v", m))
	return h.err
}
func (h *fakeHandle) Plugin(p tauriruntimewry.PluginBuilder) {
	h.log = append(h.log, fmt.Sprintf("plugin %v", p))
}

type app struct{ h rt.RuntimeHandle }

func (a app) RuntimeHandle() rt.RuntimeHandle { return a.h }

type builder string

func (builder) Build(*tauriruntimewry.Context) tauriruntimewry.Plugin { return nil }

func calls(a Manager, id tao.WindowId, message tauriruntimewry.WindowMessage) []error {
	_, created := CreateTaoWindow(a, func() (string, tauriruntimewry.TaoWindowBuilder) {
		return "raw", tauriruntimewry.TaoWindowBuilder{}
	})
	return []error{created, SendTaoWindowEvent(a, id, message), WryPlugin(a, builder("p"))}
}

func TestForwarding(t *testing.T) {
	h := &fakeHandle{}
	message := tauriruntimewry.WindowMessageSetTitle{Title: "t"}
	if got := errors.Join(calls(app{h}, known, message)...); got != nil {
		t.Error(got)
	}
	want := []string{"create raw", fmt.Sprintf("send %#v", tauriruntimewry.MessageWindow{WindowID: 7, Message: message}), "plugin p"}
	if !slices.Equal(h.log, want) {
		t.Errorf("got %q, want %q", h.log, want)
	}
	h.err = rt.FailedToSendMessageError{}
	for i, err := range calls(app{h}, known, message)[:2] {
		var e *taurierr.Error
		if !errors.As(err, &e) || e.Kind != taurierr.ErrKindRuntime || e.Cause != h.err {
			t.Errorf("%d: %v", i, err)
		}
	}
}

// Whoever waits for the answer to a message that is not sent gets an error.
func TestMessageIsDroppedOnErrors(t *testing.T) {
	other := struct{ rt.RuntimeHandle }{}
	h := &fakeHandle{}
	for _, tc := range []struct {
		handle rt.RuntimeHandle
		want   error
	}{{h, rt.WindowNotFoundError{}}, {other, rt.UnsupportedError{}}} {
		reply := tauriruntimewry.NewReply[string]()
		if err := SendTaoWindowEvent(app{tc.handle}, unknown, tauriruntimewry.WindowMessageTitle{Reply: reply}); !errors.Is(err, tc.want) {
			t.Errorf("got %v, want %v", err, tc.want)
		}
		if _, err := reply.Recv(); err != (rt.FailedToReceiveMessageError{}) {
			t.Errorf("the answer: %v", err)
		}
	}
	if len(h.log) != 0 {
		t.Errorf("sent %q", h.log)
	}
	errs := calls(app{other}, known, tauriruntimewry.WindowMessageShow{})
	for i, err := range errs {
		if !errors.Is(err, rt.UnsupportedError{}) {
			t.Errorf("%d: %v", i, err)
		}
	}
}
