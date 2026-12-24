// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"maps"
	"slices"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// hostRules is not in Tauri: the policy of a Gouri application, a DocumentPolicy, knows more than names of commands.
// It has globs, names of its own for some commands of Tauri, and origins like gouri://localhost, which no pattern of
// Tauri matches. The authority that is made of such a policy has to
// read the entries in the same way, or it refuses what the policy allows and misses what it denies.
type hostRules struct {
	covers  func(entry, cmd string) bool
	names   func(origin, page string) bool
	decides bool
}

// hostAccess is ResolveAccess for a command that the DocumentPolicy has allowed. A rule of
// Gouri can name the address of the application's own page, which is local for Tauri and in no list of addresses.
func (a *RuntimeAuthority) hostAccess(cmd, window, webview string, o Origin, page string) []acl.ResolvedCommand {
	if entries := a.ResolveAccess(cmd, window, webview, o); entries != nil {
		return entries
	}
	a.mu.RLock()
	denied, decides := a.isDenied(cmd, o), a.host.decides
	a.mu.RUnlock()
	if o.local && !denied {
		if entries := a.ResolveAccess(cmd, window, webview, Origin{remote: page}); entries != nil {
			return entries
		}
	}
	if !decides || denied {
		return nil
	}
	return []acl.ResolvedCommand{{Context: acl.LocalContext(), ReferencedBy: acl.ResolvedCommandReference{Capability: "host"}}}
}

// ReadLikeHost makes covers say which entries apply to a command, and names which origins to a page.
// With decides there are no entries, and what the DocumentPolicy allows is allowed. ResolveAccess, which does not know that decision, still refuses everything.
func (a *RuntimeAuthority) ReadLikeHost(covers func(entry, cmd string) bool, names func(origin, page string) bool, decides bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.host = hostRules{covers, names, decides}
}

// Replace takes the rules of other, which must not be used any more. Decoded scopes are forgotten.
func (a *RuntimeAuthority) Replace(other *RuntimeAuthority) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.manifests, a.rules, a.target, a.scopes, a.host = other.manifests, other.rules, other.target, other.scopes, other.host
}

// entries needs the lock.
func (a *RuntimeAuthority) entries(commands map[string][]acl.ResolvedCommand, cmd string) []acl.ResolvedCommand {
	if a.host.covers == nil {
		return commands[cmd]
	}
	var out []acl.ResolvedCommand
	for _, entry := range slices.Sorted(maps.Keys(commands)) {
		if a.host.covers(entry, cmd) {
			out = append(out, commands[entry]...)
		}
	}
	return out
}

// applies says whether an entry is for this origin.
func (a *RuntimeAuthority) applies(c acl.ExecutionContext, o Origin) bool {
	return o.matches(c) || a.host.names != nil && o.remote != "" && c.Kind == acl.ContextRemote && a.host.names(c.URL.AsStr(), o.remote)
}
