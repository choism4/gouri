//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// ResolvedScope keeps a plugin's global rules separate from the rules
// attached to a particular command. Both are owned snapshots.
type ResolvedScope[T any] struct {
	GlobalScope  tauricmd.Scope[T]
	CommandScope tauricmd.Scope[T]
}

// ResolveCommandScope queries the current URL, window and webview of a
// Webview or WebviewWindow. Use the bare plugin and command names, e.g.
// "window", "title". No access returns (nil, nil). An allowed command
// without scoped entries returns a non-nil result with empty lists.
//
// Apply the resource rules in your plugin. To read the permissions of a
// running invocation, use tauricmd.CommandScopeFromContext instead.
func ResolveCommandScope[T any](source any, plugin, command string) (*ResolvedScope[T], error) {
	var view *tauri.Webview
	switch v := desktopManager(source).(type) {
	case commandWebview:
		view = v.Webview
	case *desktopadapter.ManagedWebview:
		view = v.Webview
	case *desktopadapter.ManagedWebviewWindow:
		if v.WebviewWindow != nil {
			view = v.WebviewWindow.Webview
		}
	case *tauri.Webview:
		view = v
	case *tauri.WebviewWindow:
		view = v.Webview
	}
	if view == nil {
		return nil, errors.New("resolve command scope: expected a webview or webview window")
	}
	raw, err := tauri.ResolveWebviewCommandScope(view, plugin, command, func(value acl.Value) (scopeJSON[T], error) {
		return value.MarshalJSON()
	})
	if err != nil || raw == nil {
		return nil, err
	}
	cmd, err := scopeSnapshot(raw.CommandScope.ScopeValue)
	if err != nil {
		return nil, err
	}
	global, err := scopeSnapshot(raw.GlobalScope.ScopeValue)
	if err != nil {
		return nil, err
	}
	return &ResolvedScope[T]{CommandScope: cmd, GlobalScope: global}, nil
}

// Keep the authority's per-type cache separate for each T, but only store
// encoded values there. Custom JSON decoding runs after the authority lock
// is released, and callers can safely edit nested slices and maps.
type scopeJSON[T any] []byte

func scopeSnapshot[T any](raw ipc.ScopeValue[scopeJSON[T]]) (tauricmd.Scope[T], error) {
	var out tauricmd.Scope[T]
	for _, part := range []struct {
		items []*scopeJSON[T]
		dst   *[]T
	}{{raw.Allows(), &out.Allow}, {raw.Denies(), &out.Deny}} {
		values := make([]T, len(part.items))
		for i, data := range part.items {
			decoder := json.NewDecoder(bytes.NewReader(*data))
			decoder.UseNumber()
			if err := decoder.Decode(&values[i]); err != nil {
				return tauricmd.Scope[T]{}, fmt.Errorf("error deserializing scope: %w", err)
			}
		}
		*part.dst = values
	}
	return out, nil
}
