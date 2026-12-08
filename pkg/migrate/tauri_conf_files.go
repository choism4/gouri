package migrate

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

	"github.com/choism4/gouri/pkg/core"
)

// tauriPlatforms lists the desktop platforms whose tauri.<platform>.conf.json overlays
// are translated into gouri.<platform>.conf.json overlays.
var tauriPlatforms = []string{"macos", "windows", "linux"}

// tauriConfigFile is a Tauri configuration file decoded into a generic JSON value.
type tauriConfigFile struct {
	Path  string
	Value map[string]any
}

// findTauriConfigFile locates the base Tauri config in dir following Tauri's lookup order
// (tauri.conf.json, tauri.conf.json5, Tauri.toml).
func findTauriConfigFile(dir string) (string, error) {
	for _, name := range []string{"tauri.conf.json", "tauri.conf.json5", "Tauri.toml"} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("read tauri.conf.json: no tauri.conf.json, tauri.conf.json5, or Tauri.toml in %s: %w", dir, fs.ErrNotExist)
}

// hasTauriConfigFile reports whether dir contains a base Tauri config file.
func hasTauriConfigFile(dir string) bool {
	_, err := findTauriConfigFile(dir)
	return err == nil
}

// findTauriPlatformConfigFile returns the overlay for platform, or "" when none exists.
func findTauriPlatformConfigFile(dir, platform string) string {
	for _, name := range []string{
		"tauri." + platform + ".conf.json",
		"tauri." + platform + ".conf.json5",
		"Tauri." + platform + ".toml",
	} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// readTauriConfigFile parses a JSON or JSON5 Tauri config file. TOML is rejected with an
// explicit error instead of being misread.
func readTauriConfigFile(p string) (tauriConfigFile, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return tauriConfigFile{}, fmt.Errorf("read %s: %w", filepath.Base(p), err)
	}
	jsonBytes, err := tauriConfigBytesToJSON(filepath.Base(p), data)
	if err != nil {
		return tauriConfigFile{}, err
	}
	v, err := decodeGenericObject(jsonBytes)
	if err != nil {
		return tauriConfigFile{}, fmt.Errorf("parse %s: %w", filepath.Base(p), err)
	}
	return tauriConfigFile{Path: p, Value: v}, nil
}

func tauriConfigBytesToJSON(name string, data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	switch {
	case strings.HasSuffix(name, ".toml"):
		return nil, fmt.Errorf("%s: TOML Tauri configs are not supported by gouri migrate; convert it to tauri.conf.json (same keys, JSON syntax) and run gouri migrate again", name)
	case strings.HasSuffix(name, ".json5"):
		out, err := json5ToJSON(data)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		return out, nil
	default:
		return data, nil
	}
}

func decodeGenericObject(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("top-level value must be a JSON object")
	}
	return obj, nil
}

// jsonMergeDiff returns an RFC 7396 merge patch that turns base into target.
func jsonMergeDiff(base, target any) (any, bool) {
	return core.MergeDiff(base, target)
}

// tauriKeySpec describes how gouri migrate treats a Tauri config key. A nil Children map
// with Leaf=true means the key's whole value is translated; Children lists the nested keys
// that are translated (all others are reported). Elem applies to every array element.
type tauriKeySpec struct {
	Leaf     bool
	Children map[string]*tauriKeySpec
	Elem     *tauriKeySpec
}

var leafKey = &tauriKeySpec{Leaf: true}

func keys(names ...string) map[string]*tauriKeySpec {
	m := make(map[string]*tauriKeySpec, len(names))
	for _, n := range names {
		m[n] = leafKey
	}
	return m
}

func withChildren(base map[string]*tauriKeySpec, extra map[string]*tauriKeySpec) map[string]*tauriKeySpec {
	for k, v := range extra {
		base[k] = v
	}
	return base
}

var tauriWindowSpec = &tauriKeySpec{Children: keys(
	"label", "title", "width", "height", "minWidth", "minHeight", "resizable", "visible",
	"titleBarStyle", "hiddenTitle", "transparent", "decorations", "alwaysOnTop", "skipTaskbar",
	"shadow", "maximizable", "minimizable", "center", "theme", "trafficLightPosition",
	"vibrancy", "userAgent", "disableIpc", "url", "dragDropEnabled",
)}

var tauriMacOSBundleSpec = &tauriKeySpec{Children: keys(
	"frameworks", "signingIdentity", "entitlements", "hardenedRuntime", "infoPlist", "minimumSystemVersion",
)}

// tauriUpdaterSpec is the updater plugin block, read from plugins.updater (v2) and
// tauri.updater (v1) alike.
var tauriUpdaterSpec = &tauriKeySpec{Children: withChildren(
	keys("pubkey", "endpoints", "requireSignedVersion", "allowDowngrades"),
	map[string]*tauriKeySpec{"windows": {Children: keys("installMode", "installerArgs")}},
)}

// tauriConfigSpec lists every tauri.conf.json key gouri migrate translates. Any other
// key with a non-default value is reported as a warning so nothing is dropped silently.
var tauriConfigSpec = &tauriKeySpec{Children: withChildren(keys("$schema", "productName", "version", "identifier"), map[string]*tauriKeySpec{
	// withGlobalTauri (app in v2, build in v1) is not supported; translateConfig warns about
	// it on its own, so the generic untranslated-key report must not repeat it.
	"build": {Children: keys("devUrl", "frontendDist", "beforeDevCommand", "beforeBuildCommand", "devPath", "distDir", "withGlobalTauri")},
	"app": {Children: map[string]*tauriKeySpec{
		"withGlobalTauri": leafKey,
		"windows":         {Elem: tauriWindowSpec},
		"security":        {Children: keys("csp")},
	}},
	"bundle": {Children: withChildren(keys("icon", "resources", "frameworks"), map[string]*tauriKeySpec{
		"macOS": tauriMacOSBundleSpec,
	})},
	"plugins": {Children: map[string]*tauriKeySpec{
		"updater":   tauriUpdaterSpec,
		"deep-link": {Children: keys("desktop")},
	}},
	// Tauri v1 fallbacks.
	"package": {Children: keys("productName", "version")},
	"tauri": {Children: map[string]*tauriKeySpec{
		"bundle": {Children: withChildren(keys("identifier", "icon", "resources"), map[string]*tauriKeySpec{
			"macOS": tauriMacOSBundleSpec,
		})},
		"updater":  tauriUpdaterSpec,
		"windows":  {Elem: tauriWindowSpec},
		"security": {Children: keys("csp")},
	}},
})}

// tauriDefaults holds Tauri v2 schema defaults (keyed by path with [] for array elements)
// for keys Gouri does not translate. A key set to its default changes nothing, so it is
// not reported.
var tauriDefaults = map[string]any{
	"app.windows[].create":                              true,
	"app.windows[].focus":                               true,
	"app.windows[].focusable":                           true,
	"app.windows[].closable":                            true,
	"app.windows[].browserAcceleratorKeys":              true,
	"app.windows[].allowLinkPreview":                    true,
	"app.windows[].generalAutofillEnabled":              true,
	"app.windows[].scrollBarStyle":                      "default",
	"app.windows[].onNewWindow":                         map[string]any{"action": "deny"},
	"app.security.pattern":                              map[string]any{"use": "brownfield"},
	"app.security.assetProtocol":                        map[string]any{"enable": false, "scope": []any{}},
	"app.security.assetProtocol.enable":                 false,
	"bundle.active":                                     true,
	"bundle.targets":                                    "all",
	"bundle.macOS.dmg":                                  nil,
	"build.windows":                                     map[string]any{"staticVCRuntime": true},
	"build.additionalWatchFolders":                      []any{},
	"tauri.bundle.active":                               true,
	"tauri.bundle.targets":                              "all",
	"tauri.allowlist":                                   nil,
	"app.security.dangerousDisableAssetCspModification": false,
}

// tauriKeyHints explains the consequence of dropping specific Tauri keys.
var tauriKeyHints = map[string]string{
	"app.security.pattern":          "the isolation pattern is not implemented, so IPC messages are not routed through the isolation iframe",
	"app.security.capabilities":     "inline capabilities are not migrated; move them into src-tauri/capabilities/*.json and map them to Gouri IPCPolicy",
	"app.security.assetProtocol":    "the asset: protocol is not implemented; serve files through gouri:// or plugin:fs",
	"app.security.freezePrototype":  "Object.prototype is not frozen",
	"app.security.devCsp":           "the development CSP is not applied; app.security.csp is used in dev and production",
	"app.security.headers":          "custom response headers are not sent",
	"app.trayIcon":                  "configure the tray at runtime with pkg/plugin/tray",
	"app.macOSPrivateApi":           "macOS private APIs are not enabled",
	"app.windows[].create":          "Gouri creates every configured window at startup",
	"bundle.externalBin":            "sidecar binaries are not bundled",
	"bundle.createUpdaterArtifacts": "gouri build does not emit updater archives or .sig files",
	"bundle.targets":                "gouri build emits a macOS .app (+ optional .dmg), a Windows .exe folder, or a Linux folder with a .desktop entry",
	"bundle.fileAssociations":       "file associations are not registered",
	"mainBinaryName":                "the binary name is derived from productName",
	"build.additionalWatchFolders":  "gouri dev only watches the backend directory",
	"build.beforeBundleCommand":     "gouri build has no separate bundle step",
	"build.runner":                  "Gouri builds with the Go toolchain",
	"build.features":                "Cargo features do not apply to the Go backend",
}

// reportUntranslatedTauriKeys walks a Tauri config and returns one warning per key that is
// present with a non-default value but not translated into gouri.conf.json.
func reportUntranslatedTauriKeys(fileName string, cfg map[string]any) []string {
	var out []string
	walkTauriKeys(cfg, tauriConfigSpec, "", "", fileName, &out)
	sort.Strings(out)
	return out
}

func walkTauriKeys(v any, spec *tauriKeySpec, path, pattern, fileName string, out *[]string) {
	if spec == nil || spec.Leaf {
		return
	}
	if spec.Elem != nil {
		arr, ok := v.([]any)
		if !ok {
			return
		}
		for i, child := range arr {
			walkTauriKeys(child, spec.Elem, fmt.Sprintf("%s[%d]", path, i), pattern+"[]", fileName, out)
		}
		return
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return
	}
	for key, child := range obj {
		childPath, childPattern := key, key
		if path != "" {
			childPath = path + "." + key
			childPattern = pattern + "." + key
		}
		if sub, ok := spec.Children[key]; ok {
			walkTauriKeys(child, sub, childPath, childPattern, fileName, out)
			continue
		}
		if isTauriDefaultValue(childPattern, child) {
			continue
		}
		msg := fmt.Sprintf("%s: %s is not supported by Gouri and was not migrated", fileName, childPath)
		if hint := tauriKeyHints[childPattern]; hint != "" {
			msg += " (" + hint + ")"
		} else if strings.HasPrefix(childPattern, "plugins.") {
			msg += " (plugin configuration is not translated; configure the matching Gouri plugin in Go)"
		}
		*out = append(*out, msg)
	}
}

func isTauriDefaultValue(pattern string, v any) bool {
	if def, ok := tauriDefaults[pattern]; ok {
		if def == nil {
			return v == nil
		}
		return jsonValuesEqual(def, v)
	}
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func jsonValuesEqual(a, b any) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	av, err1 := decodeAny(ab)
	bv, err2 := decodeAny(bb)
	return err1 == nil && err2 == nil && reflect.DeepEqual(av, bv)
}

func decodeAny(data []byte) (any, error) {
	var v any
	err := json.Unmarshal(data, &v)
	return v, err
}
