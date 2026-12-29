//go:build (darwin && !ios) || windows || (linux && !android)

package runtime_test

import (
	"context"
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

type expiredDocument struct{ err error }

func (expiredDocument) Eval(string) error                                     { panic("unexpected Eval") }
func (d expiredDocument) CommandWindow() (*tauri.Window, error)               { return nil, d.err }
func (d expiredDocument) CommandWebview() (*tauri.Webview, error)             { return nil, d.err }
func (d expiredDocument) CommandWebviewWindow() (*tauri.WebviewWindow, error) { return nil, d.err }

func TestCommandContextRequiresLiveDocument(t *testing.T) {
	ctx := ipc.WithNativeWindowLabel(context.Background(), "main")
	expired := errors.New("replaced document")
	stale := ipc.WithChannelSender(ctx, expiredDocument{expired})
	canceled, cancel := context.WithCancel(stale)
	cancel()
	for _, tc := range []struct {
		ctx  context.Context
		want error
	}{
		{ctx, nil}, {stale, expired}, {canceled, context.Canceled},
	} {
		check := func(handle any, err error) {
			t.Helper()
			if handle != nil || err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("resolved %T, error %v, want no handle and error %v", handle, err, tc.want)
			}
		}
		check(gourirt.AppHandleFromContext(tc.ctx))
		check(gourirt.WindowFromContext(tc.ctx))
		check(gourirt.WebviewFromContext(tc.ctx))
		check(gourirt.WebviewWindowFromContext(tc.ctx))
	}
}
