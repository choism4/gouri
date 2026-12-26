// Package csp keeps the content policies of applications working that were written for the transport of Gouri 0.5.
package csp

import (
	"slices"
	"strings"
)

// commands are the addresses of the commands, as Tauri's guide has them for a content policy.
var commands = []string{"ipc:", "http://ipc.localhost"}

// AllowCommands adds the addresses of the commands to a policy that lets the page connect to gouri:, where the commands
// were before. Without them the page still gets its answers, but in messages, which is slower and turns bytes into
// numbers. Every other policy is as it was.
func AllowCommands(policy string) string {
	directives := strings.Split(policy, ";")
	find := func(name string) (int, []string) {
		for i, d := range directives {
			if f := strings.Fields(d); len(f) > 0 && strings.EqualFold(f[0], name) {
				return i, f[1:]
			}
		}
		return -1, nil
	}
	at, sources := find("connect-src")
	if at < 0 {
		_, sources = find("default-src")
	}
	has := func(source string) bool {
		return slices.ContainsFunc(sources, func(s string) bool { return strings.EqualFold(s, source) })
	}
	if !has("gouri:") || has(commands[0]) {
		return policy
	}
	connect := "connect-src " + strings.Join(slices.Concat(sources, commands), " ")
	if at < 0 {
		return strings.TrimRight(policy, "; ") + "; " + connect
	}
	directives[at] = connect
	if at > 0 {
		directives[at] = " " + connect
	}
	return strings.Join(directives, ";")
}
