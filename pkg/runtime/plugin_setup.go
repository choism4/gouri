//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// PluginUnit represents the default configuration type () of a Tauri
// plugin. An absent plugin config is null. An object, even {}, is not ().
type PluginUnit struct{}

func (*PluginUnit) UnmarshalTauriValue(input tauricmd.Value) error {
	if input.Value != nil {
		return ipc.InvalidType(input.Value, "unit")
	}
	return nil
}
func (PluginUnit) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

// PluginAPI is the typed configuration and application handle supplied to
// a Tauri plugin's setup hook. Each registration gets a fresh configuration.
type PluginAPI[C any] struct{ native *tauri.PluginAPI[C] }

// App returns the same application passed to the setup callback.
func (p *PluginAPI[C]) App() AppHandle { return appHandle{p.native.App()} }

// Config borrows the plugin's decoded configuration.
func (p *PluginAPI[C]) Config() *C { return p.native.Config() }

// PluginSetup installs a typed setup hook. It replaces any earlier setup
// hook on b. The runtime decodes plugins.<name> before calling fn. A
// decoding error prevents registration and leaves the old plugin active.
// Use PluginBuilder.Setup for a callback that needs raw JSON.
func PluginSetup[C any](b *PluginBuilder, fn func(AppHandle, *PluginAPI[C]) error) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(tauri.PluginSetup(b.inner, func(h *tauri.AppHandle, api *tauri.PluginAPI[C]) (err error) {
		defer func() {
			if recover() != nil {
				err = fmt.Errorf("plugin setup panicked")
			}
		}()
		return fn(appHandle{h}, &PluginAPI[C]{native: api})
	}))
}

// PluginScope returns the plugin's global allow and deny lists. Like
// Tauri's PluginApi::scope, the global scope cache is keyed by type. Use
// distinct named types for different plugins. The caller owns the result.
func PluginScope[T, C any](p *PluginAPI[C]) (tauricmd.Scope[T], error) {
	if p == nil || p.native == nil || p.native.App() == nil {
		return tauricmd.Scope[T]{}, errors.New("plugin scope: expected an initialized plugin")
	}
	raw, err := tauri.PluginScope(p.native.PluginHandle, func(value acl.Value) (scopeJSON[T], error) { return value.MarshalJSON() })
	if err != nil {
		return tauricmd.Scope[T]{}, err
	}
	return scopeSnapshot(raw)
}
