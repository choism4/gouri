//go:build darwin

package global_shortcut

import "testing"

func TestCarbonFrameworkSymbolsLoad(t *testing.T) {
	if err := loadCarbon(); err != nil {
		t.Fatalf("loadCarbon() failed: %v", err)
	}
	if carbonGetAppEventTarget == nil || carbonInstallHandler == nil ||
		carbonRegisterHotKey == nil || carbonUnregisterHotKey == nil ||
		carbonGetEventParameter == nil || carbonGetEventKind == nil {
		t.Fatal("expected all Carbon hotkey symbols to be bound")
	}
}
