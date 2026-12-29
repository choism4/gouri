//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

// Image is a Tauri RGBA image. Register it in the calling webview's
// ResourceTable to pass its numeric ID to @tauri-apps/api/image.
type Image struct{ native image.Image }

// NewImage copies the unpremultiplied RGBA pixels in row-major order.
// As in Image::new_owned, validation of the size is left to the consumer.
func NewImage(rgba []byte, width, height uint32) *Image {
	return &Image{image.NewOwned(slices.Clone(rgba), width, height)}
}

// WithDefaultWindowIcon replaces the application context's default window
// icon before creating windows and starting plugins. Passing nil removes it.
// Omitting the option retains the bundled icon.
func WithDefaultWindowIcon(icon *Image) AppOption {
	return func(o *AppOptions) {
		if icon == nil {
			o.Startup.SetDefaultWindowIcon(nil)
			return
		}
		o.Startup.SetDefaultWindowIcon(&icon.native)
	}
}

// WithTrayIconImage replaces the image of the tray declared in app.trayIcon.
// A nil image retains the tray item without its icon. This option does not
// create a tray when none is configured.
func WithTrayIconImage(icon *Image) AppOption {
	return func(o *AppOptions) {
		if icon == nil {
			o.Startup.SetTrayIconImage(nil)
			return
		}
		o.Startup.SetTrayIconImage(&icon.native)
	}
}

// RGBA returns a copy. The native pixels can also be in use by another
// command, the window or the webview that created the image.
func (i *Image) RGBA() []byte         { return slices.Clone(i.native.RGBA()) }
func (i *Image) Width() uint32        { return i.native.Width() }
func (i *Image) Height() uint32       { return i.native.Height() }
func (i *Image) ResourceName() string { return i.native.ResourceName() }
func (i *Image) Close()               {}

func (a appHandle) DefaultWindowIcon() *Image { return DefaultWindowIcon(a) }

// DefaultWindowIcon returns the application's default icon, if configured.
func DefaultWindowIcon(source any) *Image {
	if m := desktopManager(source); m != nil {
		if icon := m.AppHandle().DefaultWindowIcon(); icon != nil {
			return NewImage(icon.RGBA, icon.Width, icon.Height)
		}
	}
	return nil
}

// ImageFromBytes uses the same Cargo image features as the original app.
func ImageFromBytes(source any, data []byte) (*Image, error) {
	m := desktopManager(source)
	if m == nil {
		return nil, errors.New("image: missing desktop owner")
	}
	return decodedImage(m.AppHandle().ImageDecoder().FromBytes(data))
}

// ImageFromPath reads a native backend path with the app's image decoder.
func ImageFromPath(source any, path string) (*Image, error) {
	m := desktopManager(source)
	if m == nil {
		return nil, errors.New("image: missing desktop owner")
	}
	return decodedImage(m.AppHandle().ImageDecoder().FromPath(path))
}

func decodedImage(v image.Image, err error) (*Image, error) {
	if err != nil {
		return nil, err
	}
	return &Image{v}, nil
}
