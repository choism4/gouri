//go:build (!darwin || ios) && !windows && (!linux || android)

// SPDX-License-Identifier: MIT

package rfd

import "context"

// rfd has no backend for phones: the plugin shows the dialogs of the system from Swift and Kotlin there. This
// answers like dialogs that were cancelled, so that shared code builds.

func cancelled[T any]() (none T) { return none }

func showAsync(context.Context, AsyncMessageDialog) DialogFutureType[MessageDialogResult] {
	return cancelled[MessageDialogResult]
}
func pickFileAsync(AsyncFileDialog) DialogFutureType[*string]     { return cancelled[*string] }
func pickFilesAsync(AsyncFileDialog) DialogFutureType[[]string]   { return cancelled[[]string] }
func pickFolderAsync(AsyncFileDialog) DialogFutureType[*string]   { return cancelled[*string] }
func pickFoldersAsync(AsyncFileDialog) DialogFutureType[[]string] { return cancelled[[]string] }
func saveFileAsync(AsyncFileDialog) DialogFutureType[*string]     { return cancelled[*string] }
