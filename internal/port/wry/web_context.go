// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/web_context.rs.
//
// Upstream uses webkitgtk::WebContextImpl on GTK and a no-op unit struct
// elsewhere. Construction goes through WebContextFactory so the Linux slice
// supplies both real persistent and ephemeral GTK contexts, and an ephemeral
// context can only come from factory.NewEphemeral() (never an arbitrary
// existing WebContextImpl).

package wry

import "sync"

// WebContextImpl is the platform backend hook for WebContext.
type WebContextImpl interface {
	SetAllowsAutomation(flag bool)
}

// WebContextFactory constructs platform WebContextImpl instances for
// WebContext.
type WebContextFactory interface {
	New(dataDirectory *string) WebContextImpl
	NewEphemeral() WebContextImpl
}

// noopWebContextImpl matches upstream's #[cfg(not(gtk))] WebContextImpl.
type noopWebContextImpl struct{}

func (noopWebContextImpl) SetAllowsAutomation(bool) {}

type noopWebContextFactory struct{}

func (noopWebContextFactory) New(*string) WebContextImpl   { return noopWebContextImpl{} }
func (noopWebContextFactory) NewEphemeral() WebContextImpl { return noopWebContextImpl{} }

var (
	webContextFactoryMu sync.RWMutex
	webContextFactory   WebContextFactory = noopWebContextFactory{}
)

// SetWebContextFactory installs the platform WebContextFactory used by
// NewWebContext, NewEphemeralWebContext, and DefaultWebContext. Passing nil
// restores the default no-op factory.
func SetWebContextFactory(f WebContextFactory) {
	webContextFactoryMu.Lock()
	if f == nil {
		webContextFactory = noopWebContextFactory{}
	} else {
		webContextFactory = f
	}
	webContextFactoryMu.Unlock()
}

func currentWebContextFactory() WebContextFactory {
	webContextFactoryMu.RLock()
	f := webContextFactory
	webContextFactoryMu.RUnlock()
	return f
}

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

// NewWebContext creates a new WebContext via the registered WebContextFactory.
//
// dataDirectory sets a custom user data path (nil for the platform default).
// On Windows, webview instances with different CoreWebView2EnvironmentOptions
// must have different data directories.
func NewWebContext(dataDirectory *string) *WebContext {
	return NewWebContextWithFactory(dataDirectory, currentWebContextFactory())
}

// NewWebContextWithFactory creates a new WebContext using f (defaulting to the
// no-op factory when f is nil).
func NewWebContextWithFactory(dataDirectory *string, f WebContextFactory) *WebContext {
	if f == nil {
		f = noopWebContextFactory{}
	}
	dir := cloneStringPtr(dataDirectory)
	return &WebContext{
		dataDirectory:   dir,
		os:              f.New(cloneStringPtr(dir)),
		customProtocols: make(map[string]struct{}),
	}
}

// NewEphemeralWebContext creates an ephemeral WebContext via the registered
// WebContextFactory. Upstream cfg: gtk (pub(crate) fn new_ephemeral).
func NewEphemeralWebContext() *WebContext {
	return NewEphemeralWebContextWithFactory(currentWebContextFactory())
}

// NewEphemeralWebContextWithFactory creates an ephemeral WebContext using
// f.NewEphemeral() (defaulting to the no-op factory when f is nil). It does
// not accept an arbitrary existing WebContextImpl.
func NewEphemeralWebContextWithFactory(f WebContextFactory) *WebContext {
	if f == nil {
		f = noopWebContextFactory{}
	}
	return &WebContext{
		dataDirectory:   nil,
		os:              f.NewEphemeral(),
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
