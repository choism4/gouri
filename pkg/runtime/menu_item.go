//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
)

// MenuEvent identifies the activated item. Item handlers run before app and
// window listeners. When IDs are shared the last registered handler wins.
type MenuEvent = tauri.MenuEvent

// MenuItemBuilder builds a native MenuItem. Each setter returns a changed copy.
type MenuItemBuilder struct {
	inner tauri.MenuItemBuilder
}

func NewMenuItemBuilder(text string) MenuItemBuilder {
	return MenuItemBuilder{inner: tauri.NewMenuItemBuilder(text)}
}

func NewMenuItemBuilderWithID(id, text string) MenuItemBuilder {
	return NewMenuItemBuilder(text).ID(id)
}

func (b MenuItemBuilder) ID(id string) MenuItemBuilder {
	b.inner = b.inner.ID(id)
	return b
}
func (b MenuItemBuilder) Enabled(enabled bool) MenuItemBuilder {
	b.inner = b.inner.Enabled(enabled)
	return b
}
func (b MenuItemBuilder) Accelerator(key string) MenuItemBuilder {
	b.inner = b.inner.Accelerator(key)
	return b
}

// Handler receives a borrowed item. Call Clone to keep it after the callback.
func (b MenuItemBuilder) Handler(fn func(*MenuItem, MenuEvent)) MenuItemBuilder {
	b.inner = b.inner.Handler(fn)
	return b
}

// Build creates an owned item. A menu keeps its own reference after Append.
func (b MenuItemBuilder) Build(owner any) (*MenuItem, error) {
	m := desktopManager(owner)
	if m == nil {
		return nil, errMenuOwner
	}
	return b.inner.Build(m)
}

// CheckMenuItemBuilder builds a native CheckMenuItem. Each setter returns a changed copy.
type CheckMenuItemBuilder struct {
	inner tauri.CheckMenuItemBuilder
}

func NewCheckMenuItemBuilder(text string) CheckMenuItemBuilder {
	return CheckMenuItemBuilder{inner: tauri.NewCheckMenuItemBuilder(text)}
}

func NewCheckMenuItemBuilderWithID(id, text string) CheckMenuItemBuilder {
	return NewCheckMenuItemBuilder(text).ID(id)
}

func (b CheckMenuItemBuilder) ID(id string) CheckMenuItemBuilder {
	b.inner = b.inner.ID(id)
	return b
}
func (b CheckMenuItemBuilder) Enabled(enabled bool) CheckMenuItemBuilder {
	b.inner = b.inner.Enabled(enabled)
	return b
}
func (b CheckMenuItemBuilder) Checked(checked bool) CheckMenuItemBuilder {
	b.inner = b.inner.Checked(checked)
	return b
}
func (b CheckMenuItemBuilder) Accelerator(key string) CheckMenuItemBuilder {
	b.inner = b.inner.Accelerator(key)
	return b
}

// Handler receives a borrowed item. Call Clone to keep it after the callback.
func (b CheckMenuItemBuilder) Handler(fn func(*CheckMenuItem, MenuEvent)) CheckMenuItemBuilder {
	b.inner = b.inner.Handler(fn)
	return b
}

// Build creates an owned item. A menu keeps its own reference after Append.
func (b CheckMenuItemBuilder) Build(owner any) (*CheckMenuItem, error) {
	m := desktopManager(owner)
	if m == nil {
		return nil, errMenuOwner
	}
	return b.inner.Build(m)
}

// IconMenuItemBuilder builds a native IconMenuItem. Each setter returns a changed copy.
type IconMenuItemBuilder struct {
	inner tauri.IconMenuItemBuilder
	err   error
}

func NewIconMenuItemBuilder(text string) IconMenuItemBuilder {
	return IconMenuItemBuilder{inner: tauri.NewIconMenuItemBuilder(text)}
}

func NewIconMenuItemBuilderWithID(id, text string) IconMenuItemBuilder {
	return NewIconMenuItemBuilder(text).ID(id)
}

func (b IconMenuItemBuilder) ID(id string) IconMenuItemBuilder {
	b.inner = b.inner.ID(id)
	return b
}
func (b IconMenuItemBuilder) Enabled(enabled bool) IconMenuItemBuilder {
	b.inner = b.inner.Enabled(enabled)
	return b
}
func (b IconMenuItemBuilder) Accelerator(key string) IconMenuItemBuilder {
	b.inner = b.inner.Accelerator(key)
	return b
}

// Handler receives a borrowed item. Call Clone to keep it after the callback.
func (b IconMenuItemBuilder) Handler(fn func(*IconMenuItem, MenuEvent)) IconMenuItemBuilder {
	b.inner = b.inner.Handler(fn)
	return b
}

// Icon uses an RGBA image instead of a native icon.
func (b IconMenuItemBuilder) Icon(icon *Image) IconMenuItemBuilder {
	if icon == nil {
		b.err = errors.New("menu: missing icon")
		return b
	}
	b.inner = b.inner.Icon(icon.native)
	b.err = nil
	return b
}

// NativeIcon uses a Tauri NativeIcon name such as "Add" on macOS.
func (b IconMenuItemBuilder) NativeIcon(name string) IconMenuItemBuilder {
	var icon tauri.NativeIcon
	icon, b.err = desktopadapter.ParseNativeIcon(name)
	if b.err == nil {
		b.inner = b.inner.NativeIcon(icon)
	}
	return b
}

// Build creates an owned item. A menu keeps its own reference after Append.
func (b IconMenuItemBuilder) Build(owner any) (*IconMenuItem, error) {
	if b.err != nil {
		return nil, b.err
	}
	m := desktopManager(owner)
	if m == nil {
		return nil, errMenuOwner
	}
	return b.inner.Build(m)
}
