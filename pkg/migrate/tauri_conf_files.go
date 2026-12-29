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

	"github.com/choism4/gouri/internal/json5"
	"github.com/choism4/gouri/pkg/core"
)

// tauriPlatforms lists the platforms whose tauri.<platform>.conf.json overlays
// are translated into gouri.<platform>.conf.json overlays.
var tauriPlatforms = []string{"macos", "windows", "linux", "ios", "android"}

// tauriConfigFile is a Tauri configuration file decoded into a generic JSON value.
type tauriConfigFile struct {
	Path   string
	Value  map[string]any
	source []byte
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

// readTauriConfigFile parses a JSON, JSON5 or TOML Tauri config file into a generic value.
// Keys are kept as written (as tauri-utils' parse_value does); aliases are resolved after
// merging by normalizeTauriConfigKeys.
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
	// Ordinary maps lose insertion order. Keep the original input only
	// until translation finishes. TOML tables have sorted keys.
	if strings.HasSuffix(p, ".toml") {
		data = jsonBytes
	}
	return tauriConfigFile{Path: p, Value: v, source: bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))}, nil
}

func tauriConfigBytesToJSON(name string, data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	switch {
	case strings.HasSuffix(name, ".toml"):
		v, err := parseTOML(data)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		out, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		return out, nil
	case strings.HasSuffix(name, ".json5"):
		out, err := json5.ToJSON(data)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		return out, nil
	default:
		// Like tauri-utils with config-json5 (enabled in tauri-cli), a .json file may hold
		// valid JSON5; if that fails too, the JSON error is reported.
		if json.Valid(data) {
			return data, nil
		}
		if out, err := json5.ToJSON(data); err == nil {
			return out, nil
		}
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

// Additional window options use the same field names in the Tauri source,
// the generated project and the desktop adapter.
var windowBehaviorKeys = keys(
	"x", "y", "maxWidth", "maxHeight", "preventOverflow", "closable", "focus", "focusable", "maximized",
	"alwaysOnBottom", "visibleOnAllWorkspaces", "contentProtected", "windowClassname", "noRedirectionBitmap",
	"tabbingIdentifier", "additionalBrowserArgs", "incognito", "parent", "proxyUrl", "zoomHotkeysEnabled",
	"browserExtensionsEnabled", "browserAcceleratorKeys", "devtools", "javascriptDisabled", "allowLinkPreview", "disableInputAccessoryView",
	"dataDirectory", "dataStoreIdentifier", "profileIdentifier", "scrollBarStyle", "limitNavigationsToAppBoundDomains",
	"activityName", "createdByActivityName", "requestedBySceneIdentifier", "generalAutofillEnabled", "onNewWindow",
)

var tauriWindowSpec = &tauriKeySpec{Children: withChildren(keys(
	"windowEffects", "create", "label", "title", "width", "height", "minWidth", "minHeight", "resizable", "visible",
	"titleBarStyle", "hiddenTitle", "transparent", "decorations", "alwaysOnTop", "skipTaskbar",
	"shadow", "maximizable", "minimizable", "center", "theme", "trafficLightPosition",
	"vibrancy", "userAgent", "disableIpc", "url", "dragDropEnabled", "useHttpsScheme",
	"backgroundColor", "fullscreen", "acceptFirstMouse", "backgroundThrottling",
), windowBehaviorKeys)}

var tauriMacOSBundleSpec = &tauriKeySpec{Children: keys(
	"frameworks", "signingIdentity", "entitlements", "hardenedRuntime", "infoPlist", "minimumSystemVersion",
	"bundleName", "bundleVersion", "exceptionDomain", "files", "providerShortName", "dmg",
)}

// tauriUpdaterSpec is the updater plugin block, read from plugins.updater (v2) and
// tauri.updater (v1) alike.
var tauriUpdaterSpec = &tauriKeySpec{Children: withChildren(
	keys("pubkey", "endpoints", "requireSignedVersion", "allowDowngrades", "dangerousInsecureTransportProtocol",
		"dangerousAcceptInvalidCerts", "dangerousAcceptInvalidHostnames"),
	map[string]*tauriKeySpec{"windows": {Children: keys("installMode", "installerArgs")}},
)}

// tauriConfigSpec lists every tauri.conf.json key gouri migrate translates. Any other
// key with a non-default value is reported as a warning so nothing is dropped silently.
var tauriConfigSpec = &tauriKeySpec{Children: withChildren(keys("$schema", "mainBinaryName", "productName", "version", "identifier"), map[string]*tauriKeySpec{
	// withGlobalTauri (app in v2, build in v1) is translated to gouri.conf.json app.withGlobalTauri.
	"build": {Children: withChildren(keys("devUrl", "frontendDist", "features", "removeUnusedCommands", "additionalWatchFolders", "beforeDevCommand", "beforeBuildCommand", "beforeBundleCommand", "devPath", "distDir", "withGlobalTauri"), map[string]*tauriKeySpec{
		"windows": {Children: keys("staticVCRuntime")},
		"runner":  {Children: keys("cmd", "args", "cwd")},
	})},
	"app": {Children: map[string]*tauriKeySpec{
		"appDirectoriesOverride":       {Children: keys("config", "data", "localData", "cache", "log")},
		"enableGTKAppId":               leafKey,
		"androidTauriProtocolHostname": leafKey,
		"withGlobalTauri":              leafKey,
		"macOSPrivateApi":              leafKey,
		"trayIcon":                     {Children: keys("id", "iconPath", "iconAsTemplate", "iconIsTemplate", "menuOnLeftClick", "showMenuOnLeftClick", "showMenuOnRightClick", "title", "tooltip", "autosaveName")},
		"windows":                      {Elem: tauriWindowSpec},
		"security":                     {Children: keys("pattern", "csp", "devCsp", "freezePrototype", "headers", "capabilities", "assetProtocol", "dangerousDisableAssetCspModification")},
	}},
	"bundle": {Children: withChildren(keys("active", "useLocalToolsDir", "icon", "resources", "frameworks", "externalBin", "createUpdaterArtifacts",
		"targets", "category", "publisher", "homepage", "copyright", "shortDescription", "longDescription", "license", "licenseFile"), map[string]*tauriKeySpec{
		"fileAssociations": {Elem: &tauriKeySpec{Children: withChildren(
			keys("ext", "contentTypes", "name", "description", "role", "mimeType", "rank", "androidIntentActionFilters"),
			map[string]*tauriKeySpec{"exportedType": {Children: keys("identifier", "conformsTo")}},
		)}},
		"macOS":   tauriMacOSBundleSpec,
		"iOS":     {Children: keys("template", "frameworks", "developmentTeam", "bundleVersion", "minimumSystemVersion", "infoPlist")},
		"android": {Children: keys("minSdkVersion", "versionCode", "autoIncrementVersionCode", "debugApplicationIdSuffix")},
		"linux": {Children: map[string]*tauriKeySpec{
			"deb": {Children: keys("depends", "recommends", "provides", "conflicts", "replaces", "files", "section", "priority",
				"changelog", "desktopTemplate", "preInstallScript", "postInstallScript", "preRemoveScript", "postRemoveScript", "compression")},
			"rpm": {Children: keys("depends", "recommends", "provides", "conflicts", "obsoletes", "release", "epoch", "files",
				"desktopTemplate", "preInstallScript", "postInstallScript", "preRemoveScript", "postRemoveScript", "compression")},
			"pacman":   {Children: keys("pkgname", "pkgrel", "epoch", "maintainer", "depends", "optdepends", "provides", "conflicts", "replaces", "files", "desktopTemplate", "install", "changelog", "source")},
			"appimage": {Children: keys("bundleMediaFramework", "files")},
		}},
		"windows": {Children: withChildren(keys("webviewInstallMode", "minimumWebview2Version", "allowDowngrades", "bundleVCRuntime", "digestAlgorithm", "certificateThumbprint", "timestampUrl", "tsp", "signCommand"), map[string]*tauriKeySpec{
			"wix": {Children: keys("upgradeCode", "version", "language", "template", "fragmentPaths", "componentGroupRefs",
				"componentRefs", "featureGroupRefs", "featureRefs", "mergeRefs", "enableElevatedUpdateTask", "bannerPath",
				"dialogImagePath", "fipsCompliant")},
			"nsis": {Children: keys("template", "installerTarget", "headerImage", "sidebarImage", "installerIcon", "uninstallerIcon",
				"uninstallerHeaderImage", "installMode", "languages", "customLanguageFiles", "displayLanguageSelector", "compression",
				"startMenuFolder", "installerHooks", "minimumWebview2Version")},
		})},
	})},
	"plugins": {Children: map[string]*tauriKeySpec{
		"updater":   tauriUpdaterSpec,
		"deep-link": {Children: keys("desktop")},
		"cli":       leafKey,
		"fs":        leafKey,
		"http":      leafKey,
		"sql":       leafKey,
		"opener":    leafKey,
		"shell":     leafKey,
	}},
	// Tauri v1 fallbacks.
	"package": {Children: keys("productName", "version")},
	"tauri": {Children: map[string]*tauriKeySpec{
		"bundle": {Children: withChildren(keys("identifier", "icon", "resources"), map[string]*tauriKeySpec{
			"macOS": tauriMacOSBundleSpec,
		})},
		"updater":  tauriUpdaterSpec,
		"windows":  {Elem: tauriWindowSpec},
		"security": {Children: keys("csp", "freezePrototype", "assetProtocol", "dangerousDisableAssetCspModification")},
	}},
})}

// tauriDefaults holds Tauri v2 schema defaults (keyed by path with [] for array elements)
// for keys Gouri does not translate. A key set to its default changes nothing, so it is
// not reported.
var tauriDefaults = map[string]any{
	"build.additionalWatchFolders": []any{},
	"tauri.bundle.active":          true,
	"tauri.bundle.targets":         "all",
	"tauri.allowlist":              nil,
}

// tauriKeyHints explains the consequence of dropping specific Tauri keys.
var tauriKeyHints = map[string]string{
	"build.additionalWatchFolders": "gouri dev only watches the backend directory",
	"build.beforeBundleCommand":    "gouri build has no separate bundle step",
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
		} else if pattern == "plugins" {
			msg = fmt.Sprintf("%s: %s is not supported automatically. Its settings were preserved for the Go plugin implementation", fileName, childPath)
		} else if strings.HasPrefix(childPattern, "plugins.deep-link.") {
			msg = fmt.Sprintf("%s: %s was preserved. Only desktop schemes are translated for packaging", fileName, childPath)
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

// tauriFreeFormKeys are config objects whose keys are user data (plugin configs, CSP
// directives, HTTP headers, path maps) rather than Config struct fields, so serde aliases
// never apply inside them.
var tauriFreeFormKeys = map[string]bool{
	"plugins":                                 true,
	"app.security.csp":                        true,
	"app.security.devCsp":                     true,
	"app.security.headers":                    true,
	"app.security.capabilities":               true,
	"bundle.resources":                        true,
	"bundle.macOS.files":                      true,
	"bundle.linux.deb.files":                  true,
	"bundle.linux.pacman.files":               true,
	"bundle.linux.rpm.files":                  true,
	"bundle.linux.appimage.files":             true,
	"bundle.windows.nsis.customLanguageFiles": true,
}

// normalizeTauriConfigKeys rewrites serde alias keys (for example the kebab-case keys of a
// Tauri.toml) to their canonical camelCase names, which is what deserializing into
// tauri-utils' Config does. Like serde, it rejects an object that sets both an alias and
// its canonical key.
func normalizeTauriConfigKeys(fileName string, cfg map[string]any) (map[string]any, error) {
	out, err := normalizeTauriValue(cfg, "")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", fileName, err)
	}
	obj, _ := out.(map[string]any)
	return obj, nil
}

func normalizeTauriValue(v any, path string) (any, error) {
	switch x := v.(type) {
	case map[string]any:
		if tauriFreeFormKeys[path] {
			return x, nil
		}
		out := make(map[string]any, len(x))
		origin := make(map[string]string, len(x))
		names := make([]string, 0, len(x))
		for k := range x {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			canonical := k
			// WiX language names are map keys, but each entry is a
			// WixLanguageConfig with its own locale-path alias.
			if c, ok := tauriConfigKeyAliases[k]; ok && path != "bundle.windows.wix.language" {
				canonical = c
			}
			if prev, dup := origin[canonical]; dup {
				return nil, fmt.Errorf("duplicate field %q: both %q and %q are set", joinTauriPath(path, canonical), prev, k)
			}
			origin[canonical] = k
			child, err := normalizeTauriValue(x[k], joinTauriPath(path, canonical))
			if err != nil {
				return nil, err
			}
			out[canonical] = child
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			child, err := normalizeTauriValue(e, path+"[]")
			if err != nil {
				return nil, err
			}
			out[i] = child
		}
		return out, nil
	default:
		return v, nil
	}
}

func joinTauriPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}
