package ipc

import "strings"

// DocumentStartScripts returns, in order, the scripts a window installs to run at
// document start.
//
// withBridge is the full list for a window with IPC: the bridge scripts (window label,
// __GOURI_INTERNALS__, __TAURI_INTERNALS__) followed by the user init scripts. user is
// just the user init scripts, in the same order.
//
// User init scripts are installed whether or not the window has IPC, as Tauri's
// initialization scripts are: a window created with IPC disabled (or denied the bridge by
// policy) gets only the user scripts. With IPC, a policy that restricts the window to
// some origins wraps everything in one origin-checked bootstrap.
func DocumentStartScripts(policy *IPCPolicy, label string, ipcDisabled bool, withBridge, user []string) []string {
	if ipcDisabled {
		out := make([]string, 0, len(user))
		for _, s := range user {
			if strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	}
	if policy != nil {
		if origins, restricted := policy.AllowedOriginsForWindow(label); restricted {
			return []string{BuildOriginCheckedBootstrap(origins, withBridge)}
		}
	}
	return withBridge
}
