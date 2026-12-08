//go:build darwin

package deep_link

import "testing"

func TestDarwinLaunchServicesSymbolsLoad(t *testing.T) {
	if err := loadLaunchServices(); err != nil {
		t.Fatalf("loadLaunchServices() failed: %v", err)
	}
	if cfStringCreateWithCString == nil || cfStringGetCString == nil || cfRelease == nil ||
		lsSetDefaultHandlerForURLScheme == nil || lsCopyDefaultHandlerForURLScheme == nil {
		t.Fatal("expected all CoreFoundation/LaunchServices symbols to be bound")
	}
}
