//go:build !windows && !linux

package updater

// platformInstaller has nothing to offer beyond the macOS .app swap handled by
// defaultInstaller; other systems need updater.WithInstaller.
func platformInstaller(*Plugin) InstallerFunc { return nil }
