// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"context"
	"fmt"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

type commandScopeKeys struct{}

// WithResolvedScopes forwards only the IDs from the already authorized
// request. Never resolve against a later URL or window with the same name.
func WithResolvedScopes(ctx context.Context, entries []acl.ResolvedCommand) context.Context {
	var ids []acl.ScopeKey
	for _, c := range entries {
		if c.ScopeID != nil {
			ids = append(ids, *c.ScopeID)
		}
	}
	if len(ids) == 0 {
		return ctx
	}
	return context.WithValue(ctx, commandScopeKeys{}, ids)
}

// CommandScopeValues returns a private copy for an application-defined
// decoder. Run the decoder after releasing the authority lock.
func (a *RuntimeAuthority) CommandScopeValues(ctx context.Context) (acl.ResolvedScope, error) {
	var out acl.ResolvedScope
	ids, _ := ctx.Value(commandScopeKeys{}).([]acl.ScopeKey)
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, id := range ids {
		scope, ok := a.rules.CommandScope[id]
		if !ok {
			return acl.ResolvedScope{}, fmt.Errorf("missing command scope for key %d", id)
		}
		out.Allow = append(out.Allow, cloneValues(scope.Allow)...)
		out.Deny = append(out.Deny, cloneValues(scope.Deny)...)
	}
	return out, nil
}

// GlobalScopeValues keeps app permissions separate from plugin permissions
// even if both Go handlers use the same data type for their scope objects.
func (a *RuntimeAuthority) GlobalScopeValues(plugin string) acl.ResolvedScope {
	if plugin == "" {
		plugin = acl.AppACLKey
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	s := a.rules.GlobalScope[plugin]
	return acl.ResolvedScope{Allow: cloneValues(s.Allow), Deny: cloneValues(s.Deny)}
}
