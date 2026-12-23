// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/web_context.rs.
//
// Upstream uses webkitgtk::WebContextImpl on GTK and a no-op unit struct
// elsewhere. Here WebContextImpl is an interface with a default no-op
// implementation so this file stays untagged and testable on every system.

package wry

// WebContextImpl is the platform backend hook for WebContext.
type WebContextImpl interface {
	SetAllowsAutomation(flag bool)
}

// noopWebContextImpl matches upstream's #[cfg(not(gtk))] WebContextImpl.
type noopWebContextImpl struct{}

func (noopWebContextImpl) SetAllowsAutomation(bool) {}

// WebContext is a context that is shared between multiple WebViews.
//
// A browser would have a context for all the normal tabs and a different context
// for all the private/incognito tabs.
//
// Warning: If a WebView is created with a WebContext, dropping WebContext causes
// WebView to lose some actions like custom protocols on Mac. Keep both alive
// while interacting with them.
type WebContext struct {
	dataDirectory   *string
	os              WebContextImpl
	customProtocols map[string]struct{}
}

// NewWebContext creates a new WebContext with a no-op platform implementation.
//
// dataDirectory sets a custom user data path (nil for the platform default).
// On Windows, webview instances with different CoreWebView2EnvironmentOptions
// must have different data directories.
func NewWebContext(dataDirectory *string) *WebContext {
	return NewWebContextWithImpl(dataDirectory, nil)
}

// NewWebContextWithImpl creates a new WebContext with the given platform
// implementation. Passing nil for impl uses the default no-op implementation.
// This constructor is a Go helper so platform packages and tests can supply
// WebContextImpl without build tags in this package.
func NewWebContextWithImpl(dataDirectory *string, impl WebContextImpl) *WebContext {
	if impl == nil {
		impl = noopWebContextImpl{}
	}
	return &WebContext{
		dataDirectory:   cloneStringPtr(dataDirectory),
		os:              impl,
		customProtocols: make(map[string]struct{}),
	}
}

// NewEphemeralWebContext creates an ephemeral WebContext with no data directory.
// Upstream cfg: gtk (pub(crate) fn new_ephemeral).
func NewEphemeralWebContext(impl WebContextImpl) *WebContext {
	if impl == nil {
		impl = noopWebContextImpl{}
	}
	return &WebContext{
		dataDirectory:   nil,
		os:              impl,
		customProtocols: make(map[string]struct{}),
	}
}

// DefaultWebContext returns WebContext::default() (NewWebContext(nil)).
func DefaultWebContext() *WebContext {
	return NewWebContext(nil)
}

// DataDirectory returns a copy of the data directory the context was created
// with, or nil when none was provided.
func (c *WebContext) DataDirectory() *string {
	if c == nil {
		return nil
	}
	return cloneStringPtr(c.dataDirectory)
}

// OS returns the platform WebContextImpl. This is a Go helper for platform
// subpackages (upstream accesses pub(crate) os directly).
func (c *WebContext) OS() WebContextImpl {
	if c == nil {
		return nil
	}
	return c.os
}

// RegisterCustomProtocol records name as registered on this context.
// Upstream cfg: Linux / DragonFly / FreeBSD / NetBSD / OpenBSD.
func (c *WebContext) RegisterCustomProtocol(name string) error {
	if c.IsCustomProtocolRegistered(name) {
		return ContextDuplicateCustomProtocolError{Name: name}
	}
	if c.customProtocols == nil {
		c.customProtocols = make(map[string]struct{})
	}
	c.customProtocols[name] = struct{}{}
	return nil
}

// IsCustomProtocolRegistered reports whether name has been registered on this context.
func (c *WebContext) IsCustomProtocolRegistered(name string) bool {
	if c == nil || c.customProtocols == nil {
		return false
	}
	_, ok := c.customProtocols[name]
	return ok
}

// SetAllowsAutomation sets whether this context allows automation.
//
// Upstream note: this is currently only enforced on Linux, and only 1 context
// may allow automation at a time.
func (c *WebContext) SetAllowsAutomation(flag bool) {
	if c == nil || c.os == nil {
		return
	}
	c.os.SetAllowsAutomation(flag)
}

func cloneStringPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}
