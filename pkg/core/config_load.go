package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	porturl "github.com/choism4/gouri/internal/port/url"
)

// ConfigFileName is the base Gouri configuration file name.
const ConfigFileName = "gouri.conf.json"

// PlatformConfigFileName returns the per-platform overlay file name for a GOOS value
// (macos, windows, linux, android or ios), mirroring
// Tauri's tauri.<platform>.conf.json. It returns "" for platforms without an overlay.
func PlatformConfigFileName(goos string) string {
	switch platform := strings.ToLower(strings.TrimSpace(goos)); platform {
	case "darwin", "macos":
		return "gouri.macos.conf.json"
	case "windows":
		return "gouri.windows.conf.json"
	case "linux":
		return "gouri.linux.conf.json"
	case "android", "ios":
		return "gouri." + platform + ".conf.json"
	default:
		return ""
	}
}

// CLIOverrideConfigFileName is the merge patch `gouri build`/`gouri dev` write next to
// gouri.conf.json for the duration of a build so --config overrides reach the embedded
// runtime configuration (ParseConfigFS applies it last). It is removed after the build.
const CLIOverrideConfigFileName = "gouri.cli-override.conf.json"

// LoadConfigForTarget reads gouri.conf.json at path, applies the sibling platform overlay
// for goos as an RFC 7396 JSON merge patch (Tauri's platform-config semantics), then
// parses and validates the merged document.
func LoadConfigForTarget(path, goos string) (Config, error) {
	cfg, _, err := LoadConfigWithOverrides(path, goos, nil)
	return cfg, err
}

// LoadConfigWithOverrides layers, in order, gouri.conf.json at path, the platform overlay for
// goos, and each override merge patch (Tauri's --config semantics). It returns the parsed
// config and cliPatch, the single merge patch that turns base+platform into the final
// document (nil when overrides change nothing), for writing CLIOverrideConfigFileName.
func LoadConfigWithOverrides(path, goos string, overrides [][]byte) (cfg Config, cliPatch []byte, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, nil, fmt.Errorf("read config %q: %w", path, err)
	}
	label := filepath.Base(path)
	if name := PlatformConfigFileName(goos); name != "" {
		overlayPath := filepath.Join(filepath.Dir(path), name)
		overlay, rerr := os.ReadFile(overlayPath)
		switch {
		case rerr == nil:
			data, err = MergeConfigJSON(data, overlay)
			if err != nil {
				return Config{}, nil, fmt.Errorf("%s + %s: %w", label, name, err)
			}
			label += " + " + name
		case !errors.Is(rerr, fs.ErrNotExist):
			return Config{}, nil, fmt.Errorf("read platform config %q: %w", overlayPath, rerr)
		}
	}
	if len(overrides) > 0 {
		baseVal, derr := decodeJSONValue(data)
		if derr != nil {
			return Config{}, nil, fmt.Errorf("%s: parse config JSON: %w", label, derr)
		}
		merged := baseVal
		for i, o := range overrides {
			patch, perr := decodeJSONValue(o)
			if perr != nil {
				return Config{}, nil, fmt.Errorf("--config #%d: parse JSON: %w", i+1, perr)
			}
			if _, ok := patch.(map[string]any); !ok {
				return Config{}, nil, fmt.Errorf("--config #%d: must be a JSON object", i+1)
			}
			merged = MergePatch(merged, patch)
		}
		if diff, changed := MergeDiff(baseVal, merged); changed {
			if cliPatch, err = json.Marshal(diff); err != nil {
				return Config{}, nil, err
			}
		}
		if data, err = json.Marshal(merged); err != nil {
			return Config{}, nil, err
		}
		label += " + --config"
	}
	cfg, err = ParseConfig(data)
	if err != nil {
		return Config{}, nil, fmt.Errorf("%s: %w", label, err)
	}
	return cfg, cliPatch, nil
}

// MergeDiff returns the RFC 7396 merge patch that turns base into target.
func MergeDiff(base, target any) (any, bool) {
	bObj, bok := base.(map[string]any)
	tObj, tok := target.(map[string]any)
	if !bok || !tok {
		if reflect.DeepEqual(base, target) {
			return nil, false
		}
		return target, true
	}
	patch := map[string]any{}
	for k, tv := range tObj {
		bv, exists := bObj[k]
		if !exists {
			patch[k] = tv
			continue
		}
		if d, changed := MergeDiff(bv, tv); changed {
			patch[k] = d
		}
	}
	for k := range bObj {
		if _, exists := tObj[k]; !exists {
			patch[k] = nil
		}
	}
	if len(patch) == 0 {
		return nil, false
	}
	return patch, true
}

// ParseConfigFS reads gouri.conf.json, the platform overlay for goos, and the build-time
// CLI override from fsys (for example an embed.FS built from `//go:embed gouri*.conf.json`)
// and parses the merged result.
func ParseConfigFS(fsys fs.FS, goos string) (Config, error) {
	data, err := fs.ReadFile(fsys, ConfigFileName)
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", ConfigFileName, err)
	}
	for _, name := range []string{PlatformConfigFileName(goos), CLIOverrideConfigFileName} {
		if name == "" {
			continue
		}
		overlay, oerr := fs.ReadFile(fsys, name)
		if errors.Is(oerr, fs.ErrNotExist) {
			continue
		}
		if oerr != nil {
			return Config{}, fmt.Errorf("read %s: %w", name, oerr)
		}
		if data, err = MergeConfigJSON(data, overlay); err != nil {
			return Config{}, fmt.Errorf("%s: %w", name, err)
		}
	}
	return ParseConfig(data)
}

// ParseConfigWithOverlay merges overlay into base as an RFC 7396 JSON merge patch and
// parses the merged configuration.
func ParseConfigWithOverlay(base, overlay []byte) (Config, error) {
	merged, err := MergeConfigJSON(base, overlay)
	if err != nil {
		return Config{}, err
	}
	return ParseConfig(merged)
}

// MergeConfigJSON applies overlay to base as an RFC 7396 JSON merge patch.
func MergeConfigJSON(base, overlay []byte) ([]byte, error) {
	baseVal, err := decodeJSONValue(base)
	if err != nil {
		return nil, fmt.Errorf("parse config JSON: %w", err)
	}
	patchVal, err := decodeJSONValue(overlay)
	if err != nil {
		return nil, fmt.Errorf("parse platform config JSON: %w", err)
	}
	return json.Marshal(MergePatch(baseVal, patchVal))
}

// MergePatch applies an RFC 7396 JSON merge patch to target and returns the result.
// Objects merge recursively, null deletes a key, and every other value replaces.
func MergePatch(target, patch any) any {
	patchObj, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	targetObj, ok := target.(map[string]any)
	if !ok {
		targetObj = map[string]any{}
	} else {
		cp := make(map[string]any, len(targetObj))
		for k, v := range targetObj {
			cp[k] = v
		}
		targetObj = cp
	}
	for k, v := range patchObj {
		if v == nil {
			delete(targetObj, k)
			continue
		}
		targetObj[k] = MergePatch(targetObj[k], v)
	}
	return targetObj
}

func decodeJSONValue(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// ValidateIdentifier applies Tauri's bundle identifier rule: only ASCII letters, digits,
// hyphens, and periods (the identifier becomes CFBundleIdentifier, the Windows AppUserModelID
// seed, and the Linux desktop file id).
func ValidateIdentifier(id string) error {
	if id == "" {
		return errors.New("config: identifier is required")
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '.' {
			continue
		}
		return fmt.Errorf("config: identifier %q must contain only alphanumeric characters (A-Z, a-z, 0-9), hyphens (-), and periods (.)", id)
	}
	if strings.HasPrefix(id, ".") || strings.HasSuffix(id, ".") || strings.Contains(id, "..") {
		return fmt.Errorf("config: identifier %q must not start or end with a period or contain empty segments", id)
	}
	return nil
}

// FrontendURL returns the production page base for an HTTP(S) frontendDist.
// Files, directories and development server URLs are separate inputs.
func (b BuildConfig) FrontendURL() string {
	dist := strings.TrimSpace(b.FrontendDist)
	if len(b.FrontendDistFiles) > 0 || !strings.Contains(dist, "://") {
		return ""
	}
	u, err := porturl.Parse(dist)
	if err != nil || !u.HasHost() || (u.Scheme() != "https" && u.Scheme() != "http") {
		return ""
	}
	return u.AsStr()
}

func validateFrontendDist(b *BuildConfig) error {
	dist := strings.TrimSpace(b.FrontendDist)
	if strings.Contains(dist, "://") && b.FrontendURL() == "" {
		return fmt.Errorf("config: build.frontendDist must be an HTTP(S) URL, directory or list of files")
	}
	b.FrontendDist = dist
	for i, f := range b.FrontendDistFiles {
		f = strings.TrimSpace(f)
		if f == "" {
			return fmt.Errorf("config: build.frontendDist[%d] must not be empty", i)
		}
		b.FrontendDistFiles[i] = f
	}
	return nil
}

var (
	buildConfigType     = reflect.TypeOf(BuildConfig{})
	buildConfigWireType = reflect.TypeOf(buildConfigJSON{})
	hookCommandType     = reflect.TypeOf(HookCommand{})
	hookCommandObjType  = reflect.TypeOf(hookCommandObject{})
	rawMessageType      = reflect.TypeOf(json.RawMessage{})
	bundleResourcesType = reflect.TypeOf(BundleResources{})
	infoPlistType       = reflect.TypeOf(InfoPlistConfig{})
	pluginsConfigType   = reflect.TypeOf(PluginsConfig{})
	configType          = reflect.TypeOf(Config{})
	wixLanguageType     = reflect.TypeOf(WixLanguage{}) // validated by its UnmarshalJSON
)

// checkUnknownConfigKeys rejects keys Gouri does not implement, reporting every unknown
// JSON path, so an unsupported Tauri field can never be silently ignored.
func checkUnknownConfigKeys(data []byte) error {
	v, err := decodeJSONValue(data)
	if err != nil {
		return fmt.Errorf("parse config JSON: %w", err)
	}
	var unknown []string
	collectUnknownKeys(v, configType, "", &unknown)
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return fmt.Errorf("config: unsupported key(s) %s; Gouri does not implement them (remove them or see docs for the supported gouri.conf.json fields)", strings.Join(unknown, ", "))
}

func collectUnknownKeys(v any, t reflect.Type, path string, out *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t {
	case buildConfigType:
		t = buildConfigWireType
	case hookCommandType:
		t = hookCommandObjType
	case rawMessageType, bundleResourcesType, infoPlistType, wixLanguageType:
		return
	}
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := v.(map[string]any)
		if !ok {
			return
		}
		fields := make(map[string]reflect.Type, t.NumField())
		// encoding/json promotes the exported fields of an untagged
		// embedded struct, including WindowBehavior on WindowOptions.
		for _, f := range reflect.VisibleFields(t) {
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "-" || !f.IsExported() || f.Anonymous && name == "" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			fields[name] = f.Type
		}
		for key, child := range obj {
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			ft, ok := fields[key]
			if !ok {
				// plugins is an open map in Tauri: unknown plugin names are app-defined
				// plugin configs (PluginsConfig.Other), not typos of Gouri keys.
				if t != pluginsConfigType {
					*out = append(*out, childPath)
				}
				continue
			}
			collectUnknownKeys(child, ft, childPath, out)
		}
	case reflect.Slice, reflect.Array:
		arr, ok := v.([]any)
		if !ok {
			return
		}
		for i, child := range arr {
			collectUnknownKeys(child, t.Elem(), fmt.Sprintf("%s[%d]", path, i), out)
		}
	}
}
