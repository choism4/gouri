//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"errors"
	"reflect"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// WindowIcon contains straight RGBA bytes in row-major order. The public
// runtime.Image and Tauri's native image both implement this interface.
type WindowIcon interface {
	RGBA() []byte
	Width() uint32
	Height() uint32
}

func missingIcon(icon WindowIcon) bool {
	return icon == nil || (reflect.ValueOf(icon).Kind() == reflect.Pointer && reflect.ValueOf(icon).IsNil())
}

// SnapshotWindowIcon keeps a copy for a deferred builder edit. Validation
// of image dimensions remains the responsibility of the native runtime.
func SnapshotWindowIcon(icon WindowIcon) (image.Image, error) {
	if missingIcon(icon) {
		return image.Image{}, errors.New("window icon: missing image")
	}
	return image.NewOwned(slices.Clone(icon.RGBA()), icon.Width(), icon.Height()), nil
}

func (b *WebviewWindowBuilder) Icon(icon WindowIcon) *WebviewWindowBuilder {
	snapshot, err := SnapshotWindowIcon(icon)
	b.edits = append(b.edits, func(_ *tauri.AppHandle, w *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		if err != nil {
			return nil, err
		}
		return w.Icon(snapshot)
	})
	return b
}

func (b *WebviewWindowBuilder) Effects(config tauriutils.WindowEffectsConfig) *WebviewWindowBuilder {
	snapshot := config.Clone()
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.Effects(snapshot)
	})
}

func (w ManagedWindow) SetIcon(icon WindowIcon) error {
	snapshot, err := SnapshotWindowIcon(icon)
	if err != nil {
		return err
	}
	return w.Window.SetIcon(snapshot)
}

func (w ManagedWindow) SetOverlayIcon(icon WindowIcon) error {
	if missingIcon(icon) {
		return w.Window.SetOverlayIcon(nil)
	}
	snapshot, err := SnapshotWindowIcon(icon)
	if err != nil {
		return err
	}
	return w.Window.SetOverlayIcon(&snapshot)
}

func (w *ManagedWebviewWindow) SetIcon(icon WindowIcon) error {
	return WrapWindow(w.Window).SetIcon(icon)
}

func (w *ManagedWebviewWindow) SetOverlayIcon(icon WindowIcon) error {
	return WrapWindow(w.Window).SetOverlayIcon(icon)
}
