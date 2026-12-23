//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package runtime

import (
	"errors"
	"testing"
)

func TestPortFactoryUnavailable(t *testing.T) {
	app, err := newPlatformApp(AppOptions{Scheme: "gouri"})
	if app != nil || !errors.Is(err, errPortRuntimeUnavailable) {
		t.Fatalf("got app %T, error %v", app, err)
	}
}
