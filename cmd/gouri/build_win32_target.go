package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

func resolveTargetOS() string {
	if envOS := strings.ToLower(strings.TrimSpace(os.Getenv("GOOS"))); envOS != "" {
		return envOS
	}
	return runtime.GOOS
}

func runWindowsBuild(absDir, resolvedOut string, cfg core.Config, opts platformBuildOpts, stdout, stderr io.Writer) error {
	jsonOut := opts.jsonOut
	binaryName := resolveMainBinaryName(cfg) + ".exe"
	binaryPath := filepath.Join(resolvedOut, binaryName)

	if err := os.MkdirAll(resolvedOut, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	start := time.Now()
	synced, syncedFrom, err := syncFrontendAssets(absDir, cfg.Build, true)
	if err != nil {
		return fmt.Errorf("sync frontendDist: %w", err)
	}
	var winResources string
	if err := withWindowsResources(absDir, cfg, resolveTargetArch(), func(summary string) error {
		winResources = summary
		return runConfiguredGoBuild(absDir, binaryPath, true, stderr, cfg, opts.inputs, nil)
	}); err != nil {
		return err
	}

	if err := opts.inputs.runBeforeBundle(absDir, cfg, len(opts.installers) > 0, stderr); err != nil {
		return err
	}
	dllsBundled, err := bundleWindowsDLLs(absDir, cfg, resolvedOut)
	if err != nil {
		return fmt.Errorf("bundle Windows DLLs: %w", err)
	}

	claims := outputClaims{}
	if err := claims.claim(binaryPath, "the app executable"); err != nil {
		return err
	}
	if err := claims.claimAll(dllsBundled, "a bundled DLL"); err != nil {
		return err
	}
	// Tauri's resource_dir on Windows is the executable's directory.
	resourcesBundled, err := bundleBinaryResources(absDir, cfg, resolvedOut, "windows", claims)
	if err != nil {
		return fmt.Errorf("bundle resources: %w", err)
	}
	sidecarsBundled, err := bundleExternalBins(absDir, cfg, resolvedOut, binaryName, "windows", resolveTargetArch(), claims)
	if err != nil {
		return fmt.Errorf("bundle externalBin: %w", err)
	}

	info, err := os.Stat(binaryPath)
	if err != nil {
		return fmt.Errorf("stat built binary: %w", err)
	}

	installers, updRep, err := buildInstallers(absDir, resolvedOut, cfg, builtApp{dir: resolvedOut, binaryName: binaryName, claims: claims}, "windows", opts, stderr)
	if err != nil {
		return err
	}

	report := BuildReport{
		ProductName:        cfg.ProductName,
		Identifier:         cfg.Identifier,
		Version:            cfg.Version,
		BundlePath:         resolvedOut,
		BinaryPath:         binaryPath,
		BinaryBytes:        info.Size(),
		BuildDurationMs:    time.Since(start).Milliseconds(),
		FrontendDistSynced: synced,
		FrameworksBundled:  dllsBundled,
		ResourcesBundled:   resourcesBundled,
		SidecarsBundled:    sidecarsBundled,
		Installers:         installers,
		Updater:            updRep,
		WindowsResources:   winResources,
		IconBundled:        strings.HasPrefix(winResources, "icon "),
	}

	if jsonOut {
		return encodeJSON(stdout, report)
	}

	fmt.Fprintf(stdout, "Gouri Windows build complete (%d ms)\n", report.BuildDurationMs)
	fmt.Fprintf(stdout, "  Product: %s (%s)\n", report.ProductName, report.Version)
	if synced {
		fmt.Fprintf(stdout, "  Synced:  %s -> %s\n", syncedFrom, filepath.Join(absDir, "dist"))
	}
	fmt.Fprintf(stdout, "  Win32 resources: %s\n", winResources)
	if len(dllsBundled) > 0 {
		fmt.Fprintf(stdout, "  DLLs:    %s\n", strings.Join(dllsBundled, ", "))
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
	fmt.Fprintf(stdout, "  Output:  %s\n", report.BundlePath)
	fmt.Fprintf(stdout, "  Binary:  %s (%d bytes)\n", report.BinaryPath, report.BinaryBytes)
	return nil
}

func bundleWindowsDLLs(appDir string, cfg core.Config, outDir string) ([]string, error) {
	var sources []string
	seenNames := make(map[string]struct{})

	addDLL := func(src string, explicit bool) error {
		info, err := os.Stat(src)
		if err != nil {
			if explicit {
				return fmt.Errorf("stat dll %q: %w", src, err)
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			if explicit {
				return fmt.Errorf("dll %q is not a regular file", src)
			}
			return nil
		}
		key := strings.ToLower(filepath.Base(src))
		if _, dup := seenNames[key]; dup {
			return nil
		}
		seenNames[key] = struct{}{}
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
				return nil, fmt.Errorf("read dll dir %q: %w", src, readErr)
			}
			for _, entry := range entries {
				if strings.EqualFold(filepath.Ext(entry.Name()), ".dll") {
					if err := addDLL(filepath.Join(src, entry.Name()), false); err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		if strings.EqualFold(filepath.Ext(src), ".dll") {
			if err := addDLL(src, true); err != nil {
				return nil, err
			}
		}
	}

	for _, searchDir := range []string{
		appDir,
		filepath.Join(appDir, "lib"),
		filepath.Join(appDir, "bin"),
	} {
		entries, err := os.ReadDir(searchDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read dll dir %q: %w", searchDir, err)
		}
		for _, entry := range entries {
			if strings.EqualFold(filepath.Ext(entry.Name()), ".dll") {
				if err := addDLL(filepath.Join(searchDir, entry.Name()), false); err != nil {
					return nil, err
				}
			}
		}
	}

	if len(sources) == 0 {
		return nil, nil
	}

	bundled := make([]string, 0, len(sources))
	for _, src := range sources {
		dst := filepath.Join(outDir, filepath.Base(src))
		if filepath.Clean(src) == filepath.Clean(dst) {
			bundled = append(bundled, dst)
			continue
		}
		if err := copyRegularFile(src, dst); err != nil {
			return nil, fmt.Errorf("copy dll %q: %w", src, err)
		}
		bundled = append(bundled, dst)
	}
	return bundled, nil
}
