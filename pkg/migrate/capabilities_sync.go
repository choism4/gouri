package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/appacl"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// capabilitiesKeepFile keeps <outDir>/capabilities embeddable (go:embed all:)
// even when the Tauri project defines no capability files.
const capabilitiesKeepFile = ".gitkeep"

// tauri1Capability gives a migrated Tauri 1 project the core commands, which
// Tauri 1 did not restrict.
const tauri1Capability = `{
  "identifier": "default",
  "description": "Written by gouri migrate: Tauri 1 has no capabilities. Add the plugin permissions the application needs.",
  "windows": ["*"],
  "permissions": [
    "core:default"
  ]
}
`

// SyncCapabilities copies every Tauri capability file (*.json, *.json5, *.toml,
// subfolders included) from <srcTauriDir>/capabilities into
// <outDir>/capabilities so the generated main.go can embed and enforce them
// with ipc.LoadProjectCapabilities.
// Capability files are the source of truth: <outDir>/capabilities is mirrored,
// so existing copies are overwritten and capability files that no longer exist
// in the source (revoked capabilities) are removed and reported as warnings.
// The copied set is validated with the same parser the runtime
// uses; validation problems are returned as warnings so the migration report
// shows them before the app refuses to start.
func SyncCapabilities(srcTauriDir, outDir string) (written []string, warnings []string, err error) {
	return syncCapabilities(srcTauriDir, outDir, map[string]core.Config{"": {}})
}

// syncCapabilities checks app.security and the Tauri version of the
// translated configuration; platforms maps "" and each overlay file to it.
func syncCapabilities(srcTauriDir, outDir string, platforms map[string]core.Config) (written []string, warnings []string, err error) {
	dstDir := filepath.Join(outDir, "capabilities")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("create %s: %w", dstDir, err)
	}
	keep := filepath.Join(dstDir, capabilitiesKeepFile)
	if _, statErr := os.Stat(keep); errors.Is(statErr, os.ErrNotExist) {
		if err := os.WriteFile(keep, nil, 0o644); err != nil {
			return nil, nil, fmt.Errorf("write %s: %w", keep, err)
		}
		written = append(written, keep)
	}

	isTauri1, allowlist, err := tauri1Allowlist(srcTauriDir)
	if err != nil {
		return nil, nil, err
	}
	if isTauri1 {
		existing, _, err := capabilityFileNames(dstDir)
		if err != nil {
			return nil, nil, err
		}
		if len(existing) == 0 {
			dst := filepath.Join(dstDir, "default.json")
			if err := os.WriteFile(dst, []byte(tauri1Capability), 0o644); err != nil {
				return nil, nil, fmt.Errorf("write %s: %w", dst, err)
			}
			written = append(written, dst)
			msg := "Tauri 1 has an allowlist instead of capabilities: capabilities/default.json grants the core commands only; add the plugin permissions the application needs"
			if len(allowlist) > 0 {
				msg += " (the allowlist has " + strings.Join(allowlist, ", ") + ")"
			}
			warnings = append(warnings, msg)
		}
		return written, warnings, nil
	}

	files, ignored, err := sourceCapabilityFiles(srcTauriDir, needsJSON5Capabilities(srcTauriDir, platforms))
	if err != nil {
		return nil, nil, err
	}
	warnings = append(warnings, ignored...)
	names := make([]string, len(files))
	for i, file := range files {
		names[i] = file.name
	}
	removed, err := removeStaleCapabilities(dstDir, names)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range removed {
		warnings = append(warnings, fmt.Sprintf("removed capabilities/%s: it is not an active file in src-tauri/capabilities", name))
	}
	for _, file := range files {
		dst := filepath.Join(dstDir, filepath.FromSlash(file.name))
		if mErr := os.MkdirAll(filepath.Dir(dst), 0o755); mErr != nil {
			return nil, nil, fmt.Errorf("create %s: %w", filepath.Dir(dst), mErr)
		}
		if wErr := os.WriteFile(dst, file.data, 0o644); wErr != nil {
			return nil, nil, fmt.Errorf("write %s: %w", dst, wErr)
		}
		written = append(written, dst)
	}

	overlays := make([]string, 0, len(platforms))
	for name := range platforms {
		overlays = append(overlays, name)
	}
	sort.Strings(overlays)
	for _, name := range overlays {
		where := ""
		if name != "" {
			where = " (" + name + ")"
		}
		target := runtime.GOOS
		for _, platform := range tauriPlatforms {
			if name == core.PlatformConfigFileName(platform) {
				target = (cargoTarget{platform: platform}).goos()
				break
			}
		}
		policy, pErr := ipc.LoadProjectCapabilitiesForTarget(os.DirFS(outDir), "capabilities", platforms[name], target, runtime.GOARCH)
		switch {
		case pErr != nil:
			warnings = append(warnings, fmt.Sprintf("capabilities will be rejected at startup%s: %v", where, pErr))
		case policy == nil || len(policy.Rules) == 0:
			warnings = append(warnings, fmt.Sprintf("the project has no capability at startup%s. Core and plugin commands are refused until the app adds a matching capability. You can also declare one in src-tauri/capabilities/default.json", where))
		}
	}
	return written, warnings, nil
}

// configByPlatform returns the base configuration and the effective config
// of every platform overlay.
func configByPlatform(res ProjectConfigResult) (map[string]core.Config, error) {
	out := map[string]core.Config{"": res.Config}
	base, err := decodeGenericObject(res.ConfigJSON)
	if err != nil {
		return nil, err
	}
	for name, patchJSON := range res.PlatformOverlays {
		patch, err := decodeGenericObject(patchJSON)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		merged, err := json.Marshal(core.MergePatch(base, patch))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		cfg, err := core.ParseConfig(merged)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = cfg
	}
	return out, nil
}

// sourceCapabilityFiles lists the capability files Tauri reads in the project,
// and says why other files in the folder have no effect.
func sourceCapabilityFiles(srcTauriDir string, withJSON5 bool) (files []aclInput, warnings []string, err error) {
	pattern, custom, err := buildACLPattern(srcTauriDir, "capabilities_path_pattern")
	if err != nil {
		return nil, nil, err
	}
	if custom {
		files, err := buildGlobFiles(srcTauriDir, pattern, func(name string) bool {
			return ipc.IsCapabilityFile(name) && (withJSON5 || path.Ext(name) != ".json5")
		})
		return files, nil, err
	}
	all, other, err := capabilityFileNames(filepath.Join(srcTauriDir, "capabilities"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read capabilities dir: %w", err)
	}
	for _, name := range all {
		if path.Ext(name) == ".json5" && !withJSON5 {
			warnings = append(warnings, fmt.Sprintf("capabilities/%s has no effect: Tauri reads .json5 only with the cargo feature config-json5, which Cargo.toml does not enable; it was not copied", name))
			continue
		}
		source := "capabilities/" + name
		data, err := os.ReadFile(filepath.Join(srcTauriDir, filepath.FromSlash(source)))
		if err != nil {
			return nil, nil, fmt.Errorf("read capability %s: %w", source, err)
		}
		files = append(files, aclInput{source, name, data})
	}
	for _, name := range other {
		if ext := strings.ToLower(path.Ext(name)); ext == ".md" || ext == ".txt" {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("capabilities/%s has no effect: Tauri reads .json, .toml and .json5 files only", name))
	}
	return files, warnings, nil
}

// Copy a JSON5 file if any translated build needs it. LoadProjectCapabilities
// applies the selected platform and architecture when the application starts.
func needsJSON5Capabilities(srcTauriDir string, platforms map[string]core.Config) bool {
	known := false
	for _, cfg := range platforms {
		if f := cfg.Build.TauriFeatures; f != nil {
			known = true
			if f.ConfigJSON5 {
				return true
			}
		}
		for _, target := range cfg.Build.TauriTargets {
			known = true
			if target.Features.ConfigJSON5 {
				return true
			}
		}
	}
	if known {
		return false
	}
	// Standalone ScanCapabilities and SyncCapabilities have no translated config.
	requested := platforms[""].Build.Features
	deps := projectCrates(srcTauriDir, requested, false)
	return configJSON5(deps["tauri"], deps["tauri-macros"], projectCrates(srcTauriDir, requested, true))
}

// capabilityFileNames lists the capability files in dir and its subfolders as
// sorted slash-separated paths, following links as Tauri's glob does. other
// holds the files that have no effect because of their type.
func capabilityFileNames(dir string) (names, other []string, err error) {
	seen := map[string]bool{}
	var walk func(rel string) error
	walk = func(rel string) error {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		real, err := filepath.EvalSymlinks(full)
		if err != nil {
			return err
		}
		if seen[real] {
			return fmt.Errorf("%s links back to a folder that contains it", full)
		}
		seen[real] = true
		defer delete(seen, real)
		entries, err := os.ReadDir(full)
		if err != nil {
			return err
		}
		for _, e := range entries {
			name := path.Join(rel, e.Name())
			info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
			if err != nil {
				return err
			}
			switch {
			case info.IsDir():
				if err := walk(name); err != nil {
					return err
				}
			case ipc.IsCapabilityFile(name):
				names = append(names, name)
			case path.Base(path.Dir(name)) != "schemas" && !strings.HasPrefix(e.Name(), "."):
				other = append(other, name)
			}
		}
		return nil
	}
	if err := walk("."); err != nil {
		return nil, nil, err
	}
	sort.Strings(names)
	sort.Strings(other)
	return names, other, nil
}

// removeStaleCapabilities deletes capability files in dstDir that are not in
// keep, so a capability revoked in the Tauri project is not still embedded.
func removeStaleCapabilities(dstDir string, keep []string) ([]string, error) {
	existing, _, err := capabilityFileNames(dstDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dstDir, err)
	}
	want := make(map[string]struct{}, len(keep))
	for _, n := range keep {
		want[n] = struct{}{}
	}
	var removed []string
	for _, n := range existing {
		if _, ok := want[n]; ok {
			continue
		}
		if err := os.Remove(filepath.Join(dstDir, filepath.FromSlash(n))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("remove stale capability %s: %w", n, err)
		}
		removed = append(removed, n)
	}
	return removed, nil
}

type capabilityFileRaw struct {
	Identifier   string              `json:"identifier"`
	Permissions  []json.RawMessage   `json:"permissions"`
	Capabilities []capabilityFileRaw `json:"capabilities"`
}

// ScanCapabilities maps the permissions in the capability files of
// <srcTauriDir>/capabilities to plugins and declared application commands.
func ScanCapabilities(srcTauriDir string) ([]CapabilityMapping, []string, error) {
	manifest, warnings, err := scanAppManifest(srcTauriDir)
	if err != nil {
		return nil, nil, err
	}
	mappings, more, err := scanCapabilities(srcTauriDir, manifest, nil)
	return mappings, append(warnings, more...), err
}

// scanCapabilities adds the capabilities written out in the configuration.
func scanCapabilities(srcTauriDir string, security core.SecurityConfig, platforms map[string]core.Config) ([]CapabilityMapping, []string, error) {
	files, _, err := sourceCapabilityFiles(srcTauriDir, needsJSON5Capabilities(srcTauriDir, platforms))
	if err != nil {
		return nil, nil, err
	}
	manifest, err := appacl.Manifest(security.DeclaredCommands, security.AppPermissions)
	if err != nil {
		return nil, nil, err
	}
	inlined := make(map[string]acl.Manifest, len(security.InlinedPlugins))
	for name, data := range security.InlinedPlugins {
		var m acl.Manifest
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, nil, fmt.Errorf("inlined plugin %q: %w", name, err)
		}
		inlined[name] = m
	}
	var mappings []CapabilityMapping
	var warnings []string
	add := func(source string, data []byte) {
		var list []capabilityFileRaw
		if err := json.Unmarshal(data, &list); err != nil {
			var one capabilityFileRaw
			if err := json.Unmarshal(data, &one); err != nil {
				warnings = append(warnings, fmt.Sprintf("failed to parse capability %s: %v", source, err))
				return
			}
			list = append(one.Capabilities, one)
		}
		for _, raw := range list {
			for _, permRaw := range raw.Permissions {
				permName := extractPermissionName(permRaw)
				if permName == "" {
					continue
				}
				plugin, supported, note := capabilityTarget(permName, security.DeclaredCommands)
				prefix, id, qualified := strings.Cut(permName, ":")
				if m, ok := inlined[prefix]; ok && qualified {
					_, perm := m.Permissions[id]
					_, set := m.PermissionSets[id]
					plugin = "plugin:" + prefix
					supported = perm || set || id == "default"
					note = "Inlined Tauri permission. Bind the plugin commands in Go."
					if !supported {
						note = "Unknown permission in the inlined Tauri plugin"
					}
				}
				if manifest != nil && !qualified && !supported {
					_, perm := manifest.Permissions[permName]
					_, set := manifest.PermissionSets[permName]
					if perm || set || (permName == "default" && manifest.DefaultPermission != nil) {
						plugin, supported, note = "app:"+permName, true, "Application permission from the Tauri manifest"
					}
				}
				mappings = append(mappings, CapabilityMapping{
					CapabilityFile: source,
					CapabilityID:   raw.Identifier,
					Permission:     permName,
					GouriPlugin:    plugin,
					Supported:      supported,
					Note:           note,
				})
			}
		}
	}
	for _, file := range files {
		data, err := tauriConfigBytesToJSON(file.name, file.data)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("failed to read capability file %s: %v", file.source, err))
			continue
		}
		add(file.source, data)
	}
	for _, entry := range security.Capabilities {
		if strings.HasPrefix(strings.TrimSpace(string(entry)), "{") {
			add("app.security.capabilities", entry)
		}
	}

	sort.SliceStable(mappings, func(i, j int) bool {
		if mappings[i].CapabilityFile != mappings[j].CapabilityFile {
			return mappings[i].CapabilityFile < mappings[j].CapabilityFile
		}
		return mappings[i].Permission < mappings[j].Permission
	})
	return mappings, warnings, nil
}

// capabilityTarget describes a static mapping, not whether a given page can
// invoke the command. Runtime scope, platform and plugin registration still apply.
func capabilityTarget(id string, declared []string) (string, bool, string) {
	if !strings.Contains(id, ":") {
		for _, name := range declared {
			suffix := strings.ReplaceAll(name, "_", "-")
			if id == "allow-"+suffix || id == "deny-"+suffix {
				return "app:" + name, true, "Declared application command; port its handler to Go"
			}
		}
	}
	// Preserve existing migration hints for plugins with compatibility aliases.
	target, known, note := mapTauriPermission(id)
	if known {
		return target, known, note
	}
	prefix, _, ok := strings.Cut(id, ":")
	if !ok {
		return target, known, note
	}
	for _, p := range translatedPlugins {
		if p.name != prefix {
			continue
		}
		def, found := ipc.TauriPermission(id)
		if !found {
			break
		}
		label := "plugin:" + prefix
		if len(def.Allow) == 1 && len(def.Set) == 0 {
			label = def.Allow[0]
		}
		if len(def.Deny) > 0 {
			return label, true, "Deny rule in the bundled Tauri manifest; no command is granted"
		}
		return label, true, "Bundled Tauri permission; check plugin registration, platform and scope"
	}
	return target, known, note
}
