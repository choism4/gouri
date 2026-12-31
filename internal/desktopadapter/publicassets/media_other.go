//go:build (darwin && !ios) || windows

package publicassets

import "github.com/choism4/gouri/internal/desktopapp"

func playMedia(*Options, desktopapp.Content) (string, error) {
	return "", nil
}
