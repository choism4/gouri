//go:build !gouri_port && ((darwin && !ios) || windows || (linux && !android))

package plugin

// portDialogs is where the port puts the dialogs of rfd in front (dialog_rfd.go).
func portDialogs(native DialogBackend) DialogBackend { return native }
