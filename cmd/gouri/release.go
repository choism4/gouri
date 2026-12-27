package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

type releaseCommandRunner func(name string, args ...string) ([]byte, error)

func defaultReleaseCommandRunner(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

type macOSSignConfig struct {
	Identity        string
	Entitlements    string
	HardenedRuntime bool
	Explicit        bool
}

func (c macOSSignConfig) isAdHoc() bool {
	id := strings.TrimSpace(c.Identity)
	return id == "" || id == "-"
}

type notarizeConfig struct {
	Profile  string
	AppleID  string
	TeamID   string
	Password string
}

func resolveMacOSSignConfig(appDir string, cfg core.Config, flagIdentity, flagEntitlements string, flagHardened bool) (macOSSignConfig, error) {
	var out macOSSignConfig

	if cfg.Bundle.MacOS != nil {
		if id := strings.TrimSpace(cfg.Bundle.MacOS.SigningIdentity); id != "" {
			out.Identity = id
			out.Explicit = true
		}
		if ent := strings.TrimSpace(cfg.Bundle.MacOS.Entitlements); ent != "" {
			out.Entitlements = ent
		}
		out.HardenedRuntime = cfg.Bundle.MacOS.HardenedRuntime
	} else if cfg.App.TauriWindowDefaults {
		// Tauri defaults to hardened runtime even if an identity is
		// supplied only at build time. This does not select an identity.
		out.HardenedRuntime = true
	}

	if envID := strings.TrimSpace(os.Getenv("GOURI_CODESIGN_IDENTITY")); envID != "" {
		out.Identity = envID
		out.Explicit = true
	}
	if id := strings.TrimSpace(flagIdentity); id != "" {
		out.Identity = id
		out.Explicit = true
	}
	if out.Identity == "" {
		out.Identity = "-"
	}

	if ent := strings.TrimSpace(flagEntitlements); ent != "" {
		out.Entitlements = ent
	}
	if flagHardened {
		out.HardenedRuntime = true
	}

	if out.Entitlements != "" {
		resolved, err := resolveExistingBundleAsset(appDir, out.Entitlements)
		if err != nil {
			return macOSSignConfig{}, fmt.Errorf("resolve entitlements %q: %w", out.Entitlements, err)
		}
		out.Entitlements = resolved
	}

	return out, nil
}

func resolveNotarizeConfig(flagProfile string) notarizeConfig {
	profile := strings.TrimSpace(flagProfile)
	if profile == "" {
		profile = strings.TrimSpace(os.Getenv("GOURI_NOTARY_PROFILE"))
	}
	appleID := firstNonEmptyString(os.Getenv("GOURI_APPLE_ID"), os.Getenv("APPLE_ID"))
	teamID := firstNonEmptyString(os.Getenv("GOURI_APPLE_TEAM_ID"), os.Getenv("APPLE_TEAM_ID"))
	password := firstNonEmptyString(os.Getenv("GOURI_APPLE_PASSWORD"), os.Getenv("APPLE_APP_SPECIFIC_PASSWORD"))
	return notarizeConfig{
		Profile:  profile,
		AppleID:  appleID,
		TeamID:   teamID,
		Password: password,
	}
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func resolveExistingBundleAsset(appDir, raw string) (string, error) {
	cleaned := filepath.Clean(filepath.FromSlash(strings.TrimSpace(raw)))
	if filepath.IsAbs(cleaned) {
		if _, err := os.Lstat(cleaned); err != nil {
			return "", err
		}
		return cleaned, nil
	}
	candidates := []string{
		filepath.Clean(filepath.Join(appDir, cleaned)),
		filepath.Clean(filepath.Join(appDir, "..", "src-tauri", cleaned)),
	}
	var lastErr error
	for _, cand := range candidates {
		if _, err := os.Lstat(cand); err == nil {
			return cand, nil
		} else {
			lastErr = err
		}
	}
	return "", lastErr
}

// ensureFrameworksRpath adds @executable_path/../Frameworks to the built macOS
// Mach-O binary so dynamic libraries bundled in Contents/Frameworks resolve cleanly.
func ensureFrameworksRpath(binaryPath string, runner releaseCommandRunner) error {
	if runner == nil {
		runner = defaultReleaseCommandRunner
	}
	out, err := runner("install_name_tool", "-add_rpath", "@executable_path/../Frameworks", binaryPath)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(strings.ToLower(msg), "would duplicate path") {
			return nil
		}
		if msg != "" {
			return fmt.Errorf("install_name_tool -add_rpath failed: %w\n%s", err, msg)
		}
		return fmt.Errorf("install_name_tool -add_rpath failed: %w", err)
	}
	return nil
}

// codesignArgsForArtifact builds deterministic codesign CLI arguments for either a
// nested library/framework (includeEntitlements=false) or the outer .app bundle
// (includeEntitlements=true).
func codesignArgsForArtifact(targetPath string, signCfg macOSSignConfig, includeEntitlements bool) []string {
	identity := strings.TrimSpace(signCfg.Identity)
	if identity == "" {
		identity = "-"
	}
	args := []string{"--force", "--sign", identity}
	if signCfg.HardenedRuntime && !signCfg.isAdHoc() {
		args = append(args, "--options", "runtime", "--timestamp")
	}
	if includeEntitlements && strings.TrimSpace(signCfg.Entitlements) != "" {
		args = append(args, "--entitlements", strings.TrimSpace(signCfg.Entitlements))
	}
	args = append(args, targetPath)
	return args
}

func codesignVerifyArgs(bundlePath string) []string {
	return []string{"--verify", "--deep", "--strict", bundlePath}
}

// collectInsideOutSignTargets discovers nested signable artifacts inside a macOS .app
// bundle in strict inside-out order (deepest nested libraries/binaries before their
// enclosing .framework bundles, skipping symlinks).
func collectInsideOutSignTargets(bundlePath string) ([]string, error) {
	contentsDir := filepath.Join(bundlePath, "Contents")
	seen := make(map[string]struct{})
	var targets []string
	// Sidecar executables (bundle.externalBin) live next to the main executable in
	// Contents/MacOS; the main executable itself is signed with the outer bundle.
	mainExe := mainBundleExecutable(bundlePath)
	if entries, err := os.ReadDir(filepath.Join(contentsDir, "MacOS")); err == nil {
		for _, e := range entries {
			p := filepath.Join(contentsDir, "MacOS", e.Name())
			if e.Name() == mainExe || e.Type()&os.ModeSymlink != 0 || !e.Type().IsRegular() {
				continue
			}
			if isLikelyMachOOrFrameworkBinary(p) {
				targets = append(targets, p)
				seen[filepath.Clean(p)] = struct{}{}
			}
		}
	}

	roots := []string{
		filepath.Join(contentsDir, "Frameworks"),
		filepath.Join(contentsDir, "PlugIns"),
		filepath.Join(contentsDir, "Helpers"),
	}

	addTarget := func(p string) {
		c := filepath.Clean(p)
		if _, dup := seen[c]; dup {
			return
		}
		seen[c] = struct{}{}
		targets = append(targets, c)
	}

	for _, root := range roots {
		if _, err := os.Stat(root); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}

		err := filepath.Walk(root, func(p string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if p == root {
				return nil
			}
			// Use Lstat to avoid signing symlinks directly.
			linfo, lerr := os.Lstat(p)
			if lerr != nil {
				return lerr
			}
			if linfo.Mode()&os.ModeSymlink != 0 {
				return nil
			}

			lower := strings.ToLower(p)
			if linfo.IsDir() {
				if strings.HasSuffix(lower, ".framework") || strings.HasSuffix(lower, ".app") || strings.HasSuffix(lower, ".xpc") {
					addTarget(p)
				}
				return nil
			}
			if !linfo.Mode().IsRegular() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext == ".dylib" || ext == ".so" {
				addTarget(p)
				return nil
			}
			// Executable binaries nested inside Frameworks/Helpers (e.g. Foo.framework/Versions/A/Foo).
			if linfo.Mode().Perm()&0o111 != 0 && isLikelyMachOOrFrameworkBinary(p) {
				addTarget(p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	// Sort deepest paths first so inner dylibs/binaries are signed before enclosing .framework bundles.
	sort.Slice(targets, func(i, j int) bool {
		di := strings.Count(filepath.ToSlash(targets[i]), "/")
		dj := strings.Count(filepath.ToSlash(targets[j]), "/")
		if di != dj {
			return di > dj
		}
		return targets[i] < targets[j]
	})

	return targets, nil
}

func isLikelyMachOOrFrameworkBinary(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [4]byte
	if n, _ := f.Read(hdr[:]); n < 4 {
		return false
	}
	// Mach-O 32/64 little/big endian and Fat/Universal binary magic headers.
	switch hdr {
	case [4]byte{0xfe, 0xed, 0xfa, 0xce},
		[4]byte{0xce, 0xfa, 0xed, 0xfe},
		[4]byte{0xfe, 0xed, 0xfa, 0xcf},
		[4]byte{0xcf, 0xfa, 0xed, 0xfe},
		[4]byte{0xca, 0xfe, 0xba, 0xbe},
		[4]byte{0xbe, 0xba, 0xfe, 0xca}:
		return true
	default:
		return false
	}
}

// signMacOSBundle performs inside-out signing of all nested frameworks/dylibs,
// signs the outer .app bundle, and verifies the result with `codesign --verify --deep --strict`.
func signMacOSBundle(bundlePath string, signCfg macOSSignConfig, runner releaseCommandRunner) error {
	if runner == nil {
		runner = defaultReleaseCommandRunner
	}

	nested, err := collectInsideOutSignTargets(bundlePath)
	if err != nil {
		return fmt.Errorf("collect nested sign targets: %w", err)
	}
	macOSDir := filepath.Join(bundlePath, "Contents", "MacOS")
	for _, target := range nested {
		// Executables (sidecars) get the app entitlements like tauri-bundler's sign targets;
		// notarization rejects nested executables without hardened runtime and a timestamp.
		args := codesignArgsForArtifact(target, signCfg, filepath.Dir(target) == macOSDir)
		if out, err := runner("codesign", args...); err != nil {
			return formatReleaseCmdErr("codesign nested artifact "+filepath.Base(target), err, out)
		}
	}

	bundleArgs := codesignArgsForArtifact(bundlePath, signCfg, true)
	if out, err := runner("codesign", bundleArgs...); err != nil {
		return formatReleaseCmdErr("codesign app bundle", err, out)
	}

	verifyArgs := codesignVerifyArgs(bundlePath)
	if out, err := runner("codesign", verifyArgs...); err != nil {
		return formatReleaseCmdErr("codesign --verify --deep --strict", err, out)
	}

	return nil
}

// createDMG builds a compressed UDZO .dmg image containing bundlePath using hdiutil.
func createDMG(bundlePath, dmgPath, volumeName string, runner releaseCommandRunner) error {
	if runner == nil {
		runner = defaultReleaseCommandRunner
	}
	if strings.TrimSpace(volumeName) == "" {
		volumeName = strings.TrimSuffix(filepath.Base(bundlePath), ".app")
	}

	stageDir, err := os.MkdirTemp(filepath.Dir(dmgPath), ".gouri-dmg-stage-*")
	if err != nil {
		return fmt.Errorf("create DMG staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	stagedApp := filepath.Join(stageDir, filepath.Base(bundlePath))
	if err := copyPathPreservingSymlinks(bundlePath, stagedApp); err != nil {
		return fmt.Errorf("stage .app for DMG: %w", err)
	}
	if runtime.GOOS == "darwin" {
		_ = os.Symlink("/Applications", filepath.Join(stageDir, "Applications"))
	}

	_ = os.Remove(dmgPath)
	args := []string{
		"create",
		"-volname", volumeName,
		"-srcfolder", stageDir,
		"-ov",
		"-format", "UDZO",
		dmgPath,
	}
	if out, err := runner("hdiutil", args...); err != nil {
		return formatReleaseCmdErr("hdiutil create", err, out)
	}
	return nil
}

func notarySubmitArgs(artifactPath string, nCfg notarizeConfig) ([]string, error) {
	args := []string{"notarytool", "submit", artifactPath}
	if profile := strings.TrimSpace(nCfg.Profile); profile != "" {
		args = append(args, "--keychain-profile", profile, "--wait")
		return args, nil
	}
	if nCfg.AppleID != "" && nCfg.TeamID != "" && nCfg.Password != "" {
		args = append(args,
			"--apple-id", nCfg.AppleID,
			"--team-id", nCfg.TeamID,
			"--password", nCfg.Password,
			"--wait",
		)
		return args, nil
	}
	return nil, errors.New("notarization requires --notary-profile / GOURI_NOTARY_PROFILE or APPLE_ID + APPLE_TEAM_ID + APPLE_APP_SPECIFIC_PASSWORD env vars")
}

// notarizeMacOSArtifact submits the signed .dmg (or a temporary ditto .zip of bundlePath)
// to Apple's notarization service via `xcrun notarytool submit --wait`, staples the
// ticket via `xcrun stapler staple`, and verifies Gatekeeper execution via `spctl`.
func notarizeMacOSArtifact(bundlePath, dmgPath string, signCfg macOSSignConfig, nCfg notarizeConfig, runner releaseCommandRunner) error {
	if runner == nil {
		runner = defaultReleaseCommandRunner
	}
	if signCfg.isAdHoc() {
		return errors.New("notarization requires a Developer ID signing identity (set bundle.macOS.signingIdentity, --sign-identity, or GOURI_CODESIGN_IDENTITY)")
	}

	submitTarget := dmgPath
	var cleanupZip string
	if submitTarget == "" {
		tmpDir, err := os.MkdirTemp(filepath.Dir(bundlePath), ".gouri-notary-*")
		if err != nil {
			return fmt.Errorf("create notary staging dir: %w", err)
		}
		defer os.RemoveAll(tmpDir)
		cleanupZip = filepath.Join(tmpDir, strings.TrimSuffix(filepath.Base(bundlePath), ".app")+".zip")
		if out, err := runner("ditto", "-c", "-k", "--keepParent", bundlePath, cleanupZip); err != nil {
			return formatReleaseCmdErr("ditto zip for notarization", err, out)
		}
		submitTarget = cleanupZip
	} else {
		// Sign the DMG before notarizing it.
		dmgSignArgs := []string{"--force", "--sign", signCfg.Identity, "--timestamp", dmgPath}
		if out, err := runner("codesign", dmgSignArgs...); err != nil {
			return formatReleaseCmdErr("codesign dmg", err, out)
		}
	}

	submitArgs, err := notarySubmitArgs(submitTarget, nCfg)
	if err != nil {
		return err
	}
	if out, err := runner("xcrun", submitArgs...); err != nil {
		return formatReleaseCmdErr("xcrun notarytool submit", err, out)
	}

	if out, err := runner("xcrun", "stapler", "staple", bundlePath); err != nil {
		return formatReleaseCmdErr("xcrun stapler staple (.app)", err, out)
	}
	if dmgPath != "" {
		if out, err := runner("xcrun", "stapler", "staple", dmgPath); err != nil {
			return formatReleaseCmdErr("xcrun stapler staple (.dmg)", err, out)
		}
	}
	if out, err := runner("spctl", "--assess", "--type", "execute", "-vv", bundlePath); err != nil {
		return formatReleaseCmdErr("spctl --assess --type execute", err, out)
	}
	return nil
}

func formatReleaseCmdErr(label string, err error, out []byte) error {
	msg := strings.TrimSpace(string(out))
	if msg != "" {
		return fmt.Errorf("%s failed: %w\n%s", label, err, msg)
	}
	return fmt.Errorf("%s failed: %w", label, err)
}

// mainBundleExecutable returns CFBundleExecutable from Contents/Info.plist ("" if unknown).
func mainBundleExecutable(bundlePath string) string {
	raw, err := os.ReadFile(filepath.Join(bundlePath, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	dict, err := parsePlistXML(raw)
	if err != nil {
		return ""
	}
	name, _ := dict["CFBundleExecutable"].(string)
	return name
}
