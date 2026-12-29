//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import "testing"

func TestDesktopStartupOptions(t *testing.T) {
	if collectOptions().Startup != (DesktopStartup{}) {
		t.Fatal("overrode Tauri defaults")
	}
	o := collectOptions(WithAnyThread(), WithInvokeInitializationScript("window.first='"), WithInitScript("window.other=1;"), WithInvokeInitializationScript("done';"), WithMacOSDefaultMenu(true), WithMacOSDefaultMenu(false), WithActivateIgnoringOtherApps(false), WithDeviceEventFilter(DeviceEventFilterNever), WithDeviceEventFilter(DeviceEventFilterAlways))
	s := o.Startup
	if !s.AnyThread || s.InvokeInitializationScript != "window.first='done';" || len(o.InitScripts) != 1 || o.InitScripts[0] != "window.other=1;" {
		t.Fatal(s, o.InitScripts)
	}
	if s.MacOSDefaultMenu == nil || *s.MacOSDefaultMenu || s.ActivateIgnoringOtherApps == nil || *s.ActivateIgnoringOtherApps || s.DeviceEventFilter == nil || *s.DeviceEventFilter != DeviceEventFilterAlways {
		t.Fatal(s)
	}
}
