//go:build !windows

package desktopcontract

import "github.com/choism4/gouri/pkg/core"

func clampDefaultWindowSize(_ core.Window, wantW, wantH int) (int, int) {
	return wantW, wantH
}
