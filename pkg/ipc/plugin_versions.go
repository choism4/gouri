package ipc

import (
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
)

// TauriProjectPermissions returns the definitions for a source build's
// development diagnostics. Callers can safely modify this snapshot.
func TauriProjectPermissions(crateVersion string, versions map[string]string) map[string]TauriPermissionDef {
	minor := sourceCoreMinor(crateVersion)
	plugins := projectPlugins(versions)
	out := make(map[string]TauriPermissionDef, len(tauriPermissionTable))
	add := func(id string) {
		if plugins.absent[id] {
			return
		}
		def, ok := plugins.permission(id)
		if !ok || strings.HasPrefix(id, "core:") && !availableInCore(def, minor) {
			return
		}
		out[id] = copyPermissionDef(def)
	}
	for id := range tauriPermissionTable {
		add(id)
	}
	// The 2.0 store handle command has since been removed.
	if plugins.storeHandles {
		add("store:allow-create-store")
		add("store:deny-create-store")
	}
	return out
}

// A project resolves permissions against the plugin versions it compiled.
// Leave the generated table immutable for other applications and releases.
type projectPluginPermissions struct {
	dialogQuestions bool
	storeHandles    bool
	fsInitial       bool
	fsAppCommands   bool
	fsWriteCommands bool
	absent          map[string]bool
}

func projectPlugins(versions map[string]string) projectPluginPermissions {
	before := func(name string, minor, patch uint64) bool {
		v, err := semver.ParseVersion(versions[name])
		return err == nil && v.Major == 2 && (v.Minor < minor || (v.Minor == minor && v.Patch < patch))
	}
	p := projectPluginPermissions{
		dialogQuestions: before("dialog", 7, 0),
		storeHandles:    before("store", 1, 0),
		fsInitial:       before("fs", 1, 0),
		fsAppCommands:   before("fs", 5, 2),
		fsWriteCommands: before("fs", 7, 1),
	}
	// Cargo compiles each permission manifest from that release's command
	// list. An explicit reference to a known but absent identifier must
	// not fall through to the third-party allow-<command> convention.
	omit := func(plugin string, commands ...string) {
		if p.absent == nil {
			p.absent = make(map[string]bool)
		}
		for _, cmd := range commands {
			p.absent[plugin+":allow-"+cmd] = true
			p.absent[plugin+":deny-"+cmd] = true
		}
	}
	if before("clipboard-manager", 5, 0) {
		omit("clipboard-manager", "write-secret")
	}
	if p.fsInitial {
		omit("fs", "size")
	}
	if before("fs", 5, 0) {
		omit("fs", "start-accessing-security-scoped-resource", "stop-accessing-security-scoped-resource")
	}
	if before("http", 5, 5) {
		omit("http", "fetch-cancel-body")
	}
	if before("notification", 5, 0) {
		omit("notification", "remove-listener")
	}
	if before("positioner", 1, 0) {
		omit("positioner", "move-window-constrained")
		if before("positioner", 0, 2) {
			p.absent["positioner:deny-set-tray-icon-state"] = true
		}
	}
	if p.storeHandles {
		omit("store", "get-store", "reload")
	} else if v, err := semver.ParseVersion(versions["store"]); err == nil && v.Major == 2 {
		omit("store", "create-store")
	}
	return p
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
	if p.absent["positioner:allow-move-window-constrained"] && id == "positioner:default" {
		// The published 2.0.x set references an undefined permission.
		// A project using explicit allow-* entries is still valid.
		return tauriPermissionDef{Set: []string{"positioner:allow-move-window", "positioner:set-tray-icon-state"}}, true
	}
	// Older fs manifests placed commands directly in these permissions.
	// In particular, expanding write-files through the newer allow-write-file
	// set would grant open. The two scope names were literal commands.
	if p.fsInitial {
		switch id {
		case "fs:allow-write-file":
			return fsCommands("write_file"), true
		case "fs:allow-read-text-file-lines":
			return fsCommands("read_text_file_lines"), true
		case "fs:read-meta":
			return fsCommands("read_dir", "stat", "lstat", "fstat", "exists"), true
		}
	}
	if p.fsAppCommands {
		switch id {
		case "fs:create-app-specific-dirs":
			return fsCommands("mkdir", "scope-app-index"), true
		case "fs:read-app-specific-dirs-recursive":
			return fsCommands("read_dir", "read_file", "read_text_file", "read_text_file_lines", "read_text_file_lines_next", "exists", "scope-app-recursive"), true
		}
	}
	if p.fsWriteCommands && (id == "fs:write-all" || id == "fs:write-files") {
		cmds := []string{"mkdir", "create", "copy_file", "remove", "rename", "truncate", "ftruncate", "write", "write_file", "write_text_file"}
		if id == "fs:write-files" {
			cmds = cmds[1:]
		}
		return fsCommands(cmds...), true
	}
	def, ok := tauriPermissionTable[id]
	return def, ok
}

func fsCommands(commands ...string) tauriPermissionDef {
	for i, name := range commands {
		commands[i] = "plugin:fs|" + name
	}
	return tauriPermissionDef{Allow: commands}
}
