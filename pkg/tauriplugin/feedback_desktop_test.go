//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"encoding/json"
	"runtime"
	"testing"
)

func TestFeedbackServices(t *testing.T) {
	empty := build(t)
	if _, err := HapticsFor(empty); err == nil {
		t.Fatal("expected missing haptics")
	}
	if _, err := BiometricFor(empty); err == nil {
		t.Fatal("expected missing biometric")
	}
	plugins := []Plugin{Haptics(), Biometric()}
	app := build(t, plugins...)
	handle, err := applicationHandle(app)
	if err != nil {
		t.Fatal(err)
	}
	h, err := HapticsFor(app)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BiometricFor(app)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []Manager{handle, handle.GetWebview("main"), handle.GetWebviewWindow("main")} {
		if other, err := BiometricFor(m); err != nil || other != b {
			t.Fatal("biometric instance", err)
		}
		if other, err := HapticsFor(m); err != nil || other != h {
			t.Fatal("haptics instance", err)
		}
	}
	second := build(t, plugins...)
	if other, err := HapticsFor(second); err != nil || other == h {
		t.Fatal("haptics shared between apps", err)
	}
	if other, err := BiometricFor(second); err != nil || other == b {
		t.Fatal("biometric shared between apps", err)
	}
	if h.Vibrate(^uint32(0)) != nil || h.SelectionFeedback() != nil || h.NotificationFeedback(FeedbackWarning) != nil || h.ImpactFeedback(ImpactSoft) != nil {
		t.Fatal("desktop haptics")
	}
	// Do not query or request native authentication on supported platforms.
	if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		status, err := b.Status()
		if err != nil || status.IsAvailable || status.ErrorCode == nil || *status.ErrorCode != "biometryNotAvailable" || status.BiometryType != BiometryNone {
			t.Fatal(status, err)
		}
		rejection := b.Authenticate("Example", BiometricAuthOptions{})
		if rejection == nil || rejection.Error() != "Biometric unavailable: Biometric authentication is not supported on this platform" {
			t.Fatal(rejection)
		}
		raw, err := json.Marshal(rejection)
		if err != nil || string(raw) != `{"code":"biometryNotAvailable","message":"Biometric authentication is not supported on this platform"}` {
			t.Fatal(string(raw), err)
		}
	}
}
