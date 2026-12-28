package ipc

import "github.com/choism4/gouri/internal/port/semver"

// A project resolves permissions against the plugin versions it compiled.
// Leave the generated table immutable for other applications and releases.
type projectPluginPermissions struct {
	dialogQuestions bool
	storeHandles    bool
}

func projectPlugins(versions map[string]string) projectPluginPermissions {
	before := func(name string, minor, patch uint64) bool {
		v, err := semver.ParseVersion(versions[name])
		return err == nil && v.Major == 2 && (v.Minor < minor || (v.Minor == minor && v.Patch < patch))
	}
	return projectPluginPermissions{
		dialogQuestions: before("dialog", 7, 0),
		storeHandles:    before("store", 1, 0),
	}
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
	if p.storeHandles {
		switch id {
		case "store:default":
			return tauriPermissionDef{Set: []string{
				"store:allow-create-store", "store:allow-clear", "store:allow-delete", "store:allow-entries",
				"store:allow-get", "store:allow-has", "store:allow-keys", "store:allow-length", "store:allow-load",
				"store:allow-reset", "store:allow-save", "store:allow-set", "store:allow-values",
			}}, true
		case "store:allow-create-store":
			return tauriPermissionDef{Allow: []string{"plugin:store|create_store"}}, true
		case "store:deny-create-store":
			return tauriPermissionDef{Deny: []string{"plugin:store|create_store"}}, true
		}
	}
	def, ok := tauriPermissionTable[id]
	return def, ok
}
