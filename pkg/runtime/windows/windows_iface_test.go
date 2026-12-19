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
	var _ plugin.FullWindowController = (*winrt.App)(nil)
	var _ func(*winrt.Window, float64, float64, float64, float64) error = (*winrt.Window).SetBackgroundColor
	var _ func(*winrt.App, string, float64, float64, float64, float64) error = (*winrt.App).SetWindowBackgroundColor
	var _ func(*winrt.App) string = (*winrt.App).AppIdentifier
	var _ func(*winrt.App, []byte) error = (*winrt.App).SetAppIcon
	var _ func(*winrt.App, string, []byte, int, int) error = (*winrt.App).SetWindowIcon
	var _ func(*winrt.App, string, []byte) error = (*winrt.App).SetWindowIconBytes
	var _ func(*winrt.Window, []byte, int, int) error = (*winrt.Window).SetIcon
	var _ func(*winrt.Window, []byte) error = (*winrt.Window).SetIconBytes
	var _ func([]byte) winrt.Option = winrt.WithIcon
}
