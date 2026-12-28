package tauricmd

import (
	"context"
	"errors"
	"testing"
)

func TestCurrentConfigRequiresCallingWindow(t *testing.T) {
	if cfg, err := CurrentConfig(t.Context()); cfg != nil || err == nil {
		t.Fatalf("standalone command got %s, %v", cfg, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if cfg, err := CurrentConfig(ctx); cfg != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled command got %s, %v", cfg, err)
	}
}
