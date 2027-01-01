package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/hbs"
	"github.com/choism4/gouri/pkg/core"
)

// The MSI installer is tauri-bundler's: its main.wxs template, localization strings,
// language table and elevated-update-task files (wix_template/, unchanged), rendered with
// the variables tauri-bundler's msi::build_wix_app_installer passes, compiled with WiX v3
// candle and linked with light once per bundle.windows.wix.language, with light's ICE
// validation running.

//go:embed wix_template/main.wxs wix_template/default-locale-strings.xml wix_template/languages.json wix_template/update-task.xml wix_template/install-task.ps1 wix_template/uninstall-task.ps1
var wixTemplateFS embed.FS

// wixLanguageMeta is an entry of tauri-bundler's languages.json.
type wixLanguageMeta struct {
	LangID    int `json:"langId"`
	ASCIICode int `json:"asciiCode"`
}

func wixLanguageTable() (map[string]wixLanguageMeta, error) {
	b, err := wixTemplateFS.ReadFile("wix_template/languages.json")
	if err != nil {
		return nil, err
	}
	var m map[string]wixLanguageMeta
	return m, json.Unmarshal(b, &m)
}

// msiOptions is bundle.windows.wix resolved and validated.
type msiOptions struct {
	cfg             core.WixConfig
	version         string
	languages       []core.WixLanguageEntry
	webviewMode     string
	webviewSilent   bool
	allowDowngrades bool
	minimumWebview2 string
}

func resolveMSIOptions(cfg core.Config) (msiOptions, error) {
	var o msiOptions
	if cfg.Bundle.Windows != nil && cfg.Bundle.Windows.Wix != nil {
		o.cfg = *cfg.Bundle.Windows.Wix
	}
	if _, err := wixUpgradeCode(cfg); err != nil {
		return o, err
	}
	var err error
	if o.cfg.Version != "" {
		o.version = o.cfg.Version
		if err := validateWixVersion(o.version); err != nil {
			return o, fmt.Errorf("bundle.windows.wix.version: %w", err)
		}
	} else if o.version, err = msiVersion(cfg.Version); err != nil {
		return o, err
	}
	o.languages = o.cfg.Language.Entries()
	table, err := wixLanguageTable()
	if err != nil {
		return o, err
	}
	for _, l := range o.languages {
		if _, ok := table[l.Language]; !ok {
			known := make([]string, 0, len(table))
			for k := range table {
				known = append(known, k)
			}
			sort.Strings(known)
			return o, fmt.Errorf("bundle.windows.wix.language %q is not one of %s", l.Language, strings.Join(known, ", "))
		}
	}
	if o.webviewMode, o.webviewSilent, err = webviewInstallMode(cfg); err != nil {
		return o, err
	}
	o.allowDowngrades = true
	if cfg.Bundle.Windows != nil {
		if cfg.Bundle.Windows.AllowDowngrades != nil {
			o.allowDowngrades = *cfg.Bundle.Windows.AllowDowngrades
		}
		o.minimumWebview2 = cfg.Bundle.Windows.MinimumWebview2Version
	}
	return o, nil
}

// validateWixVersion is tauri-bundler's validate_wix_version for bundle.windows.wix.version.
func validateWixVersion(v string) error {
	parts := strings.Split(v, ".")
	if len(parts) < 3 || len(parts) > 4 {
		return fmt.Errorf("%q is not major.minor.patch or major.minor.patch.build", v)
	}
	limits := []uint64{255, 255, 65535, 65535}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return fmt.Errorf("%q is not major.minor.patch or major.minor.patch.build", v)
		}
		if n > limits[i] {
			return fmt.Errorf("%q: the fields are limited to 255.255.65535.65535", v)
		}
	}
	return nil
}

// msiVersion is tauri-bundler's convert_version: X.Y.Z, plus a numeric pre-release or build
// metadata as the fourth field. MSI limits the fields to 255.255.65535.65535.
func msiVersion(v string) (string, error) {
	core, build, _ := strings.Cut(v, "+")
	core, pre, _ := strings.Cut(core, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("version %q is not semver", v)
	}
	limits := []int{255, 255, 65535}
	for i, p := range parts {
		var n int
		if _, err := fmt.Sscanf(p, "%d", &n); err != nil || fmt.Sprint(n) != p || n > limits[i] {
			return "", fmt.Errorf("version %q: MSI versions need major and minor at most 255 and patch at most 65535", v)
		}
	}
	extra := build
	if extra == "" {
		extra = pre
	}
	if extra == "" {
		return core, nil
	}
	var n int
	if _, err := fmt.Sscanf(extra, "%d", &n); err != nil || fmt.Sprint(n) != extra || n > 65535 {
		return "", fmt.Errorf("version %q: the pre-release or build metadata must be numeric and at most 65535 for the msi target", v)
	}
	return fmt.Sprintf("%s.%d", core, n), nil
}

// xmlText escapes s for XML text and attribute values.
func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return strings.NewReplacer(`"`, "&quot;", "'", "&apos;", "&#34;", "&quot;", "&#39;", "&apos;").Replace(b.String())
}

// wixSafe rejects text WiX's preprocessor or binder would expand ($(var.x), !(loc.x)).
func wixSafe(key, s string) error {
	if strings.Contains(s, "$(") || strings.Contains(s, "!(") {
		return fmt.Errorf("%s %q contains $( or !(, which WiX expands", key, s)
	}
	return nil
}

// wixIdentifier is tauri-bundler's wix_identifier.
func wixIdentifier(id string) string {
	var b strings.Builder
	for _, c := range strings.ReplaceAll(id, "-", "_") {
		if c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.') {
			b.WriteRune(c)
		}
	}
	s := b.String()
	if s == "" || !(s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z' || s[0] == '_') {
		s = "_" + s
	}
	return s
}

// licenseRTF is tauri-bundler's plain-text-to-RTF conversion for the license dialog, with
// RTF control characters and non-ASCII text escaped.
func licenseRTF(text string) string {
	var body strings.Builder
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch {
		case r == '\n':
			body.WriteString(`\par `)
		case r == '\\' || r == '{' || r == '}':
			body.WriteByte('\\')
			body.WriteRune(r)
		case r < 0x80:
			body.WriteRune(r)
		case r <= 0xffff:
			fmt.Fprintf(&body, `\u%d?`, int16(r))
		default:
			r -= 0x10000
			fmt.Fprintf(&body, `\u%d?\u%d?`, int16(0xd800+(r>>10)), int16(0xdc00+(r&0x3ff)))
		}
	}
	return "{\\rtf1\\ansi\\ansicpg1252\\deff0\\nouicompat\\deflang1033{\\fonttbl{\\f0\\fnil\\fcharset0 Calibri;}}\n" +
		"{\\*\\generator Riched20 10.0.18362}\\viewkind4\\uc1\n" +
		"\\pard\\sa200\\sl276\\slmult1\\f0\\fs22\\lang9 " + body.String() + "\\par\n}\n"
}

// htmlEscape is handlebars-rust's default escape, which tauri-bundler's update-task.xml uses.
func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;", "`", "&#x60;", "=", "&#x3D;").Replace(s)
}

// wixLocale is tauri-bundler's per-language .wxl: the configured localePath (or an empty
// localization for the culture) plus its default strings for every id it leaves unset.
func wixLocale(appDir string, entry core.WixLanguageEntry, meta wixLanguageMeta, productName string) (string, error) {
	contents := fmt.Sprintf(`<WixLocalization Culture="%s" xmlns="http://schemas.microsoft.com/wix/2006/localization"></WixLocalization>`, strings.ToLower(entry.Language))
	if entry.LocalePath != "" {
		p := filepath.FromSlash(entry.LocalePath)
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("bundle.windows.wix.language.%s.localePath: %w", entry.Language, err)
		}
		contents = string(b)
	}
	defaults, err := wixTemplateFS.ReadFile("wix_template/default-locale-strings.xml")
	if err != nil {
		return "", err
	}
	strs := strings.NewReplacer("__language__", strconv.Itoa(meta.LangID), "__codepage__", strconv.Itoa(meta.ASCIICode),
		"__productName__", xmlText(productName)).Replace(string(defaults))
	var unset strings.Builder
	for _, line := range strings.Split(strs, "\n") {
		if line == "" {
			continue
		}
		id := strings.TrimPrefix(line[:strings.Index(line, ">")], "<String ")
		if !strings.Contains(contents, id) {
			unset.WriteString(line)
		}
	}
	if !strings.Contains(contents, "</WixLocalization>") {
		return "", fmt.Errorf("bundle.windows.wix.language.%s.localePath is not a WiX localization (no </WixLocalization>)", entry.Language)
	}
	return strings.Replace(contents, "</WixLocalization>", unset.String()+"</WixLocalization>", 1), nil
}

// wixResourceDir is tauri-bundler's ResourceDirectory: files and subdirectories rendered
// as WiX Directory/Component/File elements.
type wixResourceDir struct {
	files []wixResourceFile
	dirs  map[string]*wixResourceDir
}

type wixResourceFile struct {
	id, guid, source, name string
}

func (d *wixResourceDir) render(name string, ids *[]string, idFor func(string) string, rel string) string {
	var b strings.Builder
	for _, f := range d.files {
		nameAttr := ""
		if f.name != "" {
			nameAttr = fmt.Sprintf(`Name="%s" `, xmlText(f.name))
		}
		fmt.Fprintf(&b, `<Component Id="%s" Guid="%s" Win64="$(var.Win64)" KeyPath="yes"><File Id="PathFile_%s" Source="%s" %s/></Component>`,
			f.id, f.guid, f.id, xmlText(f.source), nameAttr)
		*ids = append(*ids, f.id)
	}
	names := make([]string, 0, len(d.dirs))
	for n := range d.dirs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		b.WriteString(d.dirs[n].render(n, ids, idFor, path.Join(rel, n)))
	}
	if name == "" {
		return b.String()
	}
	return fmt.Sprintf(`<Directory Id="%s" Name="%s">%s</Directory>`, idFor("dir:"+rel), xmlText(name), b.String())
}

// wixBinary is tauri-bundler's Binary: a sidecar installed next to the executable.
type wixBinary struct {
	ID   string `json:"id"`
	GUID string `json:"guid"`
	Path string `json:"path"`
}

// msiExtensionPattern finds the WiX extensions a source uses, as tauri-bundler does.
var msiExtensionPattern = regexp.MustCompile(`"http://schemas.microsoft.com/wix/(\w+)"`)

// msiLightArgs are light's arguments for one language; ICE validation stays on (no -sval).
func msiLightArgs(exts []string, language, out string, wixobjs []string) []string {
	args := []string{"-nologo"}
	for _, e := range exts {
		args = append(args, "-ext", e)
	}
	cultures := strings.ToLower(language)
	if language != "en-US" {
		cultures += ";en-US"
	}
	args = append(args, "-o", out, "-cultures:"+cultures, "-loc", "locale.wxl")
	return append(args, wixobjs...)
}

// wixEnv is tauri-bundler's clear_env_for_wix: candle and light see only SYSTEMROOT, TMP,
// TEMP and TAURI* variables.
func wixEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		k = strings.ToUpper(k)
		if k == "SYSTEMROOT" || k == "TMP" || k == "TEMP" || strings.HasPrefix(k, "TAURI") {
			env = append(env, kv)
		}
	}
	return env
}

// findWix returns WiX v3's candle and light: on PATH, under %WIX%, or in Program Files.
func findWix() (candle, light string, err error) {
	var wixDirs []string
	if wix := os.Getenv("WIX"); wix != "" {
		wixDirs = append(wixDirs, filepath.Join(wix, "bin"))
	}
	wixDirs = append(wixDirs, filepath.Join(os.Getenv("ProgramFiles(x86)"), "WiX Toolset v3.14", "bin"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "WiX Toolset v3.11", "bin"))
	if candle, err = findWindowsTool("candle", wixDirs...); err != nil {
		return "", "", errors.New("building the MSI installer needs WiX Toolset v3 (candle and light) on PATH or under %WIX%")
	}
	if light, err = findWindowsTool("light", filepath.Dir(candle)); err != nil {
		return "", "", errors.New("building the MSI installer needs WiX Toolset v3 light next to candle")
	}
	return candle, light, nil
}

// buildMSI writes <productName>_<version>_<arch>_<language>.msi into outDir for each
// bundle.windows.wix.language (en-US by default) with WiX v3 candle and light.
func buildMSI(appDir, outDir string, cfg core.Config, app builtApp, goarch string, stderr io.Writer) ([]string, error) {
	arch, err := windowsInstallerArch(goarch)
	if err != nil {
		return nil, err
	}
	opts, err := resolveMSIOptions(cfg)
	if err != nil {
		return nil, err
	}
	tools, err := installerToolsDir(appDir, app.dir, cfg.Bundle)
	if err != nil {
		return nil, err
	}
	candle, light, err := resolveOrDownloadWix(tools, stderr)
	if err != nil {
		return nil, err
	}
	toolDir := filepath.Dir(candle)
	work, err := os.MkdirTemp(outDir, ".gouri-msi-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	tpl, raw, err := msiTemplateData(appDir, work, cfg, app, arch, opts)
	if err != nil {
		return nil, err
	}
	main, err := renderMSITemplate(tpl, raw, work, opts)
	if err != nil {
		return nil, err
	}
	mainPath := filepath.Join(work, "main.wxs")
	if err := os.WriteFile(mainPath, []byte(main), 0o644); err != nil {
		return nil, err
	}

	// candle each input (main.wxs and bundle.windows.wix.fragmentPaths) with the extensions
	// its namespaces name; light links them all with WixUI and WixUtil plus those.
	inputs := []string{mainPath}
	for _, f := range opts.cfg.FragmentPaths {
		p := filepath.FromSlash(f)
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		inputs = append(inputs, p)
	}
	lightExts := []string{filepath.Join(toolDir, "WixUIExtension.dll"), filepath.Join(toolDir, "WixUtilExtension.dll")}
	var wixobjs []string
	for i, in := range inputs {
		src, err := os.ReadFile(in)
		if err != nil {
			return nil, fmt.Errorf("bundle.windows.wix.fragmentPaths: %w", err)
		}
		args := []string{"-nologo", "-arch", arch, "-dSourceDir=" + raw.mainBinary}
		if opts.cfg.FipsCompliant {
			args = append(args, "-fips")
		}
		for _, m := range msiExtensionPattern.FindAllStringSubmatch(string(src), -1) {
			ext := filepath.Join(toolDir, "Wix"+m[1]+".dll")
			args = append(args, "-ext", ext)
			if !containsString(lightExts, ext) {
				lightExts = append(lightExts, ext)
			}
		}
		obj := filepath.Join(work, fmt.Sprintf("%02d-%s.wixobj", i, strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))))
		args = append(args, "-out", obj, in)
		cmd := exec.Command(candle, args...)
		cmd.Dir, cmd.Env = work, wixEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("candle %s: %v\n%s", filepath.Base(in), err, out)
		}
		wixobjs = append(wixobjs, obj)
	}

	table, err := wixLanguageTable()
	if err != nil {
		return nil, err
	}
	var built []string
	for _, lang := range opts.languages {
		locale, err := wixLocale(appDir, lang, table[lang.Language], cfg.ProductName)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(work, "locale.wxl"), []byte(locale), 0o644); err != nil {
			return nil, err
		}
		msi := filepath.Join(work, "output.msi")
		cmd := exec.Command(light, msiLightArgs(lightExts, lang.Language, msi, wixobjs)...)
		cmd.Dir, cmd.Env = work, wixEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("light (%s): %v\n%s", lang.Language, err, out)
		}
		dst := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s_%s.msi", cfg.ProductName, cfg.Version, arch, lang.Language))
		if err := os.Rename(msi, dst); err != nil {
			return nil, err
		}
		built = append(built, dst)
	}
	return built, nil
}

// tauriUUIDNamespace is tauri-bundler's UUID_NAMESPACE for the MSI's GUIDs.
var tauriUUIDNamespace = [16]byte{0xfd, 0x85, 0x95, 0xa8, 0x17, 0xa3, 0x47, 0x4e, 0xa6, 0x16, 0x76, 0x14, 0x8d, 0xfa, 0x0c, 0x7b}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// tauri-bundler scans only the folder containing the main executable.
// A merge module is linked by WiX, not copied as an application binary.
// Rust's regex class for the ID is [^\w\d\.], with Unicode word characters.
var invalidMergeID = regexp.MustCompile(`[^\pL\p{Nl}\pM\p{Nd}\p{Pc}\x{200C}\x{200D}.]`)

func wixMergeModules(dir string) ([]any, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var modules []any
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".msm") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := wixSafe("merge module", path); err != nil {
			return nil, err
		}
		modules = append(modules, map[string]any{
			"name": invalidMergeID.ReplaceAllString(entry.Name(), ""),
			"path": path,
		})
	}
	return modules, nil
}

// msiData is the template data plus what buildMSI needs beside it.
type msiData struct {
	data       map[string]any
	mainBinary string
}

// msiTemplateData builds the variables tauri-bundler's build_wix_app_installer passes to
// main.wxs, staging every file the template references in work.
func msiTemplateData(appDir, work string, cfg core.Config, app builtApp, arch string, opts msiOptions) (string, msiData, error) {
	var d msiData
	tpl, err := wixTemplateFS.ReadFile("wix_template/main.wxs")
	if err != nil {
		return "", d, err
	}
	if opts.cfg.Template != "" {
		p := filepath.FromSlash(opts.cfg.Template)
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		if tpl, err = os.ReadFile(p); err != nil {
			return "", d, fmt.Errorf("bundle.windows.wix.template: %w", err)
		}
	}
	upgradeCode, err := wixUpgradeCode(cfg)
	if err != nil {
		return "", d, err
	}
	for key, v := range map[string]string{"productName": cfg.ProductName, "identifier": cfg.Identifier, "bundle.publisher": installerManufacturer(cfg)} {
		if err := wixSafe(key, v); err != nil {
			return "", d, err
		}
	}
	modules, err := wixMergeModules(app.dir)
	if err != nil {
		return "", d, fmt.Errorf("collect merge modules: %w", err)
	}
	data := map[string]any{
		"product_name":         cfg.ProductName,
		"version":              opts.version,
		"long_description":     cfg.Bundle.LongDescription,
		"homepage":             cfg.Bundle.Homepage,
		"bundle_id":            cfg.Identifier,
		"manufacturer":         installerManufacturer(cfg),
		"upgrade_code":         strings.ToLower(upgradeCode),
		"allow_downgrades":     opts.allowDowngrades,
		"main_binary_name":     strings.TrimSuffix(app.binaryName, ".exe"),
		"merge_modules":        modules,
		"install_webview":      opts.webviewMode != core.WebviewInstallSkip,
		"component_group_refs": opts.cfg.ComponentGroupRefs,
		"component_refs":       opts.cfg.ComponentRefs,
		"feature_group_refs":   opts.cfg.FeatureGroupRefs,
		"feature_refs":         opts.cfg.FeatureRefs,
		"merge_refs":           opts.cfg.MergeRefs,
	}
	// tauri-bundler derives both from the identifier (UUID v5 in its own namespace).
	guid := uuidV5(tauriUUIDNamespace, cfg.Identifier)
	data["path_component_guid"] = guid
	data["shortcut_guid"] = guid
	if opts.minimumWebview2 != "" {
		data["minimum_webview2_version"] = opts.minimumWebview2
	}
	if opts.webviewSilent {
		data["webview_installer_args"] = "/silent"
	} else {
		data["webview_installer_args"] = ""
	}
	// tauri-bundler keeps MSI WebView2 payloads in the per-arch WiX output.
	tools := filepath.Join(app.dir, "wix", arch)
	switch opts.webviewMode {
	case core.WebviewInstallDownloadBootstrapper:
		data["download_bootstrapper"] = true
		if opts.webviewSilent {
			data["webview_installer_args"] = "&apos;/silent&apos;,"
		}
	case core.WebviewInstallEmbedBootstrapper:
		p, err := webview2Download(tools, "GOURI_WEBVIEW2_BOOTSTRAPPER", webview2BootstrapperURL, "MicrosoftEdgeWebview2Setup.exe")
		if err != nil {
			return "", d, err
		}
		if data["webview2_bootstrapper_path"], err = copyToWork(p, work, "MicrosoftEdgeWebview2Setup.exe"); err != nil {
			return "", d, err
		}
	case core.WebviewInstallOfflineInstaller:
		p, err := webview2Download(filepath.Join(tools, arch), "GOURI_WEBVIEW2_OFFLINE_INSTALLER", webview2OfflineInstallerURL[arch], "MicrosoftEdgeWebView2RuntimeInstaller-"+arch+".exe")
		if err != nil {
			return "", d, err
		}
		if data["webview2_installer_path"], err = copyToWork(p, work, "MicrosoftEdgeWebView2RuntimeInstaller.exe"); err != nil {
			return "", d, err
		}
	}

	// License, banner and dialog images, icon: copied into work so their paths are plain.
	if lf := cfg.Bundle.LicenseFile; lf != "" {
		src := filepath.FromSlash(lf)
		if !filepath.IsAbs(src) {
			src = filepath.Join(appDir, src)
		}
		b, err := os.ReadFile(src)
		if err != nil {
			return "", d, fmt.Errorf("bundle.licenseFile: %w", err)
		}
		if !strings.EqualFold(filepath.Ext(src), ".rtf") {
			b = []byte(licenseRTF(string(b)))
		}
		if err := os.WriteFile(filepath.Join(work, "LICENSE.rtf"), b, 0o644); err != nil {
			return "", d, err
		}
		data["license"] = filepath.Join(work, "LICENSE.rtf")
	}
	for key, img := range map[string]string{"banner_path": opts.cfg.BannerPath, "dialog_image_path": opts.cfg.DialogImagePath} {
		if img == "" {
			continue
		}
		src := filepath.FromSlash(img)
		if !filepath.IsAbs(src) {
			src = filepath.Join(appDir, src)
		}
		p, err := copyToWork(src, work, key+filepath.Ext(src))
		if err != nil {
			return "", d, fmt.Errorf("bundle.windows.wix.%s: %w", map[string]string{"banner_path": "bannerPath", "dialog_image_path": "dialogImagePath"}[key], err)
		}
		data[key] = p
	}
	icon, err := writeInstallerIcon(appDir, cfg, work)
	if err != nil {
		return "", d, err
	}
	data["icon_path"] = icon

	// Payload: the executable and the sidecars next to it keep their names (the template's
	// File elements have no Name); everything else is a resource staged under a neutral name.
	payload, err := windowsInstallerPayload(app, cfg, arch)
	if err != nil {
		return "", d, err
	}
	sidecars, err := app.filesOfKind(claimKindSidecar)
	if err != nil {
		return "", d, err
	}
	isSidecar := map[string]bool{}
	for _, f := range sidecars {
		isSidecar[f.rel] = true
	}
	idFor := func(key string) string {
		return "I" + strings.ReplaceAll(uuidV5(tauriUUIDNamespace, upgradeCode+"/"+key), "-", "")
	}
	guidFor := func(key string) string { return uuidV5(tauriUUIDNamespace, upgradeCode+"/"+key) }
	root := &wixResourceDir{dirs: map[string]*wixResourceDir{}}
	var binaries []wixBinary
	for i, f := range payload {
		if f.rel == app.binaryName {
			d.mainBinary = filepath.Join(work, "main", app.binaryName)
			if err := os.MkdirAll(filepath.Dir(d.mainBinary), 0o755); err != nil {
				return "", d, err
			}
			if err := copyRegularFile(f.src, d.mainBinary); err != nil {
				return "", d, err
			}
			continue
		}
		if isSidecar[f.rel] && !strings.Contains(f.rel, "/") && wixSafe("sidecar", f.rel) == nil {
			p := filepath.Join(work, "bin", f.rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return "", d, err
			}
			if err := copyRegularFile(f.src, p); err != nil {
				return "", d, err
			}
			binaries = append(binaries, wixBinary{ID: wixIdentifier(f.rel), GUID: guidFor("bin:" + f.rel), Path: p})
			continue
		}
		staged := filepath.Join(work, "payload", fmt.Sprintf("%04d.bin", i+1))
		if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
			return "", d, err
		}
		if err := copyRegularFile(f.src, staged); err != nil {
			return "", d, err
		}
		dir := root
		parts := strings.Split(f.rel, "/")
		for _, p := range parts[:len(parts)-1] {
			if dir.dirs[p] == nil {
				dir.dirs[p] = &wixResourceDir{dirs: map[string]*wixResourceDir{}}
			}
			dir = dir.dirs[p]
		}
		dir.files = append(dir.files, wixResourceFile{id: idFor("file:" + f.rel), guid: guidFor("file:" + f.rel), source: staged, name: parts[len(parts)-1]})
	}
	if d.mainBinary == "" {
		return "", d, fmt.Errorf("the app executable %s is missing from the build", app.binaryName)
	}
	data["main_binary_path"] = d.mainBinary
	if icon == "" {
		// tauri-bundler requires a .ico; an app without an icon gets the executable as the
		// Icon source (WiX accepts an .exe), so shortcuts and Add/Remove Programs show the
		// icon the executable carries, or Windows' default one.
		data["icon_path"] = d.mainBinary
	}
	var ids []string
	data["resources"] = root.render("", &ids, idFor, "")
	data["resource_file_ids"] = ids
	data["binaries"] = binaries

	if err := addFileAssociations(data, cfg); err != nil {
		return "", d, err
	}
	schemes, err := deepLinkDesktopSchemes(cfg)
	if err != nil {
		return "", d, err
	}
	if len(schemes) > 0 {
		data["deep_link_protocols"] = schemes
	}
	if opts.cfg.EnableElevatedUpdateTask {
		args := "/passive"
		if cfg.Plugins != nil && cfg.Plugins.Updater != nil && cfg.Plugins.Updater.Windows != nil {
			switch cfg.Plugins.Updater.Windows.InstallMode {
			case "basicUi":
				args = "/qb+"
			case "quiet":
				args = "/quiet"
			}
		}
		data["msiexec_args"] = args
	}
	d.data = data
	return string(tpl), d, nil
}

// renderMSITemplate renders main.wxs (and, with enableElevatedUpdateTask, the update task
// files) into work. tauri-bundler renders main.wxs without escaping; gouri XML-escapes the
// values instead (except the resources markup), so names with & or < build.
func renderMSITemplate(tpl string, d msiData, work string, opts msiOptions) (string, error) {
	if opts.cfg.EnableElevatedUpdateTask {
		for _, f := range []struct {
			src string
			esc func(string) string
		}{
			{"update-task.xml", htmlEscape}, {"install-task.ps1", nil}, {"uninstall-task.ps1", nil},
		} {
			b, err := wixTemplateFS.ReadFile("wix_template/" + f.src)
			if err != nil {
				return "", err
			}
			var o []hbs.Option
			if f.esc != nil {
				o = append(o, hbs.WithEscape(f.esc))
			}
			out, err := hbs.Render(string(b), d.data, o...)
			if err != nil {
				return "", fmt.Errorf("render %s: %w", f.src, err)
			}
			name := map[string]string{"update-task.xml": "update.xml"}[f.src]
			if name == "" {
				name = f.src
			}
			if err := os.WriteFile(filepath.Join(work, name), []byte(out), 0o644); err != nil {
				return "", err
			}
		}
		d.data["enable_elevated_update_task"] = true
	}
	escaped := map[string]any{}
	for k, v := range d.data {
		if k == "resources" || k == "webview_installer_args" {
			escaped[k] = v // markup and tauri-bundler's pre-escaped PowerShell argument
			continue
		}
		escaped[k] = xmlEscapeValue(v)
	}
	out, err := hbs.Render(tpl, escaped)
	if err != nil {
		return "", fmt.Errorf("render the WiX template: %w", err)
	}
	return out, nil
}

func xmlEscapeValue(v any) any {
	switch x := v.(type) {
	case string:
		return xmlText(x)
	case []string:
		out := make([]string, len(x))
		for i, s := range x {
			out[i] = xmlText(s)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = xmlEscapeValue(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = xmlEscapeValue(item)
		}
		return out
	case []wixBinary:
		out := make([]wixBinary, len(x))
		for i, b := range x {
			out[i] = wixBinary{ID: b.ID, GUID: b.GUID, Path: xmlText(b.Path)}
		}
		return out
	}
	return v
}

func copyToWork(src, work, name string) (string, error) {
	dst := filepath.Join(work, name)
	if err := copyRegularFile(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}
