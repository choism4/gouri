package ipc

import "github.com/choism4/gouri/internal/port/semver"

// A project resolves permissions against the plugin versions it compiled.
// Leave the generated table immutable for other applications and releases.
type projectPluginPermissions struct {
	dialogQuestions bool
}

func projectPlugins(versions map[string]string) projectPluginPermissions {
	dialog, err := semver.ParseVersion(versions["dialog"])
	return projectPluginPermissions{dialogQuestions: err == nil && dialog.Major == 2 && dialog.Minor < 7}
}

func (p projectPluginPermissions) permission(id string) (tauriPermissionDef, bool) {
	if p.dialogQuestions {
		// Before 2.7, ask and confirm were real commands with their own
		// permissions. A grant for message must not grant either of them.
		switch id {
		case "dialog:default":
			return tauriPermissionDef{Set: []string{"dialog:allow-ask", "dialog:allow-confirm", "dialog:allow-message", "dialog:allow-save", "dialog:allow-open"}}, true
		case "dialog:allow-ask":
			return tauriPermissionDef{Allow: []string{"plugin:dialog|ask"}}, true
		case "dialog:allow-confirm":
			return tauriPermissionDef{Allow: []string{"plugin:dialog|confirm"}}, true
		case "dialog:deny-ask":
			return tauriPermissionDef{Deny: []string{"plugin:dialog|ask"}}, true
		case "dialog:deny-confirm":
			return tauriPermissionDef{Deny: []string{"plugin:dialog|confirm"}}, true
		}
	}
	def, ok := tauriPermissionTable[id]
	return def, ok
}
