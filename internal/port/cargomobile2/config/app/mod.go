// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/mod.rs.

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/reserved_names"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/heck"
)

const (
	Key                 = "app"
	DefaultAssetDir     = "assets"
	ImpliedTemplatePack = "brainstorm"
	DefaultTemplatePack = "bevy"
)

// ErrorKind identifies an App configuration error variant.
type ErrorKind int

const (
	ErrNameInvalid ErrorKind = iota
	ErrLibNameInvalid
	ErrIdentifierInvalid
	ErrAssetDirNormalizationFailed
	ErrAssetDirOutsideOfAppRoot
	ErrRootNotAbsolute
	ErrTemplatePackNotFound
)

// Error mirrors cargo_mobile2::config::app::Error.
type Error struct {
	Kind       ErrorKind
	Identifier string
	AssetDir   string
	RootDir    string
	Cause      error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrNameInvalid:
		return fmt.Sprintf("app.name invalid: %v", e.Cause)
	case ErrLibNameInvalid:
		return fmt.Sprintf("app.lib_name invalid: %v", e.Cause)
	case ErrIdentifierInvalid:
		return fmt.Sprintf("`app.identifier` %s isn't valid: %v", e.Identifier, e.Cause)
	case ErrAssetDirNormalizationFailed:
		return fmt.Sprintf("`app.asset-dir` %s couldn't be normalized: %v", e.AssetDir, e.Cause)
	case ErrAssetDirOutsideOfAppRoot:
		return fmt.Sprintf("`app.asset-dir` %s is outside of the app root %s", e.AssetDir, e.RootDir)
	case ErrRootNotAbsolute:
		return fmt.Sprintf("root must be absolute: %s", e.RootDir)
	case ErrTemplatePackNotFound:
		return e.Cause.Error()
	default:
		return "invalid app config"
	}
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// TargetDirResolver mirrors App::target_dir_resolver closure.
type TargetDirResolver func(triple string, profile cm.Profile) string

// App mirrors cargo_mobile2::config::app::App.
// JSON tags use kebab-case matching `#[serde(rename_all = "kebab-case")]`.
// template_pack and target_dir_resolver are excluded matching `#[serde(skip)]`.
type App struct {
	rootDir           string
	name              string
	libName           *string
	stylizedName      string
	identifier        string
	assetDir          string
	templatePack      string
	targetDirResolver TargetDirResolver
}

// AppJSON is the serialized representation matching upstream serde output.
type appJSON struct {
	RootDir      string  `json:"root-dir"`
	Name         string  `json:"name"`
	LibName      *string `json:"lib-name"`
	StylizedName string  `json:"stylized-name"`
	Identifier   string  `json:"identifier"`
	AssetDir     string  `json:"asset-dir"`
}

func (a *App) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(appJSON{
		RootDir:      a.rootDir,
		Name:         a.name,
		LibName:      a.libName,
		StylizedName: a.stylizedName,
		Identifier:   a.identifier,
		AssetDir:     a.assetDir,
	}); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// FromRaw mirrors App::from_raw.
// Note: upstream asserts root_dir.is_absolute(); per port rules Go returns an error.
func FromRaw(rootDir string, raw Raw) (*App, error) {
	return FromRawWithPackLookup(rootDir, raw, nil)
}

// FromRawWithPackLookup mirrors App::from_raw with an optional template pack
// lookup function (matching upstream cfg!(feature = "cli") Pack::lookup_app).
func FromRawWithPackLookup(rootDir string, raw Raw, lookupPack func(name string) error) (*App, error) {
	if !filepath.IsAbs(rootDir) {
		return nil, &Error{Kind: ErrRootNotAbsolute, RootDir: rootDir}
	}

	name := raw.Name
	libName := raw.LibName

	stylizedName := name
	if raw.StylizedName != nil {
		stylizedName = *raw.StylizedName
	}

	if err := CheckIdentifierSyntax(raw.Identifier); err != nil {
		return nil, &Error{
			Kind:       ErrIdentifierInvalid,
			Identifier: raw.Identifier,
			Cause:      err,
		}
	}

	if raw.AssetDir != nil && *raw.AssetDir == DefaultAssetDir {
		slog.Warn("cargo-mobile2: `app.asset-dir` is set to the default value; you can remove it from your config")
	}
	assetDir := DefaultAssetDir
	if raw.AssetDir != nil {
		assetDir = *raw.AssetDir
	}
	under, err := util.UnderRoot(assetDir, rootDir)
	if err != nil {
		return nil, &Error{
			Kind:     ErrAssetDirNormalizationFailed,
			AssetDir: assetDir,
			Cause:    err,
		}
	}
	if !under {
		return nil, &Error{
			Kind:     ErrAssetDirOutsideOfAppRoot,
			AssetDir: assetDir,
			RootDir:  rootDir,
		}
	}

	if raw.TemplatePack != nil && *raw.TemplatePack == ImpliedTemplatePack {
		slog.Warn("cargo-mobile2: `app.template-pack` is set to the implied value; you can remove it from your config")
	}
	templatePack := ImpliedTemplatePack
	if raw.TemplatePack != nil {
		templatePack = *raw.TemplatePack
	}
	if lookupPack != nil {
		if err := lookupPack(templatePack); err != nil {
			return nil, &Error{Kind: ErrTemplatePackNotFound, Cause: err}
		}
	}

	return &App{
		rootDir:      rootDir,
		name:         name,
		libName:      libName,
		stylizedName: stylizedName,
		identifier:   raw.Identifier,
		assetDir:     assetDir,
		templatePack: templatePack,
	}, nil
}

// WithTargetDirResolver mirrors App::with_target_dir_resolver.
func (a *App) WithTargetDirResolver(resolver TargetDirResolver) *App {
	cp := *a
	cp.targetDirResolver = resolver
	return &cp
}

func (a *App) RootDir() string { return a.rootDir }

func (a *App) TargetDir(triple string, profile cm.Profile) string {
	if a.targetDirResolver != nil {
		return a.targetDirResolver(triple, profile)
	}
	if target, ok := os.LookupEnv("CARGO_TARGET_DIR"); ok {
		return a.PrefixPath(fmt.Sprintf("%s/%s/%s", target, triple, profile.String()))
	}
	if target, ok := os.LookupEnv("CARGO_BUILD_TARGET_DIR"); ok {
		return a.PrefixPath(fmt.Sprintf("%s/%s/%s", target, triple, profile.String()))
	}
	return a.PrefixPath(fmt.Sprintf("target/%s/%s", triple, profile.String()))
}

func (a *App) PrefixPath(path string) string {
	return util.PrefixPath(a.rootDir, path)
}

func (a *App) UnprefixPath(path string) (string, error) {
	return util.UnprefixPath(a.rootDir, path)
}

func (a *App) Name() string { return a.name }

func (a *App) NameSnake() string {
	return heck.ToSnekCase(a.name)
}

func (a *App) LibName() string {
	if a.libName != nil {
		return *a.libName
	}
	return a.NameSnake()
}

func (a *App) StylizedName() string { return a.stylizedName }
func (a *App) Identifier() string   { return a.identifier }

func (a *App) AndroidIdentifierEscapeKotlinKeyword() string {
	parts := strings.Split(a.identifier, ".")
	for i, s := range parts {
		if slices.Contains(reserved_names.KotlinOnlyKeywords, s) {
			parts[i] = "`" + s + "`"
		}
	}
	return strings.Join(parts, ".")
}

func (a *App) ManifestPath() string {
	return filepath.Join(a.rootDir, "Cargo.toml")
}

func (a *App) AssetDir() string {
	return filepath.Join(a.rootDir, a.assetDir)
}

// TemplatePack mirrors App::template_pack.
func (a *App) TemplatePack() string {
	return a.templatePack
}
