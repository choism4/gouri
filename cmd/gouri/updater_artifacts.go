package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/minisign"
)

// Environment variables holding the updater signing key, as the Tauri CLI reads them. The
// GOURI_ spellings take precedence when both are set.
var (
	signingKeyEnvs         = []string{"GOURI_SIGNING_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY"}
	signingKeyPasswordEnvs = []string{"GOURI_SIGNING_PRIVATE_KEY_PASSWORD", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD"}
)

// updaterFlags are the `gouri build` options for the update manifest.
type updaterFlags struct {
	baseURL      string // where the artifacts will be hosted; enables latest.json
	manifestPath string // latest.json path (default <out>/latest.json)
	notes        string
}

// updaterArtifact is a file the updater downloads, tagged with tauri-plugin-updater's
// installer name (app, appimage, deb, rpm, nsis, msi).
type updaterArtifact struct {
	Path      string
	Installer string
	// unlisted artifacts are signed but left out of latest.json: with "v1Compatible" the
	// manifest points at the v1 archive of an installer, not the installer itself.
	unlisted bool
}

// signedUpdaterArtifact is an updater artifact with its `.sig` file.
type signedUpdaterArtifact struct {
	Path      string `json:"path"`
	Installer string `json:"installer"`
	SigPath   string `json:"signaturePath"`
	signature string
	unlisted  bool
}

// updaterReport is the updater section of the build report.
type updaterReport struct {
	Artifacts []signedUpdaterArtifact `json:"artifacts"`
	Manifest  string                  `json:"manifest,omitempty"`
}

// checkUpdaterConfig fails early, before compiling, when updater artifacts are requested
// without what signing them needs (tauri-cli reports the same problems).
func checkUpdaterConfig(cfg core.Config, flags updaterFlags) error {
	if cfg.Bundle.CreateUpdaterArtifacts == core.UpdaterArtifactsOff {
		if flags.baseURL != "" || flags.manifestPath != "" || flags.notes != "" {
			return errors.New("--updater-base-url, --updater-manifest and --updater-notes need bundle.createUpdaterArtifacts in gouri.conf.json")
		}
		return nil
	}
	if cfg.Plugins == nil || cfg.Plugins.Updater == nil || strings.TrimSpace(cfg.Plugins.Updater.PubKey) == "" {
		return errors.New("bundle.createUpdaterArtifacts is set but plugins.updater.pubkey is empty; generate a key pair with `gouri signer generate` and set the public key")
	}
	if firstEnv(signingKeyEnvs) == "" {
		return errors.New("a public key has been found, but no private key; set TAURI_SIGNING_PRIVATE_KEY (or GOURI_SIGNING_PRIVATE_KEY) to the private key or its path")
	}
	if flags.baseURL != "" {
		u, err := url.Parse(flags.baseURL)
		if err != nil || !u.IsAbs() || u.Host == "" {
			return fmt.Errorf("--updater-base-url %q must be an absolute URL", flags.baseURL)
		}
	}
	if strings.ContainsAny(cfg.Version, "\t\r\n") {
		return fmt.Errorf("the app version %q cannot be signed because it contains a tab or newline", cfg.Version)
	}
	return nil
}

func firstEnv(names []string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

// readKeyValueOrFile returns the file content when value names an existing file (tauri-cli
// accepts both for the private and public key), otherwise value itself.
func readKeyValueOrFile(baseDir, value string) (string, error) {
	value = strings.TrimSpace(value)
	candidate := value
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(baseDir, candidate)
	}
	if len(value) < 4096 {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			data, err := os.ReadFile(candidate)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(string(data)), nil
		}
	}
	return value, nil
}

// loadUpdaterKeys resolves the signing key from the environment and the public key from
// plugins.updater.pubkey.
func loadUpdaterKeys(appDir string, cfg core.Config, stderr io.Writer) (*minisign.SecretKey, error) {
	pubText, err := readKeyValueOrFile(appDir, cfg.Plugins.Updater.PubKey)
	if err != nil {
		return nil, fmt.Errorf("read plugins.updater.pubkey: %w", err)
	}
	pub, err := minisign.ParseTauriPublicKey(pubText)
	if err != nil {
		return nil, fmt.Errorf("plugins.updater.pubkey: %w", err)
	}
	keyText, err := readKeyValueOrFile(appDir, firstEnv(signingKeyEnvs))
	if err != nil {
		return nil, fmt.Errorf("read updater private key: %w", err)
	}
	sk, err := minisign.ParseTauriSecretKey(keyText, firstEnv(signingKeyPasswordEnvs))
	if err != nil {
		return nil, fmt.Errorf("decode updater private key (set TAURI_SIGNING_PRIVATE_KEY_PASSWORD if it has a password): %w", err)
	}
	if sk.KeyNum != pub.KeyNum {
		fmt.Fprintf(stderr, "gouri build: warning: the updater private key (key ID %s) does not match plugins.updater.pubkey (key ID %s); updates signed with it will be rejected at runtime unless you are rotating keys\n", sk.Public().KeyID(), pub.KeyID())
	}
	return sk, nil
}

// signUpdaterFile writes <path>.sig exactly like the Tauri CLI: the minisign signature box,
// base64 encoded, with trusted comment "timestamp:<unix>\tfile:<name>\tversion:<version>".
func signUpdaterFile(sk *minisign.SecretKey, path, version string) (sigPath, encoded string, err error) {
	name := filepath.Base(path)
	if strings.ContainsAny(name, "\t\r\n") {
		return "", "", fmt.Errorf("the file %q cannot be signed because its name contains a tab or newline", name)
	}
	trusted := fmt.Sprintf("timestamp:%d\tfile:%s", time.Now().Unix(), name)
	if version != "" {
		if strings.ContainsAny(version, "\t\r\n") {
			return "", "", fmt.Errorf("the app version %q cannot be signed because it contains a tab or newline", version)
		}
		trusted += "\tversion:" + version
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	sig, err := minisign.Sign(sk, f, trusted, minisign.DefaultUntrustedComment)
	if err != nil {
		return "", "", fmt.Errorf("sign %s: %w", name, err)
	}
	encoded = sig.TauriString()
	sigPath = path + ".sig"
	if err := os.WriteFile(sigPath, []byte(encoded), 0o644); err != nil {
		return "", "", fmt.Errorf("write %s: %w", filepath.Base(sigPath), err)
	}
	return sigPath, encoded, nil
}

// produceUpdaterArtifacts signs artifacts and, with a base URL, writes/merges latest.json.
func produceUpdaterArtifacts(appDir, outDir string, cfg core.Config, flags updaterFlags, goos, goarch string, artifacts []updaterArtifact, stderr io.Writer) (*updaterReport, error) {
	if len(artifacts) == 0 {
		return nil, errors.New("bundle.createUpdaterArtifacts is set but no updater-enabled bundle was built")
	}
	sk, err := loadUpdaterKeys(appDir, cfg, stderr)
	if err != nil {
		return nil, err
	}
	rep := &updaterReport{}
	for _, a := range artifacts {
		sigPath, sig, err := signUpdaterFile(sk, a.Path, cfg.Version)
		if err != nil {
			return nil, err
		}
		rep.Artifacts = append(rep.Artifacts, signedUpdaterArtifact{Path: a.Path, Installer: a.Installer, SigPath: sigPath, signature: sig, unlisted: a.unlisted})
	}
	if flags.baseURL != "" {
		manifestPath := flags.manifestPath
		if manifestPath == "" {
			manifestPath = filepath.Join(outDir, "latest.json")
		}
		if err := writeUpdaterManifest(manifestPath, cfg.Version, flags.notes, flags.baseURL, goos, goarch, rep.Artifacts, time.Now()); err != nil {
			return nil, err
		}
		rep.Manifest = manifestPath
	}
	return rep, nil
}

// updaterManifest is the static update JSON tauri-plugin-updater reads (RemoteRelease with
// a platforms map), in the layout tauri-action publishes as latest.json.
type updaterManifest struct {
	Version   string                             `json:"version"`
	Notes     string                             `json:"notes"`
	PubDate   string                             `json:"pub_date"`
	Platforms map[string]updaterManifestPlatform `json:"platforms"`
}

type updaterManifestPlatform struct {
	Signature string `json:"signature"`
	URL       string `json:"url"`
}

// updaterOS and updaterArch follow tauri-plugin-updater's updater_os / updater_arch.
func updaterOS(goos string) string {
	if goos == "darwin" {
		return "darwin"
	}
	return goos
}

func updaterArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "x86_64", nil
	case "arm64":
		return "aarch64", nil
	case "386":
		return "i686", nil
	case "arm":
		return "armv7", nil
	case "riscv64":
		return "riscv64", nil
	}
	return "", fmt.Errorf("tauri-plugin-updater has no target name for GOARCH %q", goarch)
}

// installerPreference orders the artifact used for the plain "<os>-<arch>" key, which is
// what an app without a known bundle type (or an older updater) looks up. It follows
// tauri-action's defaults: AppImage on Linux, MSI before NSIS on Windows
// (updaterJsonPreferNsis: false).
var installerPreference = map[string]int{"app": 0, "appimage": 1, "msi": 1, "nsis": 2, "deb": 2, "rpm": 3}

// writeUpdaterManifest writes latest.json with "<os>-<arch>-<installer>" entries for every
// artifact and the "<os>-<arch>" fallback, merging into an existing manifest for the same
// version so per-OS builds can contribute their platforms to one file.
func writeUpdaterManifest(path, version, notes, baseURL, goos, goarch string, arts []signedUpdaterArtifact, now time.Time) error {
	arch, err := updaterArch(goarch)
	if err != nil {
		return err
	}
	m := updaterManifest{Version: version, Notes: notes, Platforms: map[string]updaterManifestPlatform{}}
	if data, err := os.ReadFile(path); err == nil {
		var existing updaterManifest
		if err := json.Unmarshal(data, &existing); err != nil {
			return fmt.Errorf("existing %s is not an updater manifest: %w", path, err)
		}
		if strings.TrimPrefix(existing.Version, "v") == strings.TrimPrefix(version, "v") {
			for k, v := range existing.Platforms {
				m.Platforms[k] = v
			}
			if notes == "" {
				m.Notes = existing.Notes
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	m.PubDate = now.UTC().Format(time.RFC3339)
	base := strings.TrimRight(baseURL, "/")
	var sorted []signedUpdaterArtifact
	for _, a := range arts {
		if !a.unlisted {
			sorted = append(sorted, a)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return installerPreference[sorted[i].Installer] < installerPreference[sorted[j].Installer]
	})
	target := updaterOS(goos) + "-" + arch
	for i, a := range sorted {
		entry := updaterManifestPlatform{Signature: a.signature, URL: base + "/" + url.PathEscape(filepath.Base(a.Path))}
		m.Platforms[target+"-"+a.Installer] = entry
		if i == 0 {
			m.Platforms[target] = entry
		}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// createTarGz archives srcDir as <dst>, with srcDir's base name as the top-level entry and
// symlinks stored as links (tauri-bundler's create_tar with follow_symlinks(false)).
func createTarGz(srcDir, dst string) error {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	root := filepath.Dir(srcDir)
	walkErr := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			hdr.Name += "/"
		}
		hdr.Uname, hdr.Gname = "", ""
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			_, err = io.Copy(tw, f)
			f.Close()
			return err
		}
		return nil
	})
	for _, closeErr := range []error{walkErr, tw.Close(), gz.Close(), out.Close()} {
		if closeErr != nil {
			os.Remove(dst)
			return fmt.Errorf("create %s: %w", filepath.Base(dst), closeErr)
		}
	}
	return nil
}

func printUpdaterReport(w io.Writer, rep *updaterReport) {
	if rep == nil {
		return
	}
	for _, a := range rep.Artifacts {
		fmt.Fprintf(w, "  Updater: %s (%s)\n", a.Path, a.Installer)
		fmt.Fprintf(w, "           %s\n", a.SigPath)
	}
	if rep.Manifest != "" {
		fmt.Fprintf(w, "  Manifest: %s\n", rep.Manifest)
	} else {
		fmt.Fprintf(w, "  Manifest: not written (pass --updater-base-url <url> to write latest.json)\n")
	}
}
