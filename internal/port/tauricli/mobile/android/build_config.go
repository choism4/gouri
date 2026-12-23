// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// From tauri-cli 2.12.6 lib.rs::ConfigValue and helpers/config.rs::merge_patches.

package android

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// MergeAndroidConfig accepts the platform-adjusted base and successive -c values.
func MergeAndroidConfig(base []byte, overlays []string, readFile func(string) ([]byte, error), parseExtra func(string, []byte) ([]byte, error)) ([]byte, error) {
	policy := newSigningPolicy(BuildDeps{})
	b, _, _, err := mergeOverlays(base, overlays, readFile, parseExtra)
	return b, policy.clean(err)
}

// Compose patches without deleting nulls. Only the final application to the
// base implements null as deletion (helpers/config.rs:163–173, 269–284).
func compose(doc, patch any) any {
	src, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	dst, ok := doc.(map[string]any)
	if !ok {
		dst = make(map[string]any)
	}
	for k, v := range src {
		dst[k] = compose(dst[k], v)
	}
	return dst
}

func overlay(raw string, read func(string) ([]byte, error), extra func(string, []byte) ([]byte, error)) (any, error) {
	if strings.HasPrefix(strings.TrimSpace(raw), "{") {
		v, err := tauriutils.ParseJSONValue(raw, "inline")
		if err != nil {
			return nil, errors.New("invalid inline configuration JSON")
		}
		return v, nil
	}
	if read == nil {
		read = os.ReadFile
	}
	data, err := read(raw)
	if err != nil {
		return nil, fmt.Errorf("failed to read config overlay: %w", err)
	}
	ext := filepath.Ext(raw)
	if ext == ".toml" || ext == ".json5" {
		if extra == nil {
			return nil, fmt.Errorf("config overlay requires a %s parser", ext)
		}
		data, err = extra(raw, data)
		if err != nil {
			return nil, fmt.Errorf("failed to parse config overlay: %w", err)
		}
	}
	if v, err := tauriutils.ParseJSONValue(string(data), "overlay"); err == nil {
		return v, nil
	}
	return tauriutils.ParseJSON5Any(string(data))
}

func mergeOverlays(base []byte, overlays []string, read func(string) ([]byte, error), extra func(string, []byte) ([]byte, error)) ([]byte, []json.RawMessage, any, error) {
	var doc any = map[string]any{}
	if len(bytes.TrimSpace(base)) != 0 {
		var err error
		doc, err = tauriutils.ParseJSONValue(string(base), "base")
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to parse base config JSON: %w", err)
		}
	}
	var patch any = map[string]any{}
	configs := make([]json.RawMessage, 0, len(overlays))
	for i, raw := range overlays {
		v, err := overlay(raw, read, extra)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("overlay %d: %w", i+1, err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, nil, nil, err
		}
		configs = append(configs, b)
		patch = compose(patch, v)
	}
	if len(overlays) > 0 {
		tauriutils.Merge(&doc, patch)
	}
	b, err := json.Marshal(doc)
	return b, configs, patch, err
}

// Use the same effective configuration for local build metadata and assets.
// Keep the original overlay list for the separate build started by Gradle.
func applyBuildConfig(meta *BuildConfigMeta, opts BuildOptions, dirs BuildDirs, deps BuildDeps) ([]json.RawMessage, error) {
	base := meta.RawConfigJSON
	if len(base) == 0 && len(opts.Config) == 0 {
		return []json.RawMessage{}, nil
	}
	merged, configs, patch, err := mergeOverlays(base, opts.Config, deps.ReadFile, deps.ParseExtra)
	if err != nil {
		return nil, err
	}
	if len(opts.Config) > 0 {
		meta.RawConfigJSON = merged
		// The caller may have decoded the platform base into meta already.
		// A merge-patch deletion must clear that cached value as well.
		deleted := func(path string) bool {
			v := patch
			for _, k := range strings.Split(path, ".") {
				m, _ := v.(map[string]any)
				var ok bool
				if v, ok = m[k]; !ok {
					return false
				}
				if v == nil {
					return true
				}
			}
			return false
		}
		if deleted("identifier") {
			meta.Identifier = ""
		}
		if deleted("productName") {
			meta.ProductName = ""
		}
		if deleted("version") {
			meta.TauriConfig.Version = nil
		}
		if deleted("build.features") {
			meta.BuildFeatures = nil
		}
		if deleted("build.frontendDist") {
			meta.FrontendDistDir = ""
		}
		if deleted("build.beforeBuildCommand") {
			meta.BeforeBuildCommand = nil
			meta.BeforeBuildCWD = ""
		}
		if deleted("bundle.resources") {
			meta.TauriConfig.Bundle.Resources = nil
		}
		android := &meta.TauriConfig.Bundle.Android
		if deleted("bundle.android.minSdkVersion") {
			android.MinSDKVersion = tauriutils.DefaultAndroidConfig().MinSDKVersion
		}
		if deleted("bundle.android.versionCode") {
			android.VersionCode = nil
		}
		if deleted("bundle.android.autoIncrementVersionCode") {
			android.AutoIncrementVersionCode = false
		}
		if deleted("bundle.android.debugApplicationIdSuffix") {
			android.DebugApplicationIDSuffix = nil
		}
	}
	var cfg struct {
		Identifier  *string
		ProductName *string
		Version     *string
		Build       struct {
			Features           []string
			BeforeBuildCommand json.RawMessage
			FrontendDist       json.RawMessage
		}
		Bundle struct {
			Android struct {
				MinSDKVersion            *uint32
				VersionCode              *uint32
				AutoIncrementVersionCode *bool
				DebugApplicationIDSuffix *string
			}
			Resources json.RawMessage
		}
	}
	if err := json.Unmarshal(merged, &cfg); err != nil {
		return nil, err
	}
	if cfg.Identifier != nil {
		meta.Identifier = *cfg.Identifier
	}
	if cfg.ProductName != nil {
		meta.ProductName = *cfg.ProductName
	}
	if cfg.Version != nil {
		meta.TauriConfig.Version = cfg.Version
	}
	if cfg.Build.Features != nil {
		meta.BuildFeatures = cfg.Build.Features
	}
	if raw := cfg.Build.BeforeBuildCommand; len(raw) > 0 {
		var hook struct{ Script, Cwd string }
		if raw[0] == '"' {
			err = json.Unmarshal(raw, &hook.Script)
		} else {
			err = json.Unmarshal(raw, &hook)
		}
		if err != nil {
			return nil, err
		}
		meta.BeforeBuildCommand = []string{hook.Script}
		meta.BeforeBuildCWD = hook.Cwd
	}
	if raw := cfg.Build.FrontendDist; len(raw) > 0 {
		meta.FrontendDistDir = ""
		if raw[0] == '"' {
			var dist string
			if err := json.Unmarshal(raw, &dist); err != nil {
				return nil, err
			}
			if !strings.Contains(dist, "://") {
				if !filepath.IsAbs(dist) {
					dist = filepath.Join(dirs.Tauri, dist)
				}
				meta.FrontendDistDir = dist
			}
		}
	}
	if raw := cfg.Bundle.Resources; len(raw) > 0 {
		resources := new(BundleResources)
		if raw[0] == '[' {
			err = json.Unmarshal(raw, &resources.List)
		} else {
			err = json.Unmarshal(raw, &resources.Map)
		}
		if err != nil {
			return nil, err
		}
		meta.TauriConfig.Bundle.Resources = resources
	}
	a := cfg.Bundle.Android
	dest := &meta.TauriConfig.Bundle.Android
	if a.MinSDKVersion != nil {
		dest.MinSDKVersion = *a.MinSDKVersion
	}
	if a.VersionCode != nil {
		dest.VersionCode = a.VersionCode
	}
	if a.AutoIncrementVersionCode != nil {
		dest.AutoIncrementVersionCode = *a.AutoIncrementVersionCode
	}
	if a.DebugApplicationIDSuffix != nil {
		dest.DebugApplicationIDSuffix = a.DebugApplicationIDSuffix
	}
	return configs, nil
}
