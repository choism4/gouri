//go:build !ios

package scenes

import (
	"errors"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/ipc"
)

// clickFirst clicks the first item of the first menu.
func clickFirst(*desktopapp.Window) error {
	bar := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication")).Send(objc.Sel("mainMenu"))
	if bar == 0 {
		return errors.New("there is no menu bar")
	}
	sub := bar.Send(objc.Sel("itemAtIndex:"), 0).Send(objc.Sel("submenu"))
	if sub == 0 {
		return errors.New("the first menu is empty")
	}
	sub.Send(objc.Sel("performActionForItemAtIndex:"), 0)
	return nil
}

const smokeBinary, smokeWant = "", ""

func withBinaries(*ipc.BinaryRegistry) []desktopapp.Option { return nil }
