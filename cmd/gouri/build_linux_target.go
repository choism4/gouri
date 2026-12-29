package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// runLinuxBuild compiles a Zero-Cgo Linux ELF binary, syncs frontendDist assets,
// bundles any configured shared libraries (.so) and desktop icon, and writes a
// freedesktop.org .desktop entry.
func runLinuxBuild(absDir, resolvedOut string, cfg core.Config, opts platformBuildOpts, stdout, stderr io.Writer) error {
	jsonOut := opts.jsonOut
	binaryName := resolveMainBinaryName(cfg)
	bundleName := sanitizeBundleName(cfg.ProductName)
	bundlePath := filepath.Join(resolvedOut, bundleName)
	binaryPath := filepath.Join(bundlePath, binaryName)

	if err := os.MkdirAll(bundlePath, 0o755); err != nil {
		return fmt.Errorf("create Linux output directory: %w", err)
	}

	start := time.Now()
	synced, syncedFrom, err := syncFrontendAssets(absDir, cfg.Build, true)
	if err != nil {
		return fmt.Errorf("sync frontendDist: %w", err)
	}
	if err := runConfiguredGoBuild(absDir, binaryPath, true, stderr, cfg, opts.inputs, nil); err != nil {
		return err
	}
	if err := os.Chmod(binaryPath, 0o755); err != nil {
		return fmt.Errorf("chmod binary: %w", err)
	}

	if err := opts.inputs.runBeforeBundle(absDir, cfg, len(opts.installers) > 0, stderr); err != nil {
		return err
	}
	iconBundled, iconFile, err := bundleLinuxIcon(absDir, cfg, bundlePath, binaryName)
	if err != nil {
		return fmt.Errorf("bundle app icon: %w", err)
	}

	libsBundled, err := bundleLinuxLibraries(absDir, cfg, bundlePath)
	if err != nil {
		return fmt.Errorf("bundle shared libraries: %w", err)
	}

	desktopPath := filepath.Join(bundlePath, binaryName+".desktop")
	claims := outputClaims{}
	if err := claims.claim(binaryPath, "the app executable"); err != nil {
		return err
	}
	if err := claims.claim(desktopPath, "the .desktop entry"); err != nil {
		return err
	}
	if iconBundled {
		if err := claims.claim(iconFile, "the app icon"); err != nil {
			return err
		}
	}
	if err := claims.claimAll(libsBundled, "a bundled shared library"); err != nil {
		return err
	}
	// Resources and sidecars sit next to the executable (Gouri's resource dir off macOS).
	resourcesBundled, err := bundleResourcesTo(absDir, cfg, bundlePath, claims)
	if err != nil {
		return fmt.Errorf("bundle resources: %w", err)
	}
	sidecarsBundled, err := bundleExternalBins(absDir, cfg, bundlePath, binaryName, "linux", resolveTargetArch(), claims)
	if err != nil {
		return fmt.Errorf("bundle externalBin: %w", err)
	}

	desktopContent := renderLinuxDesktopEntry(cfg, binaryPath, iconFile)
	if err := os.WriteFile(desktopPath, []byte(desktopContent), 0o644); err != nil {
		return fmt.Errorf("write .desktop entry: %w", err)
	}

	info, err := os.Stat(binaryPath)
	if err != nil {
		return fmt.Errorf("stat built binary: %w", err)
	}

	installers, updRep, err := buildInstallers(absDir, resolvedOut, cfg, builtApp{dir: bundlePath, binaryName: binaryName, claims: claims}, "linux", opts, stderr)
	if err != nil {
		return err
	}

	report := BuildReport{
		ProductName:        cfg.ProductName,
		Identifier:         cfg.Identifier,
		Version:            cfg.Version,
		BundlePath:         bundlePath,
		BinaryPath:         binaryPath,
		PlistPath:          desktopPath,
		BinaryBytes:        info.Size(),
		BuildDurationMs:    time.Since(start).Milliseconds(),
		FrontendDistSynced: synced,
		IconBundled:        iconBundled,
		FrameworksBundled:  libsBundled,
		ResourcesBundled:   resourcesBundled,
		SidecarsBundled:    sidecarsBundled,
		Installers:         installers,
		Updater:            updRep,
	}

	if jsonOut {
		return encodeJSON(stdout, report)
	}

	fmt.Fprintf(stdout, "Gouri Linux build complete (%d ms)\n", report.BuildDurationMs)
	fmt.Fprintf(stdout, "  Product: %s (%s)\n", report.ProductName, report.Version)
	if synced {
		fmt.Fprintf(stdout, "  Synced:  %s -> %s\n", syncedFrom, filepath.Join(absDir, "dist"))
	}
	if iconBundled {
		fmt.Fprintf(stdout, "  Icon:    %s\n", iconFile)
	}
	if len(libsBundled) > 0 {
		fmt.Fprintf(stdout, "  Libs:    %s\n", strings.Join(libsBundled, ", "))
	}
	if len(resourcesBundled) > 0 {
		fmt.Fprintf(stdout, "  Resources: %s\n", strings.Join(resourcesBundled, ", "))
	}
	if len(sidecarsBundled) > 0 {
		fmt.Fprintf(stdout, "  Sidecars:  %s\n", strings.Join(sidecarsBundled, ", "))
	}
	for _, inst := range installers {
		fmt.Fprintf(stdout, "  Installer: %s\n", inst)
	}
	printUpdaterReport(stdout, updRep)
	fmt.Fprintf(stdout, "  Bundle:  %s\n", report.BundlePath)
	fmt.Fprintf(stdout, "  Binary:  %s (%d bytes)\n", report.BinaryPath, report.BinaryBytes)
	fmt.Fprintf(stdout, "  Desktop: %s\n", desktopPath)
	return nil
}

func bundleLinuxIcon(appDir string, cfg core.Config, bundleDir, binaryName string) (bool, string, error) {
	src := findLinuxIconSource(appDir, cfg.Bundle.Icon)
	if src == "" {
		return false, "", nil
	}
	ext := strings.ToLower(filepath.Ext(src))
	if ext == "" {
		ext = ".png"
	}
	dst := filepath.Join(bundleDir, "icons", binaryName+ext)
	if err := copyRegularFile(src, dst); err != nil {
		return false, "", fmt.Errorf("copy icon %q: %w", src, err)
	}
	return true, dst, nil
}

func findLinuxIconSource(appDir string, configured []string) string {
	var pngEntries []string
	var svgEntries []string

	if len(configured) > 0 {
		for _, raw := range configured {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			switch strings.ToLower(filepath.Ext(trimmed)) {
			case ".png":
				pngEntries = append(pngEntries, trimmed)
			case ".svg":
				svgEntries = append(svgEntries, trimmed)
			}
		}
		sort.SliceStable(pngEntries, func(i, j int) bool {
			return pngPriority(pngEntries[i]) < pngPriority(pngEntries[j])
		})
	} else {
		pngEntries = []string{
			filepath.Join("icons", "icon.png"),
			filepath.Join("..", "src-tauri", "icons", "icon.png"),
		}
		svgEntries = []string{
			filepath.Join("icons", "icon.svg"),
			filepath.Join("..", "src-tauri", "icons", "icon.svg"),
		}
	}

	for _, entry := range append(pngEntries, svgEntries...) {
		for _, cand := range resolveIconCandidates(appDir, entry, len(configured) > 0) {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func isLinuxSharedLib(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".so") || strings.Contains(lower, ".so.")
}

func bundleLinuxLibraries(appDir string, cfg core.Config, bundleDir string) ([]string, error) {
	var sources []string
	seen := make(map[string]struct{})

	addSource := func(src string, explicit bool) error {
		info, err := os.Stat(src)
		if err != nil {
			if explicit {
				return fmt.Errorf("stat library %q: %w", src, err)
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			if explicit {
				return fmt.Errorf("library %q is not a regular file", src)
			}
			return nil
		}
		base := filepath.Base(src)
		if _, dup := seen[base]; dup {
			return nil
		}
		seen[base] = struct{}{}
		sources = append(sources, src)
		return nil
	}

	for _, raw := range cfg.Bundle.Frameworks {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		src := filepath.Clean(filepath.FromSlash(trimmed))
		if !filepath.IsAbs(src) {
			src = filepath.Clean(filepath.Join(appDir, src))
		}
		if info, statErr := os.Stat(src); statErr == nil && info.IsDir() {
			entries, readErr := os.ReadDir(src)
			if readErr != nil {
				return nil, fmt.Errorf("read library dir %q: %w", src, readErr)
			}
			for _, entry := range entries {
				if isLinuxSharedLib(entry.Name()) {
					if err := addSource(filepath.Join(src, entry.Name()), false); err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		if isLinuxSharedLib(filepath.Base(src)) {
			if err := addSource(src, true); err != nil {
				return nil, err
			}
		}
	}

	for _, searchDir := range []string{
		filepath.Join(appDir, "lib"),
		filepath.Join(appDir, "frameworks"),
	} {
		entries, err := os.ReadDir(searchDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read library dir %q: %w", searchDir, err)
		}
		for _, entry := range entries {
			if isLinuxSharedLib(entry.Name()) {
				if err := addSource(filepath.Join(searchDir, entry.Name()), false); err != nil {
					return nil, err
				}
			}
		}
	}

	if len(sources) == 0 {
		return nil, nil
	}

	libDir := filepath.Join(bundleDir, "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		return nil, fmt.Errorf("create lib dir: %w", err)
	}

	bundled := make([]string, 0, len(sources))
	for _, src := range sources {
		dst := filepath.Join(libDir, filepath.Base(src))
		if err := copyRegularFile(src, dst); err != nil {
			return nil, fmt.Errorf("copy library %q: %w", src, err)
		}
		if err := os.Chmod(dst, 0o755); err != nil {
			return nil, fmt.Errorf("chmod library %q: %w", dst, err)
		}
		bundled = append(bundled, dst)
	}
	return bundled, nil
}

// renderLinuxDesktopEntry writes a freedesktop.org Desktop Entry matching the Tauri
// bundler's template. Version is the Desktop Entry spec version (not the app version),
// Exec is quoted per the spec, and StartupWMClass lets shells group the app's windows.
func renderLinuxDesktopEntry(cfg core.Config, binaryPath, iconPath string) string {
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Version=1.5\n")
	fmt.Fprintf(&b, "Name=%s\n", desktopEscapeString(cfg.ProductName))
	fmt.Fprintf(&b, "Exec=%s\n", desktopQuoteExecArg(binaryPath))
	fmt.Fprintf(&b, "StartupWMClass=%s\n", desktopEscapeString(filepath.Base(binaryPath)))
	if iconPath != "" {
		fmt.Fprintf(&b, "Icon=%s\n", desktopEscapeString(iconPath))
	}
	b.WriteString("Terminal=false\n")
	category, _ := categoryFor(cfg) // validated before the build
	fmt.Fprintf(&b, "Categories=%s\n", category.desktop)
	return b.String()
}

// desktopEscapeString applies the Desktop Entry "string" escapes (\\, \n, \t, \r).
func desktopEscapeString(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\t", "\\t", "\r", "\\r").Replace(s)
}

// desktopQuoteExecArg quotes one Exec argument: field codes are disabled by doubling "%",
// arguments with reserved characters are double-quoted with ", `, $ and \ backslash-escaped,
// and the string-level escape is applied on top, as the Desktop Entry spec requires.
func desktopQuoteExecArg(arg string) string {
	arg = strings.ReplaceAll(arg, "%", "%%")
	if !strings.ContainsAny(arg, " \t\n\"'\\><~|&;$*?#()`") {
		return desktopEscapeString(arg)
	}
	quoted := strings.NewReplacer(`"`, `\"`, "`", "\\`", "$", `\$`, `\`, `\\`).Replace(arg)
	return desktopEscapeString(`"` + quoted + `"`)
}
