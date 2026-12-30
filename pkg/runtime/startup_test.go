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

func TestInvokeSystemStartupOrder(t *testing.T) {
	opts := collectOptions(WithInvokeInitializationScript("before();"), WithInvokeSystem("old();"), WithInvokeInitializationScript("lost();"), WithInitScript("page();"), WithInvokeSystem(""), WithInvokeInitializationScript("new"), WithInvokeInitializationScript("();"))
	startup := opts.Startup
	if startup.InvokeSystem == nil || *startup.InvokeSystem != "" || startup.InvokeInitializationScript != "new();" || len(opts.InitScripts) != 1 || opts.InitScripts[0] != "page();" {
		t.Fatal("replacement did not reset the transport only")
	}
}
