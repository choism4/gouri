//go:build !android

package tauriplugindeeplink

import (
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func (d *DeepLink) desktop() (x xdg, err error) {
	if x.exe, err = tauriutils.CurrentExe(); err != nil {
		return x, rustio.Error(err)
	}
	x.linkAPI = d.linkAPI
	x.appImage, x.productName = d.app.Env().AppImage, d.app.Config().ProductName
	x.dataDir, x.configDir = d.app.Path().DataDir, d.app.Path().ConfigDir
	return x, nil
}

// Register is register: the application opens URLs of the scheme, for this person. It needs xdg-mime.
func (d *DeepLink) Register(scheme string) error {
	x, err := d.desktop()
	if err != nil {
		return err
	}
	return x.register(scheme)
}

// Unregister is unregister.
func (d *DeepLink) Unregister(scheme string) error {
	x, err := d.desktop()
	if err != nil {
		return err
	}
	return x.unregister(scheme)
}

// IsRegistered is is_registered.
func (d *DeepLink) IsRegistered(scheme string) (bool, error) {
	x, err := d.desktop()
	if err != nil {
		return false, err
	}
	return x.isRegistered(scheme)
}
