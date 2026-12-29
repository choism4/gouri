// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/capability_builder.rs.
//
// Departures per port/ARCHITECTURE.md (Panics rule):
//   - RawRuntimeCapability.Build returns an error instead of panicking with
//     "invalid capability".
//   - CapabilityBuilder.Permission and PermissionScoped return an error instead
//     of panicking with "invalid permission identifier '{permission}'" or
//     "failed to serialize scope". On error, the builder is left unchanged.

package ipc

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// RuntimeCapability mirrors crate::ipc::RuntimeCapability.
type RuntimeCapability interface {
	Build() (acl.CapabilityFile, error)
}

// RawRuntimeCapability mirrors impl<T: AsRef<str>> RuntimeCapability for T.
type RawRuntimeCapability string

// Build parses the capability string using acl.ParseCapabilityFileFromStr.
// Departure: returns an error instead of panicking on invalid input.
func (r RawRuntimeCapability) Build() (acl.CapabilityFile, error) {
	cf, err := acl.ParseCapabilityFileFromStr(string(r), acl.DocumentTOMLParser{})
	if err != nil {
		return acl.CapabilityFile{}, fmt.Errorf("invalid capability: %w", err)
	}
	return cf, nil
}

// CapabilityBuilder mirrors crate::ipc::CapabilityBuilder.
type CapabilityBuilder struct {
	cap acl.Capability
}

// NewCapabilityBuilder mirrors CapabilityBuilder::new.
func NewCapabilityBuilder(identifier string) *CapabilityBuilder {
	return &CapabilityBuilder{
		cap: acl.Capability{
			Identifier:  identifier,
			Description: "",
			Remote:      nil,
			Local:       true,
			Windows:     []string{},
			Webviews:    []string{},
			Permissions: []acl.PermissionEntry{},
			Platforms:   nil,
		},
	}
}

// Remote mirrors CapabilityBuilder::remote.
func (b *CapabilityBuilder) Remote(url string) *CapabilityBuilder {
	if b.cap.Remote == nil {
		b.cap.Remote = &acl.CapabilityRemote{URLs: []string{}}
	}
	b.cap.Remote.URLs = append(b.cap.Remote.URLs, url)
	return b
}

// Local mirrors CapabilityBuilder::local.
func (b *CapabilityBuilder) Local(local bool) *CapabilityBuilder {
	b.cap.Local = local
	return b
}

// Window mirrors CapabilityBuilder::window.
func (b *CapabilityBuilder) Window(window string) *CapabilityBuilder {
	b.cap.Windows = append(b.cap.Windows, window)
	return b
}

// Windows mirrors CapabilityBuilder::windows.
func (b *CapabilityBuilder) Windows(windows []string) *CapabilityBuilder {
	b.cap.Windows = append(b.cap.Windows, windows...)
	return b
}

// Webview mirrors CapabilityBuilder::webview.
func (b *CapabilityBuilder) Webview(webview string) *CapabilityBuilder {
	b.cap.Webviews = append(b.cap.Webviews, webview)
	return b
}

// Webviews mirrors CapabilityBuilder::webviews.
func (b *CapabilityBuilder) Webviews(webviews []string) *CapabilityBuilder {
	b.cap.Webviews = append(b.cap.Webviews, webviews...)
	return b
}

// Permission mirrors CapabilityBuilder::permission.
// Departure: returns an error instead of panicking on invalid permission identifier.
func (b *CapabilityBuilder) Permission(permission string) (*CapabilityBuilder, error) {
	id, err := acl.ParseIdentifier(permission)
	if err != nil {
		return b, fmt.Errorf("invalid permission identifier '%s': %w", permission, err)
	}
	b.cap.Permissions = append(b.cap.Permissions, acl.PermissionEntry{
		Extended:   false,
		Identifier: id,
	})
	return b, nil
}

// PermissionScoped mirrors CapabilityBuilder::permission_scoped.
// Both Allow and Deny are always non-nil slices (matching Some(Vec::new()) in Rust).
// Departure: returns an error instead of panicking on invalid permission identifier
// or scope serialization failure.
func (b *CapabilityBuilder) PermissionScoped(permission string, allowed []any, denied []any) (*CapabilityBuilder, error) {
	id, err := acl.ParseIdentifier(permission)
	if err != nil {
		return b, fmt.Errorf("invalid permission identifier '%s': %w", permission, err)
	}

	allowScope := make([]acl.Value, 0, len(allowed))
	for _, a := range allowed {
		val, err := anyToACLValue(a)
		if err != nil {
			return b, fmt.Errorf("failed to serialize scope: %w", err)
		}
		allowScope = append(allowScope, val)
	}

	denyScope := make([]acl.Value, 0, len(denied))
	for _, d := range denied {
		val, err := anyToACLValue(d)
		if err != nil {
			return b, fmt.Errorf("failed to serialize scope: %w", err)
		}
		denyScope = append(denyScope, val)
	}

	b.cap.Permissions = append(b.cap.Permissions, acl.PermissionEntry{
		Extended:   true,
		Identifier: id,
		Scope: acl.Scopes{
			Allow: &allowScope,
			Deny:  &denyScope,
		},
	})
	return b, nil
}

func anyToACLValue(v any) (acl.Value, error) {
	s, err := marshalSerdeCompatible(v)
	if err != nil {
		return acl.Value{}, err
	}
	var out acl.Value
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return acl.Value{}, err
	}
	return out, nil
}

// Platform mirrors CapabilityBuilder::platform.
func (b *CapabilityBuilder) Platform(platform acl.Target) *CapabilityBuilder {
	if b.cap.Platforms == nil {
		list := []acl.Target{}
		b.cap.Platforms = &list
	}
	*b.cap.Platforms = append(*b.cap.Platforms, platform)
	return b
}

// Platforms mirrors CapabilityBuilder::platforms.
func (b *CapabilityBuilder) Platforms(platforms []acl.Target) *CapabilityBuilder {
	if b.cap.Platforms == nil {
		list := []acl.Target{}
		b.cap.Platforms = &list
	}
	*b.cap.Platforms = append(*b.cap.Platforms, platforms...)
	return b
}

// Build returns a snapshot. Rust consumes the builder, while Go permits
// later changes to both the builder and previously returned files.
func (b *CapabilityBuilder) Build() (acl.CapabilityFile, error) {
	c := b.cap
	c.Windows = slices.Clone(c.Windows)
	c.Webviews = slices.Clone(c.Webviews)
	if c.Remote != nil {
		c.Remote = &acl.CapabilityRemote{URLs: slices.Clone(c.Remote.URLs)}
	}
	if c.Platforms != nil {
		platforms := slices.Clone(*c.Platforms)
		c.Platforms = &platforms
	}
	c.Permissions = slices.Clone(c.Permissions)
	for i := range c.Permissions {
		scope := &c.Permissions[i].Scope
		scope.Allow = cloneScope(scope.Allow)
		scope.Deny = cloneScope(scope.Deny)
	}
	return acl.CapabilityFile{Kind: acl.CapabilityFileSingle, Capability: c}, nil
}

func cloneScope(in *[]acl.Value) *[]acl.Value {
	if in == nil {
		return nil
	}
	out := slices.Clone(*in)
	for i, v := range out {
		out[i] = cloneScopeValue(v)
	}
	return &out
}

func cloneScopeValue(v acl.Value) acl.Value {
	v.List = slices.Clone(v.List)
	for i, item := range v.List {
		v.List[i] = cloneScopeValue(item)
	}
	v.Map = maps.Clone(v.Map)
	for k, item := range v.Map {
		v.Map[k] = cloneScopeValue(item)
	}
	return v
}
