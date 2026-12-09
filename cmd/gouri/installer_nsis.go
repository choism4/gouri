package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/hbs"
	"github.com/choism4/gouri/pkg/core"
)

// The NSIS installer is tauri-bundler's: its installer.nsi template, includes and
// translations (nsis_template/, unchanged), rendered with the variables tauri-bundler's
// nsis::build_nsis_app_installer passes, and compiled with makensis next to the
// nsis_tauri_utils plugin the template calls.

//go:embed nsis_template/installer.nsi nsis_template/includes nsis_template/languages
var nsisTemplateFS embed.FS

// nsis_tauri_utils, the NSIS plugin tauri-bundler 2.11 downloads, pinned by SHA-256.
const (
	nsisTauriUtilsVersion = "0.6.1"
	nsisTauriUtilsURL     = "https://github.com/tauri-apps/nsis-tauri-utils/releases/download/nsis_tauri_utils-v0.6.1/nsis_tauri_utils.zip"
	nsisTauriUtilsZipSHA  = "83aede92017ac290a7f2bd606b01950cab2c0e88093d5f2dc9d2ae83bd94db96"
)

var nsisTauriUtilsDLLSHA = map[string]string{
	"x86-unicode":   "fc918620b9b0cf5166bf2d341e961c60a10b27161f668225e6bff41e5371a8b9",
	"x86-ansi":      "f4987cf181a1b52dcdce0fc0ce5e1674bee9b6d10bda9bfd69e136b36d517014",
	"amd64-unicode": "5dc24f5ceb783d7e90bfbe62548cfbb059b1cb9ad7618cbdbfa28fa5d3b992d6",
}

// WebView2 download links tauri-bundler uses (the offline installer per architecture).
const webview2BootstrapperURL = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

var webview2OfflineInstallerURL = map[string]string{
	"x64":   "https://go.microsoft.com/fwlink/?linkid=2124701",
	"x86":   "https://go.microsoft.com/fwlink/?linkid=2099617",
	"arm64": "https://go.microsoft.com/fwlink/?linkid=2099616",
}

// nsisOptions is bundle.windows.nsis resolved and validated.
type nsisOptions struct {
	cfg             core.NSISConfig
	installMode     string
	installerTarget string
	compression     string
	languages       []string
	webviewMode     string
	webviewSilent   bool
	allowDowngrades bool
	minimumWebview2 string
}

// nsisInstallMode returns bundle.windows.nsis.installMode, defaulting to currentUser.
func nsisInstallMode(cfg core.Config) (string, error) {
	mode := ""
	if cfg.Bundle.Windows != nil && cfg.Bundle.Windows.NSIS != nil {
		mode = strings.TrimSpace(cfg.Bundle.Windows.NSIS.InstallMode)
	}
	switch mode {
	case "", core.NSISInstallCurrentUser:
		return core.NSISInstallCurrentUser, nil
	case core.NSISInstallPerMachine, core.NSISInstallBoth:
		return mode, nil
	}
	return "", fmt.Errorf(`bundle.windows.nsis.installMode %q is invalid; use "currentUser", "perMachine" or "both"`, mode)
}

// webviewInstallMode resolves bundle.windows.webviewInstallMode (Tauri's default is
// downloadBootstrapper, silent).
func webviewInstallMode(cfg core.Config) (string, bool, error) {
	if cfg.Bundle.Windows == nil || cfg.Bundle.Windows.WebviewInstallMode == nil {
		return core.WebviewInstallDownloadBootstrapper, true, nil
	}
	m := cfg.Bundle.Windows.WebviewInstallMode
	silent := m.Silent == nil || *m.Silent
	switch m.Type {
	case core.WebviewInstallSkip, core.WebviewInstallDownloadBootstrapper, core.WebviewInstallEmbedBootstrapper, core.WebviewInstallOfflineInstaller:
		return m.Type, silent, nil
	case core.WebviewInstallFixedRuntime:
		return "", false, errors.New(`bundle.windows.webviewInstallMode "fixedRuntime" is not supported by gouri build yet; use "downloadBootstrapper", "embedBootstrapper", "offlineInstaller" or "skip"`)
	}
	return "", false, fmt.Errorf("bundle.windows.webviewInstallMode.type %q is invalid (skip, downloadBootstrapper, embedBootstrapper, offlineInstaller)", m.Type)
}

func resolveNSISOptions(cfg core.Config) (nsisOptions, error) {
	var o nsisOptions
	if cfg.Bundle.Windows != nil && cfg.Bundle.Windows.NSIS != nil {
		o.cfg = *cfg.Bundle.Windows.NSIS
	}
	var err error
	if o.installMode, err = nsisInstallMode(cfg); err != nil {
		return o, err
	}
	switch o.installerTarget = o.cfg.InstallerTarget; o.installerTarget {
	case "":
		o.installerTarget = "x86-unicode"
	case "x86-unicode", "x86-ansi", "amd64-unicode":
	default:
		return o, fmt.Errorf(`bundle.windows.nsis.installerTarget %q is invalid ("x86-unicode", "x86-ansi" or "amd64-unicode")`, o.installerTarget)
	}
	switch o.compression = o.cfg.Compression; o.compression {
	case "":
		o.compression = "lzma"
	case "lzma", "zlib", "bzip2", "none":
	default:
		return o, fmt.Errorf(`bundle.windows.nsis.compression %q is invalid ("lzma", "zlib", "bzip2" or "none")`, o.compression)
	}
	o.languages = o.cfg.Languages
	if len(o.languages) == 0 {
		o.languages = []string{"English"}
	}
	for i, l := range o.languages {
		if !regexp.MustCompile(`^[A-Za-z_]+$`).MatchString(l) {
			return o, fmt.Errorf("bundle.windows.nsis.languages entry %q is not an NSIS language name", l)
		}
		if strings.EqualFold(l, "persian") {
			o.languages[i] = "Farsi" // tauri-bundler's deprecated alias
		}
	}
	for lang := range o.cfg.CustomLanguageFiles {
		found := false
		for _, l := range o.cfg.Languages {
			found = found || l == lang
		}
		if !found {
			return o, fmt.Errorf("bundle.windows.nsis.customLanguageFiles has %q, which is not in bundle.windows.nsis.languages", lang)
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
	if o.cfg.MinimumWebview2Version != "" {
		o.minimumWebview2 = o.cfg.MinimumWebview2Version
	}
	if _, err := nsisVersionWithBuild(cfg.Version); err != nil {
		return o, err
	}
	return o, nil
}

var nsisSemver = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?(?:\+([0-9A-Za-z.-]+))?$`)

// nsisVersionWithBuild is tauri-bundler's try_add_numeric_build_number: X.Y.Z.<build> when
// the SemVer build metadata is numeric, else X.Y.Z.0.
func nsisVersionWithBuild(v string) (string, error) {
	m := nsisSemver.FindStringSubmatch(v)
	if m == nil {
		return "", fmt.Errorf("version %q is not SemVer, which the NSIS installer needs", v)
	}
	build := "0"
	if _, err := strconv.ParseUint(m[4], 10, 64); err == nil {
		build = m[4]
	}
	return m[1] + "." + m[2] + "." + m[3] + "." + build, nil
}

// nsisEscape is tauri-bundler's handlebars escape function for the NSIS template.
func nsisEscape(s string) string {
	return strings.NewReplacer(`"`, `$\"`, "$", "$$", "`", "$\\`", "\n", `$\n`, "\t", `$\t`, "\r", `$\r`).Replace(s)
}

// nsisTemplateOptions are tauri-bundler's escape function and helpers. Its helpers write
// straight to the output, so their results are not escaped (hbs.SafeString); as a
// subexpression argument (association-description) the result is a plain value.
var nsisTemplateOptions = []hbs.Option{
	hbs.WithEscape(nsisEscape),
	hbs.WithHelper("or", func(p []any, _ map[string]any) (any, error) {
		if len(p) != 2 {
			return nil, errors.New("or takes two arguments")
		}
		if s := hbs.Stringify(p[0]); s != "" {
			return hbs.SafeString(s), nil
		}
		return hbs.SafeString(hbs.Stringify(p[1])), nil
	}),
	hbs.WithHelper("association-description", func(p []any, _ map[string]any) (any, error) {
		if len(p) != 2 {
			return nil, errors.New("association-description takes two arguments")
		}
		if s := hbs.Stringify(p[0]); s != "" {
			return s, nil
		}
		return strings.ToUpper(hbs.Stringify(p[1])) + " File", nil
	}),
	hbs.WithHelper("no-escape", func(p []any, _ map[string]any) (any, error) {
		if len(p) != 1 {
			return nil, errors.New("no-escape takes one argument")
		}
		return hbs.SafeString(hbs.Stringify(p[0])), nil
	}),
}

// renderNSISTemplate renders an NSIS script template the way tauri-bundler does.
func renderNSISTemplate(tpl string, data map[string]any) (string, error) {
	return hbs.Render(tpl, data, nsisTemplateOptions...)
}

// writeUTF8BOM writes data with a UTF-8 byte order mark, which makensis needs to read
// non-ASCII scripts, includes and language files as UTF-8.
func writeUTF8BOM(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if !bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		data = append([]byte{0xef, 0xbb, 0xbf}, data...)
	}
	return os.WriteFile(p, data, 0o644)
}

// nsisTauriUtilsDir returns a directory holding nsis_tauri_utils.dll for target: from
// GOURI_NSIS_TAURI_UTILS (a copy of nsis_tauri_utils.zip), the user cache, or a download,
// all checked against the pinned digests.
func nsisTauriUtilsDir(target, work string) (string, error) {
	want := nsisTauriUtilsDLLSHA[target]
	var zipData []byte
	if p := strings.TrimSpace(os.Getenv("GOURI_NSIS_TAURI_UTILS")); p != "" {
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("read GOURI_NSIS_TAURI_UTILS: %w", err)
		}
		zipData = data
	}
	var cached string
	if cacheDir, err := os.UserCacheDir(); err == nil {
		cached = filepath.Join(cacheDir, "gouri", "nsis", "nsis_tauri_utils-"+nsisTauriUtilsVersion+".zip")
		if zipData == nil {
			if data, err := os.ReadFile(cached); err == nil && sha256Hex(data) == nsisTauriUtilsZipSHA {
				zipData = data
			}
		}
	}
	if zipData == nil {
		data, err := httpGetLimited(nsisTauriUtilsURL, 8<<20)
		if err != nil {
			return "", fmt.Errorf("download the nsis_tauri_utils NSIS plugin (set GOURI_NSIS_TAURI_UTILS to a local nsis_tauri_utils.zip): %w", err)
		}
		zipData = data
		if sha256Hex(data) == nsisTauriUtilsZipSHA && cached != "" {
			if err := os.MkdirAll(filepath.Dir(cached), 0o755); err == nil {
				_ = os.WriteFile(cached, data, 0o644) // a cache miss next time only costs a download
			}
		}
	}
	if got := sha256Hex(zipData); got != nsisTauriUtilsZipSHA {
		return "", fmt.Errorf("nsis_tauri_utils.zip has SHA-256 %s, want %s", got, nsisTauriUtilsZipSHA)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return "", fmt.Errorf("nsis_tauri_utils.zip: %w", err)
	}
	name := "Plugins/" + target + "/nsis_tauri_utils.dll"
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		dll, err := io.ReadAll(io.LimitReader(rc, 4<<20))
		rc.Close()
		if err != nil {
			return "", err
		}
		if got := sha256Hex(dll); got != want {
			return "", fmt.Errorf("nsis_tauri_utils.dll (%s) has SHA-256 %s, want %s", target, got, want)
		}
		dir := filepath.Join(work, "Plugins", target)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		return dir, os.WriteFile(filepath.Join(dir, "nsis_tauri_utils.dll"), dll, 0o644)
	}
	return "", fmt.Errorf("nsis_tauri_utils.zip has no %s", name)
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func httpGetLimited(url string, limit int64) ([]byte, error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("GET %s: more than %d bytes", url, limit)
	}
	return data, nil
}

// webview2Download fetches a WebView2 installer for the embedBootstrapper and
// offlineInstaller modes (GOURI_WEBVIEW2_BOOTSTRAPPER / GOURI_WEBVIEW2_OFFLINE_INSTALLER
// point at local copies), caching it like tauri-bundler.
func webview2Download(envVar, url, cacheName string) (string, error) {
	if p := strings.TrimSpace(os.Getenv(envVar)); p != "" {
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s: %w", envVar, err)
		}
		return p, nil
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no cache directory for the WebView2 installer (set %s): %w", envVar, err)
	}
	p := filepath.Join(cacheDir, "gouri", "webview2", cacheName)
	if info, err := os.Stat(p); err == nil && info.Size() > 0 {
		return p, nil
	}
	data, err := httpGetLimited(url, 512<<20)
	if err != nil {
		return "", fmt.Errorf("download the WebView2 installer (set %s to a local copy): %w", envVar, err)
	}
	if !bytes.HasPrefix(data, []byte("MZ")) {
		return "", fmt.Errorf("%s did not return a Windows executable", url)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, data, 0o644)
}

// copyIntoWork copies a configured file (relative to appDir) into the NSIS work
// directory under name, so its path reaches the script without characters NSIS expands.
func copyIntoWork(appDir, work, configured, name, key string, bom bool) (string, error) {
	if configured == "" {
		return "", nil
	}
	src := filepath.FromSlash(configured)
	if !filepath.IsAbs(src) {
		src = filepath.Join(appDir, src)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	dst := filepath.Join(work, name)
	if bom {
		err = writeUTF8BOM(dst, data)
	} else {
		err = os.WriteFile(dst, data, 0o644)
	}
	return name, err
}

// buildNSIS writes <productName>_<version>_<arch>-setup.exe into outDir with makensis.
func buildNSIS(appDir, outDir string, cfg core.Config, app builtApp, goarch string, stderr io.Writer) (string, error) {
	arch, err := windowsInstallerArch(goarch)
	if err != nil {
		return "", err
	}
	opts, err := resolveNSISOptions(cfg)
	if err != nil {
		return "", err
	}
	makensis, err := findWindowsTool("makensis",
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "NSIS"), filepath.Join(os.Getenv("ProgramFiles"), "NSIS"))
	if err != nil {
		return "", errors.New("building the NSIS installer needs makensis (NSIS 3) on PATH or in Program Files\\NSIS")
	}
	work, err := os.MkdirTemp(outDir, ".gouri-nsis-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	data, err := nsisTemplateData(appDir, work, cfg, app, arch, opts, stderr)
	if err != nil {
		return "", err
	}
	pluginDir, err := nsisTauriUtilsDir(opts.installerTarget, work)
	if err != nil {
		return "", err
	}
	data["additional_plugins_paths"] = []string{pluginDir}
	data["additional_plugins_path"] = pluginDir
	tpl, err := nsisTemplateFS.ReadFile("nsis_template/installer.nsi")
	if err != nil {
		return "", err
	}
	if opts.cfg.Template != "" {
		p := filepath.FromSlash(opts.cfg.Template)
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		if tpl, err = os.ReadFile(p); err != nil {
			return "", fmt.Errorf("bundle.windows.nsis.template: %w", err)
		}
	}
	script, err := renderNSISTemplate(string(tpl), data)
	if err != nil {
		return "", fmt.Errorf("render the NSIS template: %w", err)
	}
	if err := writeUTF8BOM(filepath.Join(work, "installer.nsi"), []byte(script)); err != nil {
		return "", err
	}
	cmd := exec.Command(makensis, "-INPUTCHARSET", "UTF8", "-OUTPUTCHARSET", "UTF8", "-V2", "installer.nsi")
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("makensis: %v\n%s", err, out)
	}
	outFile := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s-setup.exe", cfg.ProductName, cfg.Version, arch))
	if err := os.Rename(filepath.Join(work, "nsis-output.exe"), outFile); err != nil {
		if err := copyRegularFile(filepath.Join(work, "nsis-output.exe"), outFile); err != nil {
			return "", err
		}
	}
	return outFile, nil
}

// nsisTemplateData builds the variables tauri-bundler's build_nsis_app_installer passes to
// installer.nsi, staging every file the script reads into work under neutral names.
func nsisTemplateData(appDir, work string, cfg core.Config, app builtApp, arch string, opts nsisOptions, stderr io.Writer) (map[string]any, error) {
	// Template includes, written with a BOM like tauri-bundler's write_template_includes.
	err := fs.WalkDir(nsisTemplateFS, "nsis_template/includes", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := nsisTemplateFS.ReadFile(p)
		if err != nil {
			return err
		}
		return writeUTF8BOM(filepath.Join(work, filepath.FromSlash(strings.TrimPrefix(p, "nsis_template/includes/"))), b)
	})
	if err != nil {
		return nil, err
	}
	versionWithBuild, err := nsisVersionWithBuild(cfg.Version)
	if err != nil {
		return nil, err
	}
	absApp, err := filepath.Abs(appDir)
	if err != nil {
		return nil, err
	}
	data := map[string]any{
		"tauri_dir":                 absApp,
		"arch":                      arch,
		"installer_target":          opts.installerTarget,
		"unicode":                   opts.installerTarget != "x86-ansi",
		"bundle_id":                 cfg.Identifier,
		"manufacturer":              installerManufacturer(cfg),
		"product_name":              cfg.ProductName,
		"short_description":         cfg.Bundle.ShortDescription,
		"homepage":                  cfg.Bundle.Homepage,
		"long_description":          cfg.Bundle.LongDescription,
		"copyright":                 cfg.Bundle.Copyright,
		"version":                   cfg.Version,
		"version_with_build":        versionWithBuild,
		"allow_downgrades":          opts.allowDowngrades,
		"compression":               opts.compression,
		"install_mode":              opts.installMode,
		"languages":                 opts.languages,
		"display_language_selector": opts.cfg.DisplayLanguageSelector && len(opts.languages) > 1,
		"main_binary_name":          strings.TrimSuffix(app.binaryName, ".exe"),
		"out_file":                  "nsis-output.exe",
	}
	if opts.cfg.StartMenuFolder != "" {
		data["start_menu_folder"] = opts.cfg.StartMenuFolder
	}
	if opts.minimumWebview2 != "" {
		data["minimum_webview2_version"] = opts.minimumWebview2
	}

	// Files the script references, copied into work so their paths are plain.
	for _, f := range []struct {
		configured, name, key, data string
		bom                         bool
	}{
		{cfg.Bundle.LicenseFile, "license_file", "bundle.licenseFile", "license", true},
		{opts.cfg.InstallerIcon, "installer_icon.ico", "bundle.windows.nsis.installerIcon", "installer_icon", false},
		{opts.cfg.UninstallerIcon, "uninstaller_icon.ico", "bundle.windows.nsis.uninstallerIcon", "uninstaller_icon", false},
		{opts.cfg.HeaderImage, "header_image.bmp", "bundle.windows.nsis.headerImage", "header_image", false},
		{opts.cfg.SidebarImage, "sidebar_image.bmp", "bundle.windows.nsis.sidebarImage", "sidebar_image", false},
		{opts.cfg.UninstallerHeaderImage, "uninstaller_header_image.bmp", "bundle.windows.nsis.uninstallerHeaderImage", "uninstaller_header_image", false},
	} {
		name, err := copyIntoWork(appDir, work, f.configured, f.name, f.key, f.bom)
		if err != nil {
			return nil, err
		}
		if name != "" {
			data[f.data] = name
		}
	}
	// gouri's installers carry the app icon when no installer icon is configured.
	if opts.cfg.InstallerIcon == "" || opts.cfg.UninstallerIcon == "" {
		icon, err := writeInstallerIcon(appDir, cfg, work)
		if err != nil {
			return nil, err
		}
		if icon != "" {
			for _, k := range []string{"installer_icon", "uninstaller_icon"} {
				if _, set := data[k]; !set {
					data[k] = filepath.Base(icon)
				}
			}
		}
	}
	if opts.cfg.InstallerHooks != "" {
		p := filepath.FromSlash(opts.cfg.InstallerHooks)
		if !filepath.IsAbs(p) {
			p = filepath.Join(absApp, p)
		}
		if _, err := os.Stat(p); err != nil {
			return nil, fmt.Errorf("bundle.windows.nsis.installerHooks: %w", err)
		}
		data["installer_hooks"] = p
	}

	// Languages: a custom file, tauri-bundler's translation, or NSIS's own strings only.
	var langFiles []string
	for _, lang := range opts.languages {
		if custom, ok := opts.cfg.CustomLanguageFiles[lang]; ok {
			name, err := copyIntoWork(appDir, work, custom, lang+"_custom.nsh", "bundle.windows.nsis.customLanguageFiles."+lang, true)
			if err != nil {
				return nil, err
			}
			langFiles = append(langFiles, name)
			continue
		}
		if b, name, ok := nsisBuiltinLanguage(lang); ok {
			if err := writeUTF8BOM(filepath.Join(work, name), b); err != nil {
				return nil, err
			}
			langFiles = append(langFiles, name)
			continue
		}
		fmt.Fprintf(stderr, "gouri build: warning: the installer's own messages are not translated to %s; add bundle.windows.nsis.customLanguageFiles.%s\n", lang, lang)
	}
	data["language_files"] = langFiles

	// WebView2.
	data["webview2_installer_args"] = ""
	if opts.webviewSilent {
		data["webview2_installer_args"] = "/silent"
	}
	mode := opts.webviewMode
	if mode == core.WebviewInstallSkip {
		mode = ""
	}
	data["install_webview2_mode"] = mode
	switch opts.webviewMode {
	case core.WebviewInstallEmbedBootstrapper:
		p, err := webview2Download("GOURI_WEBVIEW2_BOOTSTRAPPER", webview2BootstrapperURL, "MicrosoftEdgeWebview2Setup.exe")
		if err != nil {
			return nil, err
		}
		if data["webview2_bootstrapper_path"], err = copyIntoWork("", work, p, "MicrosoftEdgeWebview2Setup.exe", "WebView2 bootstrapper", false); err != nil {
			return nil, err
		}
	case core.WebviewInstallOfflineInstaller:
		p, err := webview2Download("GOURI_WEBVIEW2_OFFLINE_INSTALLER", webview2OfflineInstallerURL[arch], "MicrosoftEdgeWebView2RuntimeInstaller-"+arch+".exe")
		if err != nil {
			return nil, err
		}
		if data["webview2_installer_path"], err = copyIntoWork("", work, p, "MicrosoftEdgeWebView2RuntimeInstaller.exe", "WebView2 offline installer", false); err != nil {
			return nil, err
		}
	}

	// Payload: the main binary keeps its name (the template copies it without /oname),
	// everything else is staged under neutral names.
	payload, err := windowsPayload(app)
	if err != nil {
		return nil, err
	}
	var main installEntry
	var rest []installEntry
	for _, f := range payload {
		if f.rel == app.binaryName {
			main = f
		} else {
			rest = append(rest, f)
		}
	}
	if main.src == "" {
		return nil, fmt.Errorf("the app executable %s is missing from the build", app.binaryName)
	}
	if err := os.MkdirAll(filepath.Join(work, "main"), 0o755); err != nil {
		return nil, err
	}
	if err := copyRegularFile(main.src, filepath.Join(work, "main", app.binaryName)); err != nil {
		return nil, err
	}
	data["main_binary_path"] = `main\` + app.binaryName
	staged, err := stagePayload(rest, filepath.Join(work, "payload"))
	if err != nil {
		return nil, err
	}
	resources := map[string][]string{}
	binaries := map[string]string{}
	dirs := map[string]bool{}
	size := int64(0)
	if info, err := os.Stat(main.src); err == nil {
		size += info.Size()
	}
	for _, f := range staged {
		key := `payload\` + filepath.Base(f.src)
		if info, err := os.Stat(f.src); err == nil {
			size += info.Size()
		}
		dir := path.Dir(f.rel)
		if dir == "." {
			// Sidecars and libraries next to the executable are tauri-bundler's binaries.
			binaries[key] = f.rel
			continue
		}
		resources[key] = []string{winPath(dir), winPath(f.rel)}
		dirs[winPath(dir)] = true
	}
	var dirList, ancestors []string
	seen := map[string]bool{}
	for d := range dirs {
		dirList = append(dirList, d)
		for a := d; a != "." && a != ""; a = parentWinPath(a) {
			if !seen[a] {
				seen[a] = true
				ancestors = append(ancestors, a)
			}
		}
	}
	sort.Strings(dirList)
	sort.SliceStable(ancestors, func(i, j int) bool {
		ci, cj := strings.Count(ancestors[i], `\`), strings.Count(ancestors[j], `\`)
		if ci != cj {
			return ci > cj
		}
		return ancestors[i] < ancestors[j]
	})
	data["resources"] = resources
	data["resources_dirs"] = dirList
	data["resources_ancestors"] = ancestors
	data["binaries"] = binaries
	data["estimated_size"] = size / 1024

	schemes, err := deepLinkDesktopSchemes(cfg)
	if err != nil {
		return nil, err
	}
	if len(schemes) > 0 {
		data["deep_link_protocols"] = schemes
	}
	return data, nil
}

func parentWinPath(p string) string {
	if i := strings.LastIndex(p, `\`); i >= 0 {
		return p[:i]
	}
	return ""
}

// nsisBuiltinLanguage returns tauri-bundler's translation of its installer messages.
func nsisBuiltinLanguage(lang string) ([]byte, string, bool) {
	entries, err := nsisTemplateFS.ReadDir("nsis_template/languages")
	if err != nil {
		return nil, "", false
	}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".nsh")
		if strings.EqualFold(name, lang) {
			b, err := nsisTemplateFS.ReadFile("nsis_template/languages/" + e.Name())
			if err != nil {
				return nil, "", false
			}
			return b, lang + ".nsh", true
		}
	}
	return nil, "", false
}
