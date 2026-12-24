//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package runtime

import (
	"errors"
	"strings"
	"testing"
)

func TestPortRefusesDirectComposition(t *testing.T) {
	for goos, refused := range map[string]bool{"windows": true, "darwin": false, "linux": false} {
		err := portRefuses(goos, collectOptions(WithDirectComposition(true)))
		if errors.Is(err, ErrPortUnavailable) != refused || refused && !strings.Contains(err.Error(), "WithDirectComposition") {
			t.Errorf("%s: %v", goos, err)
		}
		if err := portRefuses(goos, collectOptions(WithDirectComposition(false))); err != nil {
			t.Errorf("%s, switched off: %v", goos, err)
		}
	}
}
