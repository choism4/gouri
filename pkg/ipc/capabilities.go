package ipc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"reflect"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/json5"
	"github.com/choism4/gouri/pkg/core"
)

// capabilitySchemaFolder holds generated JSON schemas; Tauri does not read
// files directly inside a folder of this name.
const capabilitySchemaFolder = "schemas"

// parseTauriCapabilityFile parses any of the capability file shapes accepted by
// Tauri: a single capability object, an array of capabilities, or an object
// with a "capabilities" array.
func parseTauriCapabilityFile(data []byte, coreMinor int) ([]CapabilityRule, bool, error) {
	var list []tauriCapabilityJSON
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, false, fmt.Errorf("parse tauri capability list: %w", err)
		}
	} else {
		var named struct {
			Capabilities []tauriCapabilityJSON `json:"capabilities"`
			Identifier   string                `json:"identifier"`
		}
		if err := json.Unmarshal(data, &named); err != nil {
			return nil, false, fmt.Errorf("parse tauri capability JSON: %w", err)
		}
		if named.Identifier == "" && named.Capabilities != nil {
			list = named.Capabilities
		} else {
			var one tauriCapabilityJSON
			if err := json.Unmarshal(data, &one); err != nil {
				return nil, false, fmt.Errorf("parse tauri capability JSON: %w", err)
			}
			list = []tauriCapabilityJSON{one}
		}
	}
	var rules []CapabilityRule
	appACL := false
	for _, c := range list {
		rule, acl, err := buildCapabilityRule(c, coreMinor)
		if err != nil {
			return nil, false, err
		}
		appACL = appACL || acl
		rules = append(rules, rule)
	}
	return rules, appACL, nil
}

// IsCapabilityFile reports whether Tauri reads name, a slash-separated path
// below the capabilities folder, as a capability file.
func IsCapabilityFile(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".json", ".json5", ".toml":
		return path.Base(path.Dir(name)) != capabilitySchemaFolder
	}
	return false
}

func capabilityFileToJSON(name string, data []byte) ([]byte, error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".toml":
		return capabilityTOMLToJSON(data)
	case ".json5":
		return json5.ToJSON(data)
	}
	return data, nil
}

// ParseTauriCapabilitiesDir reads all capability files in dir and its
// subfolders and builds a combined, fail-closed IPCPolicy with Tauri ACL
// semantics. If dir does not exist, returns (nil, nil).
func ParseTauriCapabilitiesDir(dir string) (*IPCPolicy, error) {
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read capabilities dir %q: %w", dir, err)
	}
	return ParseTauriCapabilitiesFS(os.DirFS(dir), ".")
}

// ParseTauriCapabilitiesFS is LoadCapabilities without the settings of
// gouri.conf.json: every capability file below dir is active.
func ParseTauriCapabilitiesFS(fsys fs.FS, dir string) (*IPCPolicy, error) {
	return LoadCapabilities(fsys, dir, core.SecurityConfig{})
}

// LoadProjectCapabilities selects core permissions for a project's original
// Tauri crate. The product version and the bundler version are independent.
func LoadProjectCapabilities(fsys fs.FS, dir string, cfg core.Config) (*IPCPolicy, error) {
	return loadCapabilities(fsys, dir, cfg.App.Security, projectCoreMinor(cfg))
}

// LoadCapabilities builds the IPCPolicy of an application from its capability
// files and app.security in gouri.conf.json, as Tauri does:
//
//   - *.json, *.json5 and *.toml files in dir and all its subfolders are read;
//   - when security.Capabilities is set, only the capabilities it names are
//     active, together with the ones written out in the list itself;
//   - when security.DeclaredCommands is set, the application's own commands
//     need a permission as well.
//
// A file that cannot be read or parsed, and a name without a capability, is an
// error. The result is nil when there is no capability at all: core and plugin
// commands are refused then.
func LoadCapabilities(fsys fs.FS, dir string, security core.SecurityConfig) (*IPCPolicy, error) {
	return loadCapabilities(fsys, dir, security, bundledCore)
}

func loadCapabilities(fsys fs.FS, dir string, security core.SecurityConfig, coreMinor int) (*IPCPolicy, error) {
	var files []string
	err := fs.WalkDir(fsys, dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			if name == dir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(name, dir), "/")
		if dir == "." {
			rel = name
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// WalkDir does not follow a linked folder, and a deny in it would be
			// lost without a word.
			if info, err := fs.Stat(fsys, name); err != nil {
				return err
			} else if info.IsDir() {
				return fmt.Errorf("%s is a link to a folder, which is not followed; put the folder itself here", name)
			}
		}
		if !d.IsDir() && IsCapabilityFile(rel) {
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read capabilities dir %q: %w", dir, err)
	}
	sort.Strings(files)

	policy := &IPCPolicy{DefaultDeny: true, ScopedACL: true, security: &core.SecurityConfig{
		Capabilities:     append([]json.RawMessage(nil), security.Capabilities...),
		DeclaredCommands: append([]string(nil), security.DeclaredCommands...),
	}}
	type loaded struct {
		rule   CapabilityRule
		appACL bool
	}
	var fromFiles []loaded
	for _, name := range files {
		data, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read capability %s: %w", name, err)
		}
		data, err = capabilityFileToJSON(name, data)
		if err != nil {
			return nil, fmt.Errorf("capability %s: %w", name, err)
		}
		rules, acl, err := parseTauriCapabilityFile(data, coreMinor)
		if err != nil {
			return nil, fmt.Errorf("capability %s: %w", name, err)
		}
		for _, rule := range rules {
			if rule.ID == "" {
				rule.ID = strings.TrimSuffix(name, path.Ext(name))
			}
			logNotes(name, &rule)
			fromFiles = append(fromFiles, loaded{rule, acl})
		}
	}

	active := fromFiles
	if len(security.Capabilities) > 0 {
		active = nil
		for i, entry := range security.Capabilities {
			var id string
			if json.Unmarshal(entry, &id) == nil && !bytes.Equal(bytes.TrimSpace(entry), []byte("null")) {
				found := false
				for _, l := range fromFiles {
					if l.rule.ID == id {
						active, found = append(active, l), true
					}
				}
				if !found {
					return nil, fmt.Errorf("app.security.capabilities[%d]: no capability with the identifier %q in %s", i, id, dir)
				}
				continue
			}
			rule, acl, err := parseTauriCapability(entry, coreMinor)
			if err != nil {
				return nil, fmt.Errorf("app.security.capabilities[%d]: %w", i, err)
			}
			if rule.ID == "" {
				return nil, fmt.Errorf("app.security.capabilities[%d]: a capability needs an identifier", i)
			}
			logNotes(fmt.Sprintf("app.security.capabilities[%d]", i), &rule)
			active = append(active, loaded{rule, acl})
		}
	}

	declared := len(security.DeclaredCommands) > 0
	appACL := declared
	for _, l := range active {
		if declared {
			if err := checkDeclaredCommands(l.rule, security.DeclaredCommands); err != nil {
				return nil, err
			}
		}
		appACL = appACL || l.appACL
		policy.Rules = append(policy.Rules, l.rule)
	}
	if len(policy.Rules) == 0 && !declared {
		return nil, nil
	}
	policy.AllowLocalAppCommands = !appACL
	return policy, nil
}

func logNotes(file string, rule *CapabilityRule) {
	for _, note := range rule.notes {
		slog.Default().Warn("capability_permission_unknown", "file", file, "capability", rule.ID, "error", note)
	}
	rule.notes = nil
}

// checkDeclaredCommands refuses a permission for an application command that
// the project does not declare, as tauri-build does.
func checkDeclaredCommands(rule CapabilityRule, declared []string) error {
	for _, cmd := range append(append([]string(nil), rule.AllowedCommands...), rule.DeniedCommands...) {
		if isCoreCommand(cmd) {
			continue
		}
		known := false
		for _, d := range declared {
			// Permission names cannot tell "_" from "-".
			known = known || strings.ReplaceAll(d, "-", "_") == cmd
		}
		if !known {
			return fmt.Errorf("capability %q: the application command %q is not in app.security.declaredCommands", rule.ID, cmd)
		}
	}
	return nil
}

// CheckSecurityConfig reports settings in app.security that policy was not
// built with, so that a capability list in gouri.conf.json cannot be ignored
// silently. A nil policy is reported too: the list has no effect on it.
func CheckSecurityConfig(policy *IPCPolicy, security core.SecurityConfig) error {
	if len(security.Capabilities) == 0 && len(security.DeclaredCommands) == 0 {
		return nil
	}
	if policy != nil && policy.AllowAllCommands {
		return nil
	}
	if policy != nil && policy.security != nil &&
		sameJSONList(policy.security.Capabilities, security.Capabilities) &&
		reflect.DeepEqual(append([]string{}, policy.security.DeclaredCommands...), append([]string{}, security.DeclaredCommands...)) {
		return nil
	}
	return errors.New("app.security.capabilities or declaredCommands is set in gouri.conf.json, but the IPC policy was not built from it; load it with ipc.LoadCapabilities(files, \"capabilities\", cfg.App.Security)")
}

func sameJSONList(a, b []json.RawMessage) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return len(a) == len(b) && errX == nil && errY == nil && bytes.Equal(x, y)
}
