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
// policy) gets only the user scripts, minus BridgeScript() (and TauriInternalsScript())
// when an app installed the bridge that way. With IPC, a policy that restricts the window to
// some origins wraps everything in one origin-checked bootstrap.
func DocumentStartScripts(policy *IPCPolicy, label string, ipcDisabled bool, withBridge, user []string) []string {
	label = normalizeWindowLabel(label)
	return WebviewStartScripts(policy, label, label, ipcDisabled, withBridge, user)
}

// WebviewStartScripts also considers grants addressed to the child view.
func WebviewStartScripts(policy *IPCPolicy, label, view string, ipcDisabled bool, withBridge, user []string) []string {
	if ipcDisabled {
		// Apps install the bridge itself as a user init script
		// (WithInitScript(BridgeScript())). It is IPC, not user code: without IPC it
		// would still define __GOURI__, __GOURI_INTERNALS__, __TAURI_INTERNALS__ and
		// isTauri, advertising an IPC surface the window does not have.
		bridge, tauriInternals := BridgeScript(), TauriInternalsScript()
		out := make([]string, 0, len(user))
		for _, s := range user {
			if strings.TrimSpace(s) == "" || s == bridge || s == tauriInternals {
				continue
			}
			out = append(out, s)
		}
		return out
	}
	if policy != nil {
		if origins, restricted := policy.allowedOriginsForWebview(label, view); restricted {
			return []string{BuildOriginCheckedBootstrap(origins, withBridge)}
		}
	}
	return withBridge
}
