//go:build !darwin && !windows && (!gouri_port || !linux || android)

package tray

func defaultBackend() Backend { return hookBackend() }
