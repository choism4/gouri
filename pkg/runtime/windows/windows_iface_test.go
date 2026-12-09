//go:build windows

package windows_test

import (
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

func TestWindowsCompileTimeInterfaces(t *testing.T) {
	var _ core.App = (*winrt.App)(nil)
	var _ core.Window = (*winrt.Window)(nil)
	var _ plugin.WindowController = (*winrt.App)(nil)
	var _ plugin.WindowDragController = (*winrt.App)(nil)
	var _ plugin.WindowListController = (*winrt.App)(nil)
	var _ plugin.WindowCreateController = (*winrt.App)(nil)
	var _ plugin.WindowFocusController = (*winrt.App)(nil)
	var _ plugin.WindowVisibilityController = (*winrt.App)(nil)
	var _ plugin.WindowEventController = (*winrt.App)(nil)
	var _ plugin.WindowGeometryController = (*winrt.App)(nil)
	var _ plugin.WindowStateController = (*winrt.App)(nil)
	var _ plugin.WindowMetricsController = (*winrt.App)(nil)
	var _ plugin.WindowOuterPositionController = (*winrt.App)(nil)
	var _ plugin.WindowThemeController = (*winrt.App)(nil)
	var _ plugin.WindowChromeController = (*winrt.App)(nil)
	var _ plugin.WindowFlagsController = (*winrt.App)(nil)
	var _ plugin.WindowMaxSizeController = (*winrt.App)(nil)
	var _ plugin.MonitorController = (*winrt.App)(nil)
	var _ plugin.WindowAttentionController = (*winrt.App)(nil)
	var _ plugin.WindowCursorController = (*winrt.App)(nil)
	var _ plugin.WindowResizeDragController = (*winrt.App)(nil)
	var _ plugin.WindowThemeGetter = (*winrt.App)(nil)
	var _ plugin.FullWindowController = (*winrt.App)(nil)
}
