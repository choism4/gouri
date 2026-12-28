//go:build !((darwin && !ios) || windows || (linux && !android))

package tauripluginsingleinstance

import "github.com/choism4/gouri/internal/port/tauri"

func platformInit(_ Callback, _ instanceOptions) *tauri.Plugin {
	return &tauri.Plugin{Name: "single-instance"}
}
