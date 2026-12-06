package ipc

import (
	"context"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

type windowLabelContextKey struct{}

// WithWindowLabel returns a derived context carrying the originating window label.
// Blank labels normalize to core.DefaultWindowLabel.
func WithWindowLabel(ctx context.Context, label string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		trimmed = core.DefaultWindowLabel
	}
	return context.WithValue(ctx, windowLabelContextKey{}, trimmed)
}

// WindowLabelFromContext returns the originating window label stored on ctx,
// defaulting to core.DefaultWindowLabel when absent or blank.
func WindowLabelFromContext(ctx context.Context) string {
	if ctx == nil {
		return core.DefaultWindowLabel
	}
	if label, ok := ctx.Value(windowLabelContextKey{}).(string); ok {
		if trimmed := strings.TrimSpace(label); trimmed != "" {
			return trimmed
		}
	}
	return core.DefaultWindowLabel
}

func hasWindowLabel(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	label, ok := ctx.Value(windowLabelContextKey{}).(string)
	return ok && strings.TrimSpace(label) != ""
}
