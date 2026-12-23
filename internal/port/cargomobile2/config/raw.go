// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/raw.rs.
// Uses internal/port/toml (toml 1.0.6+spec-1.1.0).

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/toml"
)

// Raw mirrors cargo_mobile2::config::Raw.
type Raw struct {
	App     app.Raw
	Apple   *applecfg.Raw
	Android *android.Raw
}

// DiscoverRoot mirrors Raw::discover_root.
func DiscoverRoot(cwd string) (string, bool, error) {
	fn := FileName()
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", false, err
	}
	if canon, err := filepath.EvalSymlinks(abs); err == nil {
		abs = canon
	}
	cur := abs
	for {
		cand := filepath.Join(cur, fn)
		if _, err := os.Stat(cand); err == nil {
			return cur, true, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false, nil
		}
		cur = parent
	}
}

// LoadErrorKind tags LoadError.
type LoadErrorKind int

const (
	LoadErrDiscover LoadErrorKind = iota
	LoadErrRead
	LoadErrParse
)

// LoadError mirrors cargo_mobile2::config::raw::LoadError.
type LoadError struct {
	Kind LoadErrorKind
	Path string
	Err  error
}

func (e *LoadError) Error() string {
	switch e.Kind {
	case LoadErrDiscover:
		return fmt.Sprintf("Failed to canonicalize path while searching for config file: %v", e.Err)
	case LoadErrRead:
		return fmt.Sprintf("Failed to read config file at %s: %v", e.Path, e.Err)
	default:
		return fmt.Sprintf("Failed to parse config file at %s: %v", e.Path, e.Err)
	}
}

func (e *LoadError) Unwrap() error { return e.Err }

// LoadRaw mirrors Raw::load.
func LoadRaw(cwd string) (rootDir string, raw Raw, found bool, err error) {
	return LoadRawForOS(cwd, runtime.GOOS)
}

// LoadRawForOS mirrors Raw::load for an explicit GOOS: `[apple]` is only
// compiled on macOS (`#[cfg(target_os = "macos")]`), so it is ignored elsewhere.
func LoadRawForOS(cwd, goos string) (rootDir string, raw Raw, found bool, err error) {
	root, ok, err := DiscoverRoot(cwd)
	if err != nil {
		return "", Raw{}, false, &LoadError{Kind: LoadErrDiscover, Err: err}
	}
	if !ok {
		return "", Raw{}, false, nil
	}
	cfgPath := filepath.Join(root, FileName())
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", Raw{}, false, &LoadError{Kind: LoadErrRead, Path: cfgPath, Err: err}
	}
	parsed, err := ParseRawTOMLForOS(string(data), goos)
	if err != nil {
		return "", Raw{}, false, &LoadError{Kind: LoadErrParse, Path: cfgPath, Err: err}
	}
	return root, parsed, true, nil
}

// WriteRaw mirrors Raw::write using toml.MarshalTable.
func (r Raw) Write(rootDir string) error {
	doc, err := MarshalRawTOML(r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(rootDir, FileName()), []byte(doc), 0o644)
}

// MarshalRawTOML encodes Raw into TOML using internal/port/toml.
func MarshalRawTOML(r Raw) (string, error) {
	root := toml.NewTable()

	appTbl := toml.NewTable()
	appTbl.Set("name", toml.StringValue(r.App.Name))
	if r.App.LibName != nil {
		appTbl.Set("lib-name", toml.StringValue(*r.App.LibName))
	}
	if r.App.StylizedName != nil {
		appTbl.Set("stylized-name", toml.StringValue(*r.App.StylizedName))
	}
	appTbl.Set("identifier", toml.StringValue(r.App.Identifier))
	if r.App.AssetDir != nil {
		appTbl.Set("asset-dir", toml.StringValue(*r.App.AssetDir))
	}
	if r.App.TemplatePack != nil {
		appTbl.Set("template-pack", toml.StringValue(*r.App.TemplatePack))
	}
	root.Set("app", appTbl)

	if r.Apple != nil {
		apTbl := toml.NewTable()
		setOptStr(apTbl, "development-team", r.Apple.DevelopmentTeam)
		setOptStr(apTbl, "project-dir", r.Apple.ProjectDir)
		setOptBool(apTbl, "ios-no-default-features", r.Apple.IOSNoDefaultFeatures)
		setOptStrSlice(apTbl, "ios-features", r.Apple.IOSFeatures)
		setOptBool(apTbl, "macos-no-default-features", r.Apple.MacOSNoDefaultFeatures)
		setOptStrSlice(apTbl, "macos-features", r.Apple.MacOSFeatures)
		setOptStr(apTbl, "bundle-version", r.Apple.BundleVersion)
		setOptStr(apTbl, "bundle-version-short", r.Apple.BundleVersionShort)
		setOptStr(apTbl, "ios-version", r.Apple.IOSVersion)
		setOptStr(apTbl, "macos-version", r.Apple.MacOSVersion)
		setOptBool(apTbl, "use-legacy-build-system", r.Apple.UseLegacyBuildSystem)
		if r.Apple.PlistPairs != nil {
			arr := &toml.ArrayValue{Items: make([]toml.Value, len(r.Apple.PlistPairs))}
			for i, pair := range r.Apple.PlistPairs {
				pt := toml.NewTable()
				pt.Set("key", toml.StringValue(pair.Key))
				pv, err := encodePlistValueTOML(pair.Value)
				if err != nil {
					return "", err
				}
				pt.Set("value", pv)
				arr.Items[i] = pt
			}
			apTbl.Set("plist-pairs", arr)
		}
		setOptBool(apTbl, "enable-bitcode", r.Apple.EnableBitcode)
		setOptStr(apTbl, "export-options-plist-path", r.Apple.ExportOptionsPlistPath)
		root.Set("apple", apTbl)
	}

	if r.Android != nil {
		adTbl := toml.NewTable()
		if r.Android.MinSDKVersion != nil {
			adTbl.Set("min-sdk-version", toml.IntegerValue(int64(*r.Android.MinSDKVersion)))
		}
		setOptStr(adTbl, "project-dir", r.Android.ProjectDir)
		setOptBool(adTbl, "no-default-features", r.Android.NoDefaultFeatures)
		setOptStrSlice(adTbl, "features", r.Android.Features)
		if r.Android.LogcatFilterSpecs != nil {
			setOptStrSlice(adTbl, "logcat-filter-specs", r.Android.LogcatFilterSpecs)
		} else {
			adTbl.Set("logcat-filter-specs", &toml.ArrayValue{})
		}
		root.Set("android", adTbl)
	}

	return toml.MarshalTable(root)
}

func setOptStr(t *toml.Table, k string, v *string) {
	if v != nil {
		t.Set(k, toml.StringValue(*v))
	}
}

func setOptBool(t *toml.Table, k string, v *bool) {
	if v != nil {
		t.Set(k, toml.BooleanValue(*v))
	}
}

func setOptStrSlice(t *toml.Table, k string, v []string) {
	if v != nil {
		arr := &toml.ArrayValue{Items: make([]toml.Value, len(v))}
		for i, s := range v {
			arr.Items[i] = toml.StringValue(s)
		}
		t.Set(k, arr)
	}
}

func encodePlistValueTOML(v applecfg.PlistValue) (toml.Value, error) {
	switch x := v.(type) {
	case applecfg.PlistBool:
		return toml.BooleanValue(bool(x)), nil
	case applecfg.PlistString:
		return toml.StringValue(string(x)), nil
	case applecfg.PlistArray:
		arr := &toml.ArrayValue{Items: make([]toml.Value, len(x))}
		for i, elem := range x {
			ev, err := encodePlistValueTOML(elem)
			if err != nil {
				return nil, err
			}
			arr.Items[i] = ev
		}
		return arr, nil
	case applecfg.PlistDictionary:
		// Upstream cargo-mobile2 0.22.5 src/apple/config/raw.rs implements Serialize
		// for PlistDictionary as a formatted string "{k: v,...}" (which cannot be
		// re-parsed as a PlistDictionary table by Deserialize).
		return toml.StringValue(x.String()), nil
	default:
		return nil, fmt.Errorf("unsupported PlistValue %T", v)
	}
}

func decodePlistValueTOML(v toml.Value) (applecfg.PlistValue, error) {
	switch x := v.(type) {
	case toml.BooleanValue:
		return applecfg.PlistBool(bool(x)), nil
	case toml.StringValue:
		return applecfg.PlistString(string(x)), nil
	case *toml.ArrayValue:
		arr := make(applecfg.PlistArray, len(x.Items))
		for i, it := range x.Items {
			ev, err := decodePlistValueTOML(it)
			if err != nil {
				return nil, err
			}
			arr[i] = ev
		}
		return arr, nil
	case *toml.Table:
		dictVal, ok := x.Get("dictionary")
		if !ok {
			return nil, fmt.Errorf("data did not match any variant of untagged enum PlistValue")
		}
		dictArr, ok := dictVal.(*toml.ArrayValue)
		if !ok {
			return nil, fmt.Errorf("data did not match any variant of untagged enum PlistValue")
		}
		pairs, err := decodePlistPairsTOML(dictArr)
		if err != nil {
			return nil, err
		}
		return applecfg.PlistDictionary{Dictionary: pairs}, nil
	default:
		return nil, fmt.Errorf("data did not match any variant of untagged enum PlistValue")
	}
}

func decodePlistPairsTOML(arr *toml.ArrayValue) ([]applecfg.PListPair, error) {
	out := make([]applecfg.PListPair, len(arr.Items))
	for i, it := range arr.Items {
		switch node := it.(type) {
		case *toml.Table:
			kv, ok := node.Get("key")
			if !ok {
				return nil, fmt.Errorf("missing field `key`")
			}
			ks, ok := kv.(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", kv.TypeName())
			}
			vv, ok := node.Get("value")
			if !ok {
				return nil, fmt.Errorf("missing field `value`")
			}
			pv, err := decodePlistValueTOML(vv)
			if err != nil {
				return nil, err
			}
			out[i] = applecfg.PListPair{Key: string(ks), Value: pv}
		case *toml.ArrayValue:
			// Serde also accepts struct values encoded as positional sequences, e.g. ["K", "V"].
			if len(node.Items) < 2 {
				return nil, fmt.Errorf("invalid length %d, expected struct PListPair with 2 elements", len(node.Items))
			}
			ks, ok := node.Items[0].(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", node.Items[0].TypeName())
			}
			pv, err := decodePlistValueTOML(node.Items[1])
			if err != nil {
				return nil, err
			}
			out[i] = applecfg.PListPair{Key: string(ks), Value: pv}
		default:
			return nil, fmt.Errorf("invalid type: %s, expected struct PListPair", it.TypeName())
		}
	}
	return out, nil
}

type rawAppTOML struct {
	Name         string  `toml:"name"`
	LibName      *string `toml:"lib-name"`
	StylizedName *string `toml:"stylized-name"`
	Identifier   string  `toml:"identifier"`
	AssetDir     *string `toml:"asset-dir"`
	TemplatePack *string `toml:"template-pack"`
}

type rawAppleTOML struct {
	DevelopmentTeam        *string  `toml:"development-team"`
	ProjectDir             *string  `toml:"project-dir"`
	IOSNoDefaultFeatures   *bool    `toml:"ios-no-default-features"`
	IOSFeatures            []string `toml:"ios-features,default"`
	MacOSNoDefaultFeatures *bool    `toml:"macos-no-default-features"`
	MacOSFeatures          []string `toml:"macos-features,default"`
	BundleVersion          *string  `toml:"bundle-version"`
	BundleVersionShort     *string  `toml:"bundle-version-short"`
	IOSVersion             *string  `toml:"ios-version"`
	MacOSVersion           *string  `toml:"macos-version"`
	UseLegacyBuildSystem   *bool    `toml:"use-legacy-build-system"`
	PlistPairs             any      `toml:"plist-pairs,default"`
	EnableBitcode          *bool    `toml:"enable-bitcode"`
	ExportOptionsPlistPath *string  `toml:"export-options-plist-path"`
}

type rawAndroidTOML struct {
	MinSDKVersion     *uint32  `toml:"min-sdk-version"`
	ProjectDir        *string  `toml:"project-dir"`
	NoDefaultFeatures *bool    `toml:"no-default-features"`
	Features          []string `toml:"features,default"`
	LogcatFilterSpecs []string `toml:"logcat-filter-specs,default"`
}

type rawDocTOML struct {
	App     rawAppTOML      `toml:"app"`
	Apple   *rawAppleTOML   `toml:"apple"`
	Android *rawAndroidTOML `toml:"android"`
}

// ParseRawTOML parses mobile.toml into Raw using internal/port/toml for the host OS.
func ParseRawTOML(src string) (Raw, error) {
	return ParseRawTOMLForOS(src, runtime.GOOS)
}

// ParseRawTOMLForOS parses mobile.toml into Raw for an explicit GOOS. On non-macOS
// hosts upstream compiles out `Raw.apple`, so the `[apple]` table is ignored.
func ParseRawTOMLForOS(src, goos string) (Raw, error) {
	tbl, err := toml.Parse(src)
	if err != nil {
		return Raw{}, err
	}
	if goos != "darwin" {
		// Drop [apple] before decoding so invalid/empty apple settings do not
		// block Android-only builds on Linux or Windows.
		filtered := toml.NewTable()
		for _, k := range tbl.Keys() {
			if k == "apple" {
				continue
			}
			if v, ok := tbl.Get(k); ok {
				filtered.Set(k, v)
			}
		}
		tbl = filtered
	}
	var doc rawDocTOML
	if err := toml.Decode(tbl, &doc, toml.DecodeOptions{}); err != nil {
		return Raw{}, err
	}
	raw := Raw{
		App: app.Raw{
			Name:         doc.App.Name,
			LibName:      doc.App.LibName,
			StylizedName: doc.App.StylizedName,
			Identifier:   doc.App.Identifier,
			AssetDir:     doc.App.AssetDir,
			TemplatePack: doc.App.TemplatePack,
		},
	}
	if goos == "darwin" && doc.Apple != nil {
		var pairs []applecfg.PListPair
		if doc.Apple.PlistPairs != nil {
			arr, ok := doc.Apple.PlistPairs.(*toml.ArrayValue)
			if !ok {
				if v, isVal := doc.Apple.PlistPairs.(toml.Value); isVal {
					return Raw{}, fmt.Errorf("invalid type: %s, expected a sequence\nin `apple.plist-pairs`", v.TypeName())
				}
				return Raw{}, fmt.Errorf("invalid type for `apple.plist-pairs`, expected a sequence")
			}
			pairs, err = decodePlistPairsTOML(arr)
			if err != nil {
				return Raw{}, err
			}
		}
		raw.Apple = &applecfg.Raw{
			DevelopmentTeam:        doc.Apple.DevelopmentTeam,
			ProjectDir:             doc.Apple.ProjectDir,
			IOSNoDefaultFeatures:   doc.Apple.IOSNoDefaultFeatures,
			IOSFeatures:            doc.Apple.IOSFeatures,
			MacOSNoDefaultFeatures: doc.Apple.MacOSNoDefaultFeatures,
			MacOSFeatures:          doc.Apple.MacOSFeatures,
			BundleVersion:          doc.Apple.BundleVersion,
			BundleVersionShort:     doc.Apple.BundleVersionShort,
			IOSVersion:             doc.Apple.IOSVersion,
			MacOSVersion:           doc.Apple.MacOSVersion,
			UseLegacyBuildSystem:   doc.Apple.UseLegacyBuildSystem,
			PlistPairs:             pairs,
			EnableBitcode:          doc.Apple.EnableBitcode,
			ExportOptionsPlistPath: doc.Apple.ExportOptionsPlistPath,
		}
	}
	if doc.Android != nil {
		specs := doc.Android.LogcatFilterSpecs
		if specs == nil {
			specs = []string{}
		}
		raw.Android = &android.Raw{
			MinSDKVersion:     doc.Android.MinSDKVersion,
			ProjectDir:        doc.Android.ProjectDir,
			NoDefaultFeatures: doc.Android.NoDefaultFeatures,
			Features:          doc.Android.Features,
			LogcatFilterSpecs: specs,
		}
	}
	return raw, nil
}
