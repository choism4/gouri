//go:build darwin && !ios

package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/ipc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func TestDarwinCancelAskSheet(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), darwinChildEnv+"=sheets")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ask sheet child: %v\n%s", err, out)
	}
}

type sheetOwner map[string]pureobjc.ID

func (s sheetOwner) OnOwnerThread() bool         { return objc.IsMainThread() }
func (s sheetOwner) Parent(label string) uintptr { return uintptr(s[label]) }
func (s sheetOwner) Call(f func()) error         { objc.DispatchMainSync(f); return nil }

func verifyAskSheets() error {
	windows := sheetOwner{}
	objc.DispatchMainSync(func() {
		for _, label := range []string{"a", "b"} {
			win := pureobjc.ID(objc.Class("NSWindow")).Send(objc.Sel("alloc")).Send(
				objc.Sel("initWithContentRect:styleMask:backing:defer:"), objc.NSMakeRect(0, 0, 340, 200), uintptr(1), uintptr(2), false)
			win.Send(objc.Sel("setReleasedWhenClosed:"), false)
			windows[label] = win
		}
	})
	desktopowner.SetDialog(windows)
	defer desktopowner.SetDialog(nil)
	defer objc.DispatchMainSync(func() {
		for _, win := range windows {
			win.Send(objc.Sel("close"))
			objc.Release(win)
		}
	})
	ask := func(label string) (context.CancelFunc, <-chan error) {
		ctx, cancel := context.WithCancel(ipc.WithWindowLabel(context.Background(), label))
		done := make(chan error, 1)
		go func() {
			yes, err := newDefaultDialogBackend().(AlertDialogBackend).Ask(ctx, AskDialogOptions{Title: label, Message: "Waiting"})
			if yes || !errors.Is(err, context.Canceled) {
				done <- fmt.Errorf("ask %s returned %v, %v", label, yes, err)
				return
			}
			done <- nil
		}()
		return cancel, done
	}
	sheets := func() (a, b pureobjc.ID) {
		objc.DispatchMainSync(func() {
			a = windows["a"].Send(objc.Sel("attachedSheet"))
			b = windows["b"].Send(objc.Sel("attachedSheet"))
		})
		return
	}
	cancelA, doneA := ask("a")
	defer cancelA()
	cancelB, doneB := ask("b")
	defer cancelB()
	var other pureobjc.ID
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a, b := sheets(); a != 0 && b != 0 {
			other = b
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if other == 0 {
		return errors.New("both sheets did not appear")
	}
	cancelA()
	select {
	case err := <-doneA:
		if err != nil {
			return err
		}
	case <-time.After(3 * time.Second):
		return errors.New("cancelled sheet is still waiting for user input")
	}
	if a, b := sheets(); a != 0 || b != other {
		return fmt.Errorf("after cancelling the first sheet: %x, %x (want 0, %x)", a, b, other)
	}
	cancelB()
	select {
	case err := <-doneB:
		return err
	case <-time.After(3 * time.Second):
		return errors.New("second sheet did not close")
	}
}
