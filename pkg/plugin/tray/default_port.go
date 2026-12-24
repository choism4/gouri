//go:build gouri_port && ((darwin && !ios) || windows)

package tray

func defaultBackend() Backend { return portBackend{} }
