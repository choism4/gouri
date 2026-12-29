package tauricmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/ipc"
)

// Scope contains owned copies of the allow and deny lists from Tauri's
// resolved permissions. A handler must still apply its resource policy.
type Scope[T any] struct {
	Allow []T
	Deny  []T
}

// Matches follows CommandScope::matches. A matching deny always wins.
// An empty allow list imposes no additional restriction.
func (s Scope[T]) Matches(match func(T) bool) bool {
	return match != nil && !slices.ContainsFunc(s.Deny, match) && (len(s.Allow) == 0 || slices.ContainsFunc(s.Allow, match))
}

func scopeAuthority(ctx context.Context) (*port.RuntimeAuthority, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if doc, ok := ipc.ChannelSenderFromContext(ctx).(interface {
		CommandWebview() (*tauri.Webview, error)
	}); ok {
		view, err := doc.CommandWebview()
		if err != nil {
			return nil, err
		}
		if view != nil && view.AppHandle() != nil {
			if a := view.AppHandle().Authority(); a != nil {
				return a, nil
			}
		}
	}
	return nil, errors.New("scope requires an authorized desktop command")
}

// CommandScopeFromContext returns the command-specific objects attached to
// this invocation. Payload fields and global permissions do not supply them.
func CommandScopeFromContext[T any](ctx context.Context) (Scope[T], error) {
	a, err := scopeAuthority(ctx)
	if err != nil {
		return Scope[T]{}, err
	}
	raw, err := a.CommandScopeValues(ctx)
	if err != nil {
		return Scope[T]{}, err
	}
	return decodeScope[T](raw)
}

// GlobalScopeFromContext resolves a scope-only permission. Use "" for the
// application, including commands defined by the app for an inline plugin.
// A command defined by a tauri-plugin-xxx crate uses "xxx".
func GlobalScopeFromContext[T any](ctx context.Context, plugin string) (Scope[T], error) {
	a, err := scopeAuthority(ctx)
	if err != nil {
		return Scope[T]{}, err
	}
	return decodeScope[T](a.GlobalScopeValues(plugin))
}

func decodeScope[T any](s acl.ResolvedScope) (Scope[T], error) {
	decode := func(input []acl.Value) ([]T, error) {
		items := make([]T, len(input))
		for i, item := range input {
			data, err := item.MarshalJSON()
			if err != nil {
				return nil, err
			}
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.UseNumber()
			if err = dec.Decode(&items[i]); err != nil {
				return nil, fmt.Errorf("error deserializing scope: %w", err)
			}
		}
		return items, nil
	}
	allow, err := decode(s.Allow)
	if err != nil {
		return Scope[T]{}, err
	}
	deny, err := decode(s.Deny)
	if err != nil {
		return Scope[T]{}, err
	}
	return Scope[T]{Allow: allow, Deny: deny}, nil
}
