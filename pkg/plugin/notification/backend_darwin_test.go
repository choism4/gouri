//go:build darwin

package notification

import (
	"context"
	"strings"
	"testing"
)

func TestDarwinBackendUnsignedCLIFallbackDoesNotCrash(t *testing.T) {
	var ranScript string
	b := &darwinBackend{
		runOSAScript: func(_ context.Context, script string) error {
			ranScript = script
			return nil
		},
	}

	granted, err := b.IsPermissionGranted(context.Background())
	if err != nil || !granted {
		t.Fatalf("IsPermissionGranted() = (%v, %v), want (true, nil)", granted, err)
	}
	state, err := b.RequestPermission(context.Background())
	if err != nil || state != PermissionGranted {
		t.Fatalf("RequestPermission() = (%q, %v), want (%q, nil)", state, err, PermissionGranted)
	}

	if err := b.Notify(context.Background(), NotificationOptions{
		Title: "Unsigned CLI Test",
		Body:  "Safe fallback",
	}); err != nil {
		t.Fatalf("Notify() error: %v", err)
	}

	// In `go test`, the binary is unbundled, so it must fall back to osascript cleanly.
	if !strings.Contains(ranScript, `display notification "Safe fallback" with title "Unsigned CLI Test"`) {
		t.Fatalf("expected osascript fallback to run, got %q", ranScript)
	}
}
