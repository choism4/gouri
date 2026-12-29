package ipc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/core"
)

func (r *permissionResolver) setSourceManifests(acl *core.TauriACL, arch string) {
	plugins, ok := acl.TargetPlugins[arch]
	if !ok {
		plugins = acl.Plugins
	}
	r.linked = make(map[string]bool, len(plugins))
	for _, plugin := range plugins {
		r.linked[plugin] = true
	}
	// Before tauri-build 2.7, validation ran on the files before
	// generate_context selected the configured entries.
	v, err := semver.ParseVersion(acl.BuildVersion)
	r.validateAllFiles = err == nil && v.Major == 2 && v.Minor < 7
}

// Imported projects parse every file but resolve permissions only after
// tauri-utils has selected the capabilities for the application.
type sourceCapabilities map[string]acl.Capability

func (files sourceCapabilities) add(data []byte) error {
	var file acl.CapabilityFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	for _, c := range file.All() {
		if _, ok := files[c.Identifier]; ok {
			return &acl.Error{Kind: acl.ErrCapabilityAlreadyExists, Identifier: c.Identifier}
		}
		files[c.Identifier] = c
	}
	return nil
}

func (files sourceCapabilities) selectRules(configured []json.RawMessage, r permissionResolver) ([]loadedCapability, error) {
	entries := make([]acl.CapabilityEntry, len(configured))
	for i, raw := range configured {
		dest := any(&entries[i].Reference)
		if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte{'"'}) {
			entries[i].IsInlined = true
			dest = &entries[i].Inlined
		}
		if err := json.Unmarshal(raw, dest); err != nil {
			return nil, fmt.Errorf("app.security.capabilities[%d]: %w", i, err)
		}
	}
	if r.validateAllFiles {
		for _, id := range slices.Sorted(maps.Keys(files)) {
			c := files[id]
			if !c.IsActive(acl.Target(r.target)) {
				continue
			}
			// validate_capabilities checks that each entry exists. Only
			// generate_context expands members of the selected sets.
			for _, p := range c.Permissions {
				if _, err := r.resolvePermission(capabilityPermission{Identifier: p.Identifier.Get()}, false); err != nil {
					return nil, fmt.Errorf("capability %q: %w", id, err)
				}
			}
		}
	}
	selected, err := acl.GetCapabilities(entries, files, nil, nil)
	if err != nil {
		var refs []string
		for _, entry := range entries {
			if !entry.IsInlined {
				refs = append(refs, entry.Reference)
			}
		}
		return nil, fmt.Errorf("app.security.capabilities references %q: %w", refs, err)
	}
	var rules []loadedCapability
	for _, id := range slices.Sorted(maps.Keys(selected)) {
		c := selected[id]
		if !c.IsActive(acl.Target(r.target)) {
			rule := CapabilityRule{ID: id}
			if r.collectCommands {
				// compute_allowed_commands includes other targets. A permission
				// without a manifest on this target contributes no commands.
				for _, p := range c.Permissions {
					res, e := r.resolveTauriPermission(capabilityPermission{Identifier: p.Identifier.Get()})
					if e == nil {
						rule.buildCommands = append(rule.buildCommands, res.buildCommands...)
					}
				}
			}
			rules = append(rules, loadedCapability{rule: rule})
			continue
		}
		data, err := json.Marshal(c)
		if err != nil {
			return nil, fmt.Errorf("capability %q: %w", id, err)
		}
		rule, appACL, err := r.parseTauriCapability(data)
		if err != nil {
			return nil, err
		}
		rule.ID = id
		logNotes(id, &rule)
		rules = append(rules, loadedCapability{rule, appACL})
	}
	return rules, nil
}

// tauri-utils compiles remote contexts while resolving commands. Window
// and webview globs are only compiled for a command with a context.
func validateCapabilityPatterns(c tauriCapabilityJSON, local bool) error {
	if c.Remote != nil {
		for _, raw := range c.Remote.URLs {
			if _, err := acl.ParseRemoteURLPattern(raw, nil); err != nil {
				return fmt.Errorf("invalid URL pattern %q: %w", raw, err)
			}
		}
	}
	if !local && (c.Remote == nil || len(c.Remote.URLs) == 0) {
		return nil
	}
	for _, patterns := range [][]string{c.Windows, c.Webviews} {
		for _, pattern := range patterns {
			if _, err := (acl.DefaultGlobCompiler{}).CompileGlob(pattern); err != nil {
				return fmt.Errorf("invalid glob %q: %w", pattern, err)
			}
		}
	}
	return nil
}

// WithRuntimeCapabilities resolves a trusted Tauri capability file for this
// project. It returns a separate policy so a failed addition cannot change
// the active rules. Commands removed at build time stay removed.
func (p *IPCPolicy) WithRuntimeCapabilities(data []byte, cfg core.Config, goos, goarch string) (*IPCPolicy, error) {
	if p != nil && (!p.ScopedACL || p.AllowAllCommands) {
		return nil, fmt.Errorf("runtime capabilities require a Tauri capability policy")
	}
	var file acl.CapabilityFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	files := make(sourceCapabilities)
	for _, c := range file.All() {
		files[c.Identifier] = c
	}
	security := cfg.App.Security
	if p != nil && p.security != nil {
		security = *p.security
	}
	r, err := newPermissionResolver(security, projectCoreMinor(cfg))
	if err != nil {
		return nil, err
	}
	r.target = tauriPlatform(goos)
	r.plugins = projectPlugins(cfg.Build.TauriPluginVersions)
	if cfg.App.TauriWindowDefaults && cfg.Build.TauriACL != nil {
		r.setSourceManifests(cfg.Build.TauriACL, goarch)
	}
	rules, err := files.selectRules(nil, r)
	if err != nil {
		return nil, err
	}
	next := p.Clone()
	if next == nil {
		next = &IPCPolicy{DefaultDeny: true, ScopedACL: true, AllowLocalAppCommands: r.app == nil, dialogQuestions: r.plugins.dialogQuestions, denyAcrossOrigins: r.coreMinor < 12}
	}
	next.sources = maps.Clone(next.sources)
	for _, entry := range rules {
		rule := entry.rule
		if len(rule.notes) > 0 {
			return nil, fmt.Errorf("capability %q: %v", rule.ID, rule.notes[0])
		}
		if len(rule.references) > 0 {
			if next.sources == nil {
				next.sources = make(map[string][]permissionReference)
			}
			next.sources[rule.ID] = append(slices.Clone(next.sources[rule.ID]), rule.references...)
			rule.references = nil
		}
		rule.buildCommands = nil
		if entry.appACL {
			next.AllowLocalAppCommands = false
		}
		next.Rules = append(next.Rules, rule)
	}
	return next, nil
}
