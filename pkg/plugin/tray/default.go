//go:build (darwin && !ios) || windows

package tray

func defaultBackend() Backend { return portBackend{} }
