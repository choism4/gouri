//go:build linux

package linux

// SetQuitOnLastWindowClosed controls whether the App ends its event loop when the
// last window closes (the default). An embedder that applies its own exit policy,
// such as Tauri's preventable RunEvent::ExitRequested, turns it off and calls Quit.
func (a *App) SetQuitOnLastWindowClosed(quit bool) {
	a.stayRunning.Store(!quit)
}

func (a *App) lastWindowClosed(remaining int) {
	if remaining == 0 && a.running.Load() && !a.stayRunning.Load() {
		a.Quit()
	}
}
