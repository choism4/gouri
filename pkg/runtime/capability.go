//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// RuntimeCapability represents an application-defined capability. Use a
// RawCapability for JSON or TOML, or construct one with NewCapabilityBuilder.
type RuntimeCapability interface {
	nativeCapability() (ipc.RuntimeCapability, error)
}

// RawCapability is a trusted capability file supplied by the application.
type RawCapability string

func (r RawCapability) nativeCapability() (ipc.RuntimeCapability, error) {
	return ipc.RawRuntimeCapability(r), nil
}

// CapabilityPlatform selects a target using Tauri's platform names.
type CapabilityPlatform = acl.Target

const (
	PlatformLinux   CapabilityPlatform = acl.TargetLinux
	PlatformWindows CapabilityPlatform = acl.TargetWindows
	PlatformMacOS   CapabilityPlatform = acl.TargetMacOS
	PlatformAndroid CapabilityPlatform = acl.TargetAndroid
	PlatformIOS     CapabilityPlatform = acl.TargetIOS
)

// CapabilityBuilder constructs a local capability. A failed permission or
// scope conversion makes the entire addition fail. No partial grant is made.
type CapabilityBuilder struct {
	native *ipc.CapabilityBuilder
	err    error
}

// NewCapabilityBuilder starts a local capability with no selected windows,
// webviews or permissions.
func NewCapabilityBuilder(identifier string) *CapabilityBuilder {
	return &CapabilityBuilder{native: ipc.NewCapabilityBuilder(identifier)}
}

func (b *CapabilityBuilder) nativeCapability() (ipc.RuntimeCapability, error) {
	if b == nil || b.native == nil {
		return nil, errors.New("capability: missing builder")
	}
	return b.native, b.err
}

// Local sets whether the capability applies to local documents.
func (b *CapabilityBuilder) Local(local bool) *CapabilityBuilder { b.native.Local(local); return b }

// Remote appends one remote URL pattern.
func (b *CapabilityBuilder) Remote(pattern string) *CapabilityBuilder {
	b.native.Remote(pattern)
	return b
}

// Window appends a window label or glob pattern.
func (b *CapabilityBuilder) Window(label string) *CapabilityBuilder { b.native.Window(label); return b }

// Windows appends window labels or glob patterns.
func (b *CapabilityBuilder) Windows(labels []string) *CapabilityBuilder {
	b.native.Windows(labels)
	return b
}

// Webview appends a webview label or glob pattern.
func (b *CapabilityBuilder) Webview(label string) *CapabilityBuilder {
	b.native.Webview(label)
	return b
}

// Webviews appends webview labels or glob patterns.
func (b *CapabilityBuilder) Webviews(labels []string) *CapabilityBuilder {
	b.native.Webviews(labels)
	return b
}

// Platform appends one target to the platform filter.
func (b *CapabilityBuilder) Platform(target CapabilityPlatform) *CapabilityBuilder {
	b.native.Platform(target)
	return b
}

// Platforms appends targets. An explicitly empty filter matches no platform.
func (b *CapabilityBuilder) Platforms(targets []CapabilityPlatform) *CapabilityBuilder {
	b.native.Platforms(targets)
	return b
}

// Permission appends an unscoped permission identifier.
func (b *CapabilityBuilder) Permission(name string) *CapabilityBuilder {
	if b.err == nil {
		_, b.err = b.native.Permission(name)
	}
	return b
}

// PermissionScoped appends one permission and its allow and deny values.
func (b *CapabilityBuilder) PermissionScoped(name string, allow, deny []any) *CapabilityBuilder {
	if b.err == nil {
		_, b.err = b.native.PermissionScoped(name, allow, deny)
	}
	return b
}

// AddCapabilityFor adds an application-defined capability from a desktop
// app, window or webview handle. Never accept a capability from the page.
func AddCapabilityFor(source any, capability RuntimeCapability) error {
	app, err := AppHandleFor(source)
	if err != nil {
		return err
	}
	return app.AddCapability(capability)
}

func (a appHandle) AddCapability(capability RuntimeCapability) error {
	if capability == nil {
		return errors.New("capability: missing definition")
	}
	b, err := capability.nativeCapability()
	if err != nil {
		return err
	}
	return a.AppHandle.AddCapability(b)
}
