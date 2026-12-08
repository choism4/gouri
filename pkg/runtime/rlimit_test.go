package runtime_test

import (
	"testing"

	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestRaiseFileDescriptorLimit(t *testing.T) {
	if err := gourirt.RaiseFileDescriptorLimit(0); err != nil {
		t.Fatalf("RaiseFileDescriptorLimit(0) error: %v", err)
	}
	if err := gourirt.RaiseFileDescriptorLimit(4096); err != nil {
		t.Fatalf("RaiseFileDescriptorLimit(4096) error: %v", err)
	}
}
