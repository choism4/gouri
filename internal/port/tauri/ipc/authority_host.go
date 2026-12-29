// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"maps"
	"slices"
	"sync"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// hostRules is not in Tauri: the policy of a Gouri application, a DocumentPolicy, knows more than names of commands.
// It has globs, names of its own for some commands of Tauri, and origins like gouri://localhost, which no pattern of
// Tauri matches. The authority that is made of such a policy has to
// read the entries in the same way, or it refuses what the policy allows and misses what it denies.
type hostRules struct {
	denyAcrossOrigins bool
	references        func(capability, command string, denied bool) []string
	covers            func(entry, cmd string) bool
	names             func(origin, page string) bool
	decides           bool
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
	a.host = hostRules{covers: covers, names: names, decides: decides}
	a.covered.forget()
}

// SourcePermissions selects the original Tauri deny semantics and supplies
// the permission names required for development messages.
func (a *RuntimeAuthority) SourcePermissions(denyAcrossOrigins bool, references func(capability, command string, denied bool) []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.host.denyAcrossOrigins = denyAcrossOrigins
	a.host.references = references
}

// describe expands repeated source permissions solely for diagnostics.
// One rule can have multiple URL contexts. Tauri lists all the contexts
// for a permission before listing the next permission's contexts.
func (a *RuntimeAuthority) describe(entries []acl.ResolvedCommand, denied bool) []acl.ResolvedCommand {
	if a.host.references == nil {
		return entries
	}
	var out []acl.ResolvedCommand
	for len(entries) > 0 {
		ref := entries[0].ReferencedBy
		n := 1
		for n < len(entries) && entries[n].ReferencedBy == ref {
			n++
		}
		group := entries[:n]
		entries = entries[n:]
		names := a.host.references(ref.Capability, ref.Permission, denied)
		if len(names) == 0 {
			out = append(out, group...)
			continue
		}
		for _, name := range names {
			for _, entry := range group {
				entry.ReferencedBy.Permission = name
				out = append(out, entry)
			}
		}
	}
	return out
}

// Replace takes the rules of other, which must not be used any more. Decoded scopes are forgotten.
func (a *RuntimeAuthority) Replace(other *RuntimeAuthority) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.covered.forget()
	a.manifests, a.rules, a.target, a.scopes, a.host = other.manifests, other.rules, other.target, other.scopes, other.host
}

// coveredCommands keeps what entries has found for a command, because it looks through all rules, on the main thread,
// for each command and each note of a page.
type coveredCommands struct {
	mu    sync.Mutex
	found [2]map[string][]acl.ResolvedCommand // of the allowed and of the denied commands
}

func (c *coveredCommands) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.found = [2]map[string][]acl.ResolvedCommand{}
}

// entries needs the lock. The caller must not change what it gets.
func (a *RuntimeAuthority) entries(denied bool, cmd string) []acl.ResolvedCommand {
	commands, kind := a.rules.AllowedCommands, 0
	if denied {
		commands, kind = a.rules.DeniedCommands, 1
	}
	if a.host.covers == nil {
		return commands[cmd]
	}
	a.covered.mu.Lock()
	defer a.covered.mu.Unlock()
	found := a.covered.found[kind]
	if out, ok := found[cmd]; ok {
		return out
	}
	var out []acl.ResolvedCommand
	for _, entry := range slices.Sorted(maps.Keys(commands)) {
		if a.host.covers(entry, cmd) {
			out = append(out, commands[entry]...)
		}
	}
	if found == nil || len(found) >= 1024 { // a page can ask for any name
		found = map[string][]acl.ResolvedCommand{}
		a.covered.found[kind] = found
	}
	found[cmd] = out
	return out
}

// applies says whether an entry is for this origin.
func (a *RuntimeAuthority) applies(c acl.ExecutionContext, o Origin) bool {
	return o.matches(c) || a.host.names != nil && o.remote != "" && c.Kind == acl.ContextRemote && a.host.names(c.URL.AsStr(), o.remote)
}
