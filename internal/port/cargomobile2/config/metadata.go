// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/metadata.rs.
// Uses internal/port/toml (toml 1.0.6+spec-1.1.0).

package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/toml"
)

// MetadataErrorKind tags MetadataError.
type MetadataErrorKind int

const (
	MetadataErrReadFailed MetadataErrorKind = iota
	MetadataErrParseFailed
)

// MetadataError mirrors cargo_mobile2::config::metadata::Error.
type MetadataError struct {
	Kind MetadataErrorKind
	Path string
	Err  error
}

func (e *MetadataError) Error() string {
	if e.Kind == MetadataErrReadFailed {
		return fmt.Sprintf("Failed to read %s: %v", e.Path, e.Err)
	}
	return fmt.Sprintf("Failed to parse %s: %v", e.Path, e.Err)
}

func (e *MetadataError) Unwrap() error { return e.Err }

// Metadata mirrors cargo_mobile2::config::metadata::Metadata.
type Metadata struct {
	Apple   applecfg.Metadata
	Android android.Metadata
}

type rawAssetPackTOML struct {
	Name         string `toml:"name"`
	DeliveryType string `toml:"delivery_type"`
}

type rawAndroidMetaTOML struct {
	Supported               *bool              `toml:"supported"`
	NoDefaultFeatures       bool               `toml:"no-default-features,default"`
	CargoArgs               []string           `toml:"cargo-args,default"`
	Features                []string           `toml:"features,default"`
	AppSources              []string           `toml:"app-sources,default"`
	AppPlugins              []string           `toml:"app-plugins,default"`
	ProjectDependencies     []string           `toml:"project-dependencies,default"`
	AppDependencies         []string           `toml:"app-dependencies,default"`
	AppDependenciesPlatform []string           `toml:"app-dependencies-platform,default"`
	AssetPacks              []rawAssetPackTOML `toml:"asset-packs,default"`
	AppActivityName         *string            `toml:"app-activity-name"`
	AppPermissions          []string           `toml:"app-permissions,default"`
	AppThemeParent          *string            `toml:"app-theme-parent"`
	EnvVars                 map[string]string  `toml:"env-vars,default"`
	VulkanValidation        *bool              `toml:"vulkan-validation"`
}

type rawPodTOML struct {
	Name    string  `toml:"name"`
	Version *string `toml:"version"`
}

type rawBuildScriptTOML struct {
	Path                      *string  `toml:"path"`
	Script                    *string  `toml:"script"`
	Name                      *string  `toml:"name"`
	InputFiles                []string `toml:"input-files,default"`
	OutputFiles               []string `toml:"output-files,default"`
	InputFileLists            []string `toml:"input-file-lists,default"`
	OutputFileLists           []string `toml:"output-file-lists,default"`
	Shell                     *string  `toml:"shell"`
	ShowEnvVars               *bool    `toml:"show-env-vars"`
	RunOnlyWhenInstalling     *bool    `toml:"run-only-when-installing"`
	BasedOnDependencyAnalysis *bool    `toml:"based-on-dependency-analysis"`
	DiscoveredDependencyFile  *string  `toml:"discovered-dependency-file"`
}

type rawApplePlatformTOML struct {
	NoDefaultFeatures    bool                 `toml:"no-default-features,default"`
	CargoArgs            []string             `toml:"cargo-args,default"`
	Features             []string             `toml:"features,default"`
	Libraries            []string             `toml:"libraries,default"`
	Frameworks           []string             `toml:"frameworks,default"`
	ValidArchs           []string             `toml:"valid-archs,default"`
	VendorFrameworks     []string             `toml:"vendor-frameworks,default"`
	VendorSDKs           []string             `toml:"vendor-sdks,default"`
	AssetCatalogs        []string             `toml:"asset-catalogs,default"`
	Pods                 []rawPodTOML         `toml:"pods,default"`
	PodOptions           []string             `toml:"pod-options,default"`
	AdditionalTargets    []string             `toml:"additional-targets,default"`
	PreBuildScripts      []rawBuildScriptTOML `toml:"pre-build-scripts,default"`
	PostCompileScripts   []rawBuildScriptTOML `toml:"post-compile-scripts,default"`
	PostBuildScripts     []rawBuildScriptTOML `toml:"post-build-scripts,default"`
	CommandLineArguments []string             `toml:"command-line-arguments,default"`
}

type rawAppleMetaTOML struct {
	Supported *bool                 `toml:"supported"`
	IOS       *rawApplePlatformTOML `toml:"ios"`
	MacOS     *rawApplePlatformTOML `toml:"macos"`
}

type rawMetadataTOML struct {
	Apple   *rawAppleMetaTOML   `toml:"cargo-apple"`
	Android *rawAndroidMetaTOML `toml:"cargo-android"`
}

type rawPackageTOML struct {
	Metadata *rawMetadataTOML `toml:"metadata"`
}

type rawCargoTOML struct {
	Package rawPackageTOML `toml:"package"`
}

// LoadMetadata mirrors Metadata::load (reads Cargo.toml package.metadata via internal/port/toml).
func LoadMetadata(projectRoot string) (Metadata, error) {
	path := filepath.Join(projectRoot, "Cargo.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, &MetadataError{Kind: MetadataErrReadFailed, Path: path, Err: err}
	}
	var cargo rawCargoTOML
	if err := toml.Unmarshal(string(data), &cargo); err != nil {
		return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
	}
	m := Metadata{
		Apple:   applecfg.DefaultMetadata(),
		Android: android.DefaultMetadata(),
	}
	if cargo.Package.Metadata == nil {
		return m, nil
	}
	if ap := cargo.Package.Metadata.Apple; ap != nil {
		if ap.Supported != nil {
			m.Apple.Supported = *ap.Supported
		}
		if ap.IOS != nil {
			m.Apple.IOS = convertApplePlatform(ap.IOS)
		}
		if ap.MacOS != nil {
			m.Apple.MacOS = convertApplePlatform(ap.MacOS)
		}
	}
	if ad := cargo.Package.Metadata.Android; ad != nil {
		if ad.Supported != nil {
			m.Android.Supported = *ad.Supported
		}
		m.Android.NoDefaultFeatures = ad.NoDefaultFeatures
		m.Android.CargoArgs = ad.CargoArgs
		m.Android.Features = ad.Features
		m.Android.AppSources = ad.AppSources
		m.Android.AppPlugins = ad.AppPlugins
		m.Android.ProjectDependencies = ad.ProjectDependencies
		m.Android.AppDependencies = ad.AppDependencies
		m.Android.AppDependenciesPlatform = ad.AppDependenciesPlatform
		if ad.AssetPacks != nil {
			m.Android.AssetPacks = make([]android.AssetPackInfo, len(ad.AssetPacks))
			for i, p := range ad.AssetPacks {
				m.Android.AssetPacks[i] = android.AssetPackInfo{Name: p.Name, DeliveryType: p.DeliveryType}
			}
		}
		m.Android.AppActivityName = ad.AppActivityName
		m.Android.AppPermissions = ad.AppPermissions
		m.Android.AppThemeParent = ad.AppThemeParent
		m.Android.EnvVars = ad.EnvVars
		m.Android.VulkanValidation = ad.VulkanValidation
	}
	return m, nil
}

func convertApplePlatform(src *rawApplePlatformTOML) applecfg.Platform {
	dst := applecfg.Platform{
		NoDefaultFeatures:    src.NoDefaultFeatures,
		CargoArgs:            src.CargoArgs,
		Features:             src.Features,
		Libraries:            src.Libraries,
		Frameworks:           src.Frameworks,
		ValidArchs:           src.ValidArchs,
		VendorFrameworks:     src.VendorFrameworks,
		VendorSDKs:           src.VendorSDKs,
		AssetCatalogs:        src.AssetCatalogs,
		PodOptions:           src.PodOptions,
		AdditionalTargets:    src.AdditionalTargets,
		CommandLineArguments: src.CommandLineArguments,
	}
	if src.Pods != nil {
		dst.Pods = make([]util.Pod, len(src.Pods))
		for i, p := range src.Pods {
			dst.Pods[i] = util.Pod{Name: p.Name, Version: p.Version}
		}
	}
	dst.PreBuildScripts = convertBuildScripts(src.PreBuildScripts)
	dst.PostCompileScripts = convertBuildScripts(src.PostCompileScripts)
	dst.PostBuildScripts = convertBuildScripts(src.PostBuildScripts)
	return dst
}

func convertBuildScripts(src []rawBuildScriptTOML) []applecfg.BuildScript {
	if src == nil {
		return nil
	}
	out := make([]applecfg.BuildScript, len(src))
	for i, s := range src {
		out[i] = applecfg.BuildScript{
			Path:                      s.Path,
			Script:                    s.Script,
			Name:                      s.Name,
			InputFiles:                s.InputFiles,
			OutputFiles:               s.OutputFiles,
			InputFileLists:            s.InputFileLists,
			OutputFileLists:           s.OutputFileLists,
			Shell:                     s.Shell,
			ShowEnvVars:               s.ShowEnvVars,
			RunOnlyWhenInstalling:     s.RunOnlyWhenInstalling,
			BasedOnDependencyAnalysis: s.BasedOnDependencyAnalysis,
			DiscoveredDependencyFile:  s.DiscoveredDependencyFile,
		}
	}
	return out
}
