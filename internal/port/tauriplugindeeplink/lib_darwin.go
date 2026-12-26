//go:build !ios

package tauriplugindeeplink

// Register is register.
func (d *DeepLink) Register(string) error { return ErrUnsupportedPlatform }

// Unregister is unregister.
func (d *DeepLink) Unregister(string) error { return ErrUnsupportedPlatform }

// IsRegistered is is_registered.
func (d *DeepLink) IsRegistered(string) (bool, error) { return false, ErrUnsupportedPlatform }
