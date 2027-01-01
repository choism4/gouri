package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/bundletype"
	"github.com/choism4/gouri/pkg/core"
)

// Claim kinds: what each file of a built app folder is, so installers can lay it out the way
// tauri-bundler does (binaries in bin/, resources in lib/<productName>/, ...).
const (
	claimKindBinary   = "binary"
	claimKindSidecar  = "sidecar"
	claimKindResource = "resource"
	claimKindLibrary  = "library"
	claimKindMeta     = "meta" // .desktop entry and icon of the portable folder; installers regenerate them
)

// claimKindOf classifies an outputClaims owner string.
func claimKindOf(owner string) string {
	switch {
	case owner == "the app executable":
		return claimKindBinary
	case strings.HasPrefix(owner, "externalBin "):
		return claimKindSidecar
	case strings.HasPrefix(owner, "bundle.resources "):
		return claimKindResource
	case owner == "a bundled shared library" || owner == "a bundled DLL":
		return claimKindLibrary
	default:
		return claimKindMeta
	}
}

// builtApp is the portable output of a Windows or Linux build that installers package.
type builtApp struct {
	signer     *windowsSigner
	signed     map[string]string // staged copies of sidecars and resources
	dir        string            // folder holding the files below
	binaryName string            // file name of the main executable
	claims     outputClaims
	marked     string // copy of the main executable that names its installer, see markBinary
}

// markBinary copies the main executable into dir and writes into the copy which installer it goes into. The updater and
// getBundleType of @tauri-apps/api/app read it there.
func (b builtApp) markBinary(dir, target string, stderr io.Writer) (builtApp, error) {
	files, err := b.filesOfKind(claimKindBinary)
	if err != nil {
		return b, err
	}
	for _, f := range files {
		program, err := os.ReadFile(f.src)
		if err != nil {
			return b, err
		}
		if !bundletype.Set(program, target) {
			fmt.Fprintf(stderr, "gouri build: warning: the program has no place for the kind of its installer (%s), so its updater takes the update for any kind; go get the version of Gouri that this command has\n", target)
			return b, nil
		}
		b.marked = filepath.Join(dir, target+filepath.Ext(f.src))
		if err := os.WriteFile(b.marked, program, 0o755); err != nil {
			return b, err
		}
	}
	return b, nil
}

// installEntry is one file of an installer payload: src on disk, rel its slash-separated
// path in the installed tree.
type installEntry struct {
	src  string
	rel  string
	exec bool
}

// filesOfKind returns the claimed files of one kind with their paths relative to the app dir.
func (b builtApp) filesOfKind(kind string) ([]installEntry, error) {
	var out []installEntry
	for _, p := range b.claims.files() {
		if claimKindOf(b.claims[claimKey(p)].owner) != kind {
			continue
		}
		rel, err := filepath.Rel(b.dir, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("bundled file %s is outside %s", p, b.dir)
		}
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("stat bundled file: %w", err)
		}
		if signed := b.signed[p]; signed != "" {
			p = signed
		}
		if kind == claimKindBinary && b.marked != "" {
			p = b.marked
		}
		out = append(out, installEntry{src: p, rel: filepath.ToSlash(rel), exec: info.Mode().Perm()&0o111 != 0})
	}
	return out, nil
}

// installerManufacturer is tauri-bundler's publisher fallback: bundle.publisher, else the
// identifier's second segment.
func installerManufacturer(cfg core.Config) string {
	if p := strings.TrimSpace(cfg.Bundle.Publisher); p != "" {
		return p
	}
	return winCompanyName(cfg.Identifier)
}

// windowsInstallerArch is the arch suffix tauri-bundler puts in NSIS and MSI file names.
func windowsInstallerArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "x64", nil
	case "386":
		return "x86", nil
	case "arm64":
		return "arm64", nil
	}
	return "", fmt.Errorf("Windows installers are not built for GOARCH=%s", goarch)
}

// debArch is the Debian architecture name for goarch.
func debArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "amd64", nil
	case "386":
		return "i386", nil
	case "arm64":
		return "arm64", nil
	case "arm":
		return "armhf", nil
	case "riscv64":
		return "riscv64", nil
	}
	return "", fmt.Errorf(".deb packages are not built for GOARCH=%s", goarch)
}

// appImageArch is the arch suffix of AppImage file names and runtimes.
func appImageArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "amd64", nil
	case "386":
		return "i386", nil
	case "arm64":
		return "aarch64", nil
	case "arm":
		return "armhf", nil
	}
	return "", fmt.Errorf("AppImages are not built for GOARCH=%s", goarch)
}

// encodeICO writes images as an .ico file (ICONDIR, ICONDIRENTRYs, image data).
func encodeICO(images []winIconImage) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(images))})
	offset := uint32(6 + 16*len(images))
	for _, img := range images {
		b.Write([]byte{img.width, img.height, img.colors, 0})
		_ = binary.Write(&b, binary.LittleEndian, img.planes)
		_ = binary.Write(&b, binary.LittleEndian, img.bitCount)
		_ = binary.Write(&b, binary.LittleEndian, uint32(len(img.data)))
		_ = binary.Write(&b, binary.LittleEndian, offset)
		offset += uint32(len(img.data))
	}
	for _, img := range images {
		b.Write(img.data)
	}
	return b.Bytes()
}

// writeInstallerIcon writes the app icon as an .ico into dir for the NSIS and MSI
// installers; it returns "" when the app has no icon.
func writeInstallerIcon(appDir string, cfg core.Config, dir string) (string, error) {
	_, images, err := loadWindowsIcon(appDir, cfg.Bundle.Icon)
	if err != nil || len(images) == 0 {
		return "", err
	}
	p := filepath.Join(dir, "icon.ico")
	return p, os.WriteFile(p, encodeICO(images), 0o644)
}

// uuidV5 implements RFC 4122 name-based UUIDs (SHA-1), as the uuid crate's new_v5.
func uuidV5(namespace [16]byte, name string) string {
	h := sha1.New()
	h.Write(namespace[:])
	h.Write([]byte(name))
	sum := h.Sum(nil)
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// uuidNamespaceDNS is RFC 4122's DNS namespace (6ba7b810-9dad-11d1-80b4-00c04fd430c8).
var uuidNamespaceDNS = [16]byte{0x6b, 0xa7, 0xb8, 0x10, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}

// bundleDisabled distinguishes a Tauri opt-out and [] from Gouri's
// legacy default (no installer unless targets are supplied).
func bundleDisabled(b core.BundleConfig) bool {
	return (b.Active != nil && !*b.Active) || (b.Targets != nil && len(b.Targets) == 0)
}

func tauriCLI13(cli string) bool {
	ver, _, ok := splitVersion("v" + cli)
	return ok && ver[0] == 2 && !versionBefore("v"+cli, "v2.13.0")
}

// resolveInstallerTargets applies --bundles / --no-bundle over bundle.targets.
func resolveInstallerTargets(cfg core.Config, bundlesFlag string, noBundle bool, goos string) ([]string, error) {
	if noBundle {
		if bundlesFlag != "" {
			return nil, errors.New("--bundles and --no-bundle cannot be used together")
		}
		return nil, nil
	}
	targets := cfg.Bundle.Targets
	if bundlesFlag == "" {
		if bundleDisabled(cfg.Bundle) {
			return nil, nil
		}
		if targets == nil && cfg.Bundle.Active != nil && *cfg.Bundle.Active {
			targets = core.BundleTargets{"all"}
		}
	}
	if bundlesFlag != "" {
		parsed, err := core.ParseBundleTargets(strings.Split(bundlesFlag, ","))
		if err != nil {
			return nil, fmt.Errorf("--bundles: %w", err)
		}
		targets = parsed
		// tauri-cli rejects a --bundles format the host cannot build; dropping it silently
		// would leave the user without the installer they asked for.
		valid := map[string]bool{}
		for _, v := range core.BundleTargetsForOS(goos) {
			valid[v] = true
		}
		for _, t := range parsed {
			if t != "all" && !valid[t] {
				return nil, fmt.Errorf("--bundles %s cannot be built for %s (valid: %s)", t, goos, strings.Join(core.BundleTargetsForOS(goos), ", "))
			}
		}
	}
	resolved := targets.Resolve(goos)
	// The pre-2.13 CLI and existing Gouri applications use three Linux
	// formats for "all". An explicit target is always available.
	if goos == "linux" && hasTarget(targets, "all") && !hasTarget(targets, core.BundleTargetPacman) &&
		!tauriCLI13(cfg.Build.TauriCLIVersion) && (cfg.Bundle.Linux == nil || cfg.Bundle.Linux.Pacman == nil) {
		resolved = slices.DeleteFunc(resolved, func(t string) bool { return t == core.BundleTargetPacman })
	}
	if err := validateInstallerConfig(cfg, resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

// validateInstallerConfig rejects installer settings the selected formats cannot honour, so
// the build stops before compiling instead of producing an installer that ignores them.
func validateInstallerConfig(cfg core.Config, targets []string) error {
	if hasTarget(targets, core.BundleTargetNSIS) {
		if _, err := resolveNSISOptions(cfg); err != nil {
			return err
		}
	}
	if hasTarget(targets, core.BundleTargetMSI) {
		if _, err := resolveMSIOptions(cfg); err != nil {
			return err
		}
	}
	if hasTarget(targets, core.BundleTargetPacman) {
		if _, err := pacmanMetadata(cfg, resolveTargetArch()); err != nil {
			return err
		}
	}
	if hasTarget(targets, core.BundleTargetRpm) {
		if _, err := rpmArch(resolveTargetArch()); err != nil {
			return err
		}
		if err := validateRpmConfig(cfg); err != nil {
			return err
		}
	}
	if hasTarget(targets, core.BundleTargetAppImage) && cfg.Bundle.Linux != nil && cfg.Bundle.Linux.AppImage != nil {
		for k := range cfg.Bundle.Linux.AppImage.Files {
			if _, err := appImageFileTarget(k); err != nil {
				return err
			}
		}
	}
	if hasTarget(targets, core.BundleTargetDeb) && cfg.Bundle.Linux != nil && cfg.Bundle.Linux.Deb != nil {
		deb := cfg.Bundle.Linux.Deb
		for k, src := range deb.Files {
			if _, err := debFileTarget(k); err != nil {
				return err
			}
			if strings.TrimSpace(src) == "" {
				return fmt.Errorf("bundle.linux.deb.files source for %q is empty", k)
			}
		}
		for _, field := range debRelations(*deb) {
			for _, v := range field.values {
				if strings.ContainsAny(v, "\r\n") {
					return fmt.Errorf("bundle.linux.deb.%s entry %q contains a line break, which would add fields to the package's control file", strings.ToLower(field.key), v)
				}
			}
		}
	}
	return nil
}

// wixUpgradeCode returns bundle.windows.wix.upgradeCode without braces, or
// the GUID tauri-bundler derives: UUID v5 (DNS namespace) of "<productName>.exe.app.x64".
func wixUpgradeCode(cfg core.Config) (string, error) {
	if cfg.Bundle.Windows != nil && cfg.Bundle.Windows.Wix != nil {
		if code := strings.TrimSpace(cfg.Bundle.Windows.Wix.UpgradeCode); code != "" {
			trimmed := strings.TrimSuffix(strings.TrimPrefix(code, "{"), "}")
			if !guidPattern.MatchString(trimmed) {
				return "", fmt.Errorf("bundle.windows.wix.upgradeCode %q is not a GUID (xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx)", code)
			}
			return trimmed, nil
		}
	}
	return uuidV5(uuidNamespaceDNS, cfg.ProductName+".exe.app.x64"), nil
}

var guidPattern = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)

func hasTarget(targets []string, name string) bool {
	for _, t := range targets {
		if t == name {
			return true
		}
	}
	return false
}

// platformBuildOpts carries the gouri build options the Windows and Linux builds need.
type platformBuildOpts struct {
	inputs     buildInputs
	noSign     bool
	jsonOut    bool
	installers []string
	updater    updaterFlags
}

// buildInstallers builds the requested installers from the portable app folder and, with
// bundle.createUpdaterArtifacts, signs them for tauri-plugin-updater. Like Tauri v2, the
// installers themselves are the updater artifacts; "v1Compatible" also writes the archives
// the Tauri v1 updater downloads (<setup>.nsis.zip, <msi>.msi.zip, <AppImage>.tar.gz) and
// lists those in the manifest.
func buildInstallers(appDir, outDir string, cfg core.Config, app builtApp, goos string, opts platformBuildOpts, stderr io.Writer) ([]string, *updaterReport, error) {
	goarch := resolveTargetArch()
	var built []string
	var artifacts []updaterArtifact
	marks, err := os.MkdirTemp("", "gouri-installers-*")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(marks)
	portable := app
	if goos == "windows" && len(opts.installers) > 0 {
		signer, err := newWindowsSigner(appDir, cfg, opts.noSign)
		if err != nil {
			return nil, nil, err
		}
		if signer != nil {
			if err := signer.stage(&portable, marks); err != nil {
				return nil, nil, err
			}
		}
	}
	for _, target := range opts.installers {
		app, err := portable.markBinary(marks, target, stderr)
		if err != nil {
			return nil, nil, fmt.Errorf("bundle %s: %w", target, err)
		}
		if app.signer != nil {
			if err := app.signer.signMain(&app, marks, target); err != nil {
				return nil, nil, err
			}
		}
		var (
			paths []string
			p     string
		)
		switch target {
		case core.BundleTargetPacman:
			paths, err = buildPacman(appDir, outDir, cfg, app, goarch)
		case core.BundleTargetDeb:
			p, err = buildDeb(appDir, outDir, cfg, app, goarch)
		case core.BundleTargetRpm:
			p, err = buildRpm(appDir, outDir, cfg, app, goarch, opts.noSign)
		case core.BundleTargetAppImage:
			p, err = buildAppImage(appDir, outDir, cfg, app, goarch)
		case core.BundleTargetNSIS:
			p, err = buildNSIS(appDir, outDir, cfg, app, goarch, stderr)
		case core.BundleTargetMSI:
			// One MSI per bundle.windows.wix.language.
			paths, err = buildMSI(appDir, outDir, cfg, app, goarch, stderr)
		default:
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("bundle %s: %w", target, err)
		}
		if p != "" {
			paths = []string{p}
		}
		for i, p := range paths {
			if app.signer != nil {
				if err := app.signer.sign(p); err != nil {
					return nil, nil, err
				}
			}
			built = append(built, p)
			// The Arch recipe and its sources are not updater downloads.
			if target == core.BundleTargetPacman || cfg.Bundle.CreateUpdaterArtifacts == core.UpdaterArtifactsOff {
				continue
			}
			// Every installer is signed; latest.json has one entry per installer type, the
			// first language's MSI (en-US unless bundle.windows.wix.language says otherwise).
			unlisted := i > 0
			if cfg.Bundle.CreateUpdaterArtifacts == core.UpdaterArtifactsV1Compatible {
				var archive string
				switch target {
				case core.BundleTargetNSIS:
					archive = strings.TrimSuffix(p, ".exe") + ".nsis.zip"
					err = createSingleFileZip(p, archive)
				case core.BundleTargetMSI:
					archive = strings.TrimSuffix(p, ".msi") + ".msi.zip"
					err = createSingleFileZip(p, archive)
				case core.BundleTargetAppImage:
					archive = p + ".tar.gz"
					err = createSingleFileTarGz(p, archive)
				}
				if err != nil {
					return nil, nil, err
				}
				if archive != "" {
					// tauri-cli signs both the installer and its v1 archive; the manifest lists the archive.
					artifacts = append(artifacts, updaterArtifact{Path: p, Installer: target, unlisted: true})
					artifacts = append(artifacts, updaterArtifact{Path: archive, Installer: target, unlisted: unlisted})
					built = append(built, archive)
					continue
				}
			}
			artifacts = append(artifacts, updaterArtifact{Path: p, Installer: target, unlisted: unlisted})
		}
	}
	if opts.noSign || len(artifacts) == 0 || cfg.Bundle.CreateUpdaterArtifacts == core.UpdaterArtifactsOff {
		return built, nil, nil
	}
	rep, err := produceUpdaterArtifacts(appDir, outDir, cfg, opts.updater, goos, goarch, artifacts, stderr)
	if err != nil {
		return nil, nil, err
	}
	return built, rep, nil
}

// createSingleFileZip stores src as the only entry of a zip (tauri-bundler's create_zip).
func createSingleFileZip(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	hdr, err := zip.FileInfoHeader(info)
	if err == nil {
		hdr.Name = filepath.Base(src)
		hdr.Method = zip.Store
		var w io.Writer
		if w, err = zw.CreateHeader(hdr); err == nil {
			_, err = io.Copy(w, in)
		}
	}
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

// createSingleFileTarGz archives src alone (tauri-bundler's AppImage v1 updater archive).
func createSingleFileTarGz(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	err = writeTarGzPlain(out, filepath.Base(src), src, info)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

func writeTarGzPlain(w io.Writer, name, src string, info os.FileInfo) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = name
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	f.Close()
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
