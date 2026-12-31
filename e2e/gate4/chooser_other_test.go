//go:build gate4 && !darwin

package gate4

import (
	"testing"
	"time"
)

func prepareFileChooserForCancel(*testing.T, *App) {}

func waitFileChooserAcceptsKeys(*testing.T, *App) {
	// Give the focused panel time to finish its presentation animation.
	time.Sleep(700 * time.Millisecond)
}
