package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Windows installer toolchains pinned to match tauri-bundler 2.11.1
// (crates/tauri-bundler/src/bundle/windows/{nsis/mod.rs,msi/mod.rs,util.rs}
// and src/utils/http_utils.rs).
//
// Where upstream pins SHA-1 (NSIS archive and NSIS.exe), we pin SHA-256 of
// the same bytes as well and verify both before unpacking or executing.
const (
	nsisCacheDirName  = "NSIS-3.13"
	nsisArchivePrefix = "nsis-3.13"
	nsisDownloadURL   = "https://github.com/tauri-apps/binary-releases/releases/download/nsis-3.13/nsis-3.13.zip"
	nsisArchiveSHA1   = "db14f8af2ea346b786c6ae19343f61aaf5e09b8e"
	nsisArchiveSHA256 = "ba63dffc4410ee89193e1cb5a41989991bd77c61068da17e3156d136b7b0b3d8"
	nsisExeSHA1       = "6d45d4e8ccf18fe1fdac9164058f356102a2ecf2"
	nsisExeSHA256     = "78e17de55fa013be7620487e85b6676c204c6c51d7ebabb74ee8a9cfce6252a0"

	wixCacheDirName  = "WixTools-3.14.1"
	wixDownloadURL   = "https://github.com/wixtoolset/wix3/releases/download/wix3141rtm/wix314-binaries.zip"
	wixArchiveSHA256 = "6ac824e1642d6f7277d0ed7ea09411a508f6116ba6fae0aa5f2c7daa2ff43d31"

	windowsToolDownloadTimeout = 5 * time.Minute
	nsisMaxArchiveBytes        = 16 << 20
	nsisMaxExtractBytes        = 64 << 20
	wixMaxArchiveBytes         = 96 << 20
	wixMaxExtractBytes         = 256 << 20
)

// wixRequiredFiles matches WIX_REQUIRED_FILES in tauri-bundler 2.11.1 msi/mod.rs.
var wixRequiredFiles = []string{
	"candle.exe",
	"candle.exe.config",
	"darice.cub",
	"light.exe",
	"light.exe.config",
	"wconsole.dll",
	"winterop.dll",
	"wix.dll",
	"WixUIExtension.dll",
	"WixUtilExtension.dll",
}

var githubReleaseDownloadPattern = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/releases/download/([^/]+)/(.*)$`)

// windowsToolSpec describes a pinned, downloadable Windows installer toolchain.
type windowsToolSpec struct {
	name            string
	cacheDir        string
	url             string
	sha1            string
	sha256          string
	stripPrefix     string
	maxArchiveBytes int64
	maxExtractBytes int64
	installHint     string
	verifyDir       func(dir string) error
}

func nsisToolSpec() windowsToolSpec {
	return windowsToolSpec{
		name:            "NSIS 3.13",
		cacheDir:        nsisCacheDirName,
		url:             nsisDownloadURL,
		sha1:            nsisArchiveSHA1,
		sha256:          nsisArchiveSHA256,
		stripPrefix:     nsisArchivePrefix,
		maxArchiveBytes: nsisMaxArchiveBytes,
		maxExtractBytes: nsisMaxExtractBytes,
		installHint:     "install NSIS 3 and place makensis on PATH or in Program Files\\NSIS (or set NSIS_PATH), or pass --no-bundle to build only the .exe",
		verifyDir:       verifyNSISDir,
	}
}

func wixToolSpec() windowsToolSpec {
	return windowsToolSpec{
		name:            "WiX Toolset v3.14.1",
		cacheDir:        wixCacheDirName,
		url:             wixDownloadURL,
		sha256:          wixArchiveSHA256,
		maxArchiveBytes: wixMaxArchiveBytes,
		maxExtractBytes: wixMaxExtractBytes,
		installHint:     "install WiX Toolset v3 (candle and light) and place it on PATH or under %WIX%, or pass --no-bundle to build only the .exe",
		verifyDir:       verifyWixDir,
	}
}

func sha1Hex(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}

func verifyNSISDir(dir string) error {
	exePath := filepath.Join(dir, "NSIS.exe")
	data, err := os.ReadFile(exePath)
	if err != nil {
		return fmt.Errorf("missing NSIS.exe: %w", err)
	}
	if got := sha1Hex(data); got != nsisExeSHA1 {
		return fmt.Errorf("NSIS.exe SHA-1 %s, want %s", got, nsisExeSHA1)
	}
	if got := sha256Hex(data); got != nsisExeSHA256 {
		return fmt.Errorf("NSIS.exe SHA-256 %s, want %s", got, nsisExeSHA256)
	}
	if _, err := os.Stat(filepath.Join(dir, "makensis.exe")); err != nil {
		return fmt.Errorf("missing makensis.exe: %w", err)
	}
	return nil
}

func verifyWixDir(dir string) error {
	for _, rel := range wixRequiredFiles {
		info, err := os.Stat(filepath.Join(dir, rel))
		if err != nil || info.IsDir() {
			return fmt.Errorf("missing required WiX file %s", rel)
		}
	}
	return nil
}

// resolveGithubMirrorURL applies TAURI_BUNDLER_TOOLS_GITHUB_MIRROR_TEMPLATE or
// TAURI_BUNDLER_TOOLS_GITHUB_MIRROR the same way tauri-bundler 2.11.1
// utils/http_utils.rs does, requiring an https:// URL on the result.
func resolveGithubMirrorURL(rawURL string) (string, error) {
	finalURL := rawURL
	if strings.HasPrefix(rawURL, "https://github.com/") {
		if tmpl := strings.TrimSpace(os.Getenv("TAURI_BUNDLER_TOOLS_GITHUB_MIRROR_TEMPLATE")); tmpl != "" {
			if caps := githubReleaseDownloadPattern.FindStringSubmatch(rawURL); caps != nil {
				r := strings.NewReplacer(
					"<owner>", caps[1],
					"<repo>", caps[2],
					"<version>", caps[3],
					"<asset>", caps[4],
				)
				finalURL = r.Replace(tmpl)
			}
		} else if base := strings.TrimSpace(os.Getenv("TAURI_BUNDLER_TOOLS_GITHUB_MIRROR")); base != "" {
			parsed, err := url.Parse(base)
			if err != nil || parsed.Host == "" {
				return "", fmt.Errorf("invalid TAURI_BUNDLER_TOOLS_GITHUB_MIRROR %q", base)
			}
			parsed.Path = rawURL
			finalURL = parsed.String()
		}
	}
	parsed, err := url.Parse(finalURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", fmt.Errorf("refusing non-HTTPS tool download URL %q", finalURL)
	}
	return finalURL, nil
}

func newSecureToolHTTPClient(base *http.Client) *http.Client {
	c := http.Client{Timeout: windowsToolDownloadTimeout}
	if base != nil {
		c.Transport = base.Transport
		if base.Timeout > 0 {
			c.Timeout = base.Timeout
		}
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if req.URL.Scheme != "https" {
			return fmt.Errorf("refusing redirect to non-HTTPS URL %q", req.URL.String())
		}
		return nil
	}
	return &c
}

func downloadVerifiedArchive(rawURL, wantSHA1, wantSHA256 string, maxBytes int64, client *http.Client) ([]byte, error) {
	finalURL, err := resolveGithubMirrorURL(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), windowsToolDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, finalURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gouri-bundler")

	hc := newSecureToolHTTPClient(client)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %s", finalURL, resp.Status)
	}
	if resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("GET %s: Content-Length %d exceeds limit %d", finalURL, resp.ContentLength, maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("GET %s: response exceeds limit %d bytes", finalURL, maxBytes)
	}
	if resp.ContentLength >= 0 && int64(len(data)) != resp.ContentLength {
		return nil, fmt.Errorf("GET %s: truncated download (%d of %d bytes)", finalURL, len(data), resp.ContentLength)
	}
	if wantSHA1 != "" {
		if got := sha1Hex(data); !strings.EqualFold(got, wantSHA1) {
			return nil, fmt.Errorf("SHA-1 mismatch for %s: got %s, want %s", finalURL, got, wantSHA1)
		}
	}
	if wantSHA256 != "" {
		if got := sha256Hex(data); !strings.EqualFold(got, wantSHA256) {
			return nil, fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", finalURL, got, wantSHA256)
		}
	}
	return data, nil
}

// extractZipSafely unpacks zip bytes into dst, rejecting symlinks, special file
// types, absolute paths, Windows drive letters, path traversal, and archives
// exceeding maxTotalBytes.
func extractZipSafely(data []byte, dst, stripPrefix string, maxTotalBytes int64) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("invalid zip archive: %w", err)
	}
	absDst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDst, 0o755); err != nil {
		return err
	}
	var total int64
	for _, f := range zr.File {
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink entry in archive: %q", f.Name)
		}
		if mode&os.ModeType != 0 && !f.FileInfo().IsDir() {
			return fmt.Errorf("refusing non-regular entry in archive: %q", f.Name)
		}
		rawName := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(rawName, "/") || strings.Contains(rawName, ":") {
			return fmt.Errorf("refusing unsafe archive path: %q", f.Name)
		}
		clean := path.Clean(rawName)
		if clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("refusing path traversal in archive: %q", f.Name)
		}
		if clean == "." {
			continue
		}
		rel := clean
		if stripPrefix != "" {
			if clean == stripPrefix {
				continue
			}
			if !strings.HasPrefix(clean, stripPrefix+"/") {
				return fmt.Errorf("unexpected archive root entry %q (expected under %q)", f.Name, stripPrefix)
			}
			rel = strings.TrimPrefix(clean, stripPrefix+"/")
			if rel == "" || rel == "." {
				continue
			}
		}
		target := filepath.Join(absDst, filepath.FromSlash(rel))
		relCheck, err := filepath.Rel(absDst, target)
		if err != nil || !filepath.IsLocal(relCheck) {
			return fmt.Errorf("refusing archive entry escaping target dir: %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		remaining := maxTotalBytes - total
		if remaining < 0 {
			rc.Close()
			return fmt.Errorf("extracted archive exceeds %d bytes", maxTotalBytes)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += n
		if total > maxTotalBytes {
			return fmt.Errorf("extracted archive exceeds %d bytes", maxTotalBytes)
		}
	}
	return nil
}

const (
	windowsToolRenameMaxWait   = 3 * time.Second
	windowsToolRenamePause     = 100 * time.Millisecond
	winErrAccessDenied         = syscall.Errno(5)
	winErrSharingViolation     = syscall.Errno(32)
)

func isTransientRenameErr(err error) bool {
	if runtime.GOOS == "windows" {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			return errno == winErrAccessDenied || errno == winErrSharingViolation
		}
	}
	return false
}

// renameToolDir moves tmpDir to destDir, retrying transient Windows access-denied
// or sharing-violation errors (for example, antivirus scanning freshly written
// executables) for up to windowsToolRenameMaxWait. It never removes destDir if
// verifyDest reports that another concurrent build already published a valid copy.
func renameToolDir(
	tmpDir, destDir string,
	renameFn func(oldpath, newpath string) error,
	transientFn func(error) bool,
	sleepFn func(time.Duration),
	verifyDest func(string) error,
) error {
	deadline := time.Now().Add(windowsToolRenameMaxWait)
	for {
		err := renameFn(tmpDir, destDir)
		if err == nil || verifyDest(destDir) == nil {
			return nil
		}
		if transientFn(err) && time.Now().Before(deadline) {
			sleepFn(windowsToolRenamePause)
			continue
		}
		// Another build may have finished while we waited; re-check right before RemoveAll.
		if verifyDest(destDir) == nil {
			return nil
		}
		if _, statErr := os.Stat(destDir); statErr == nil && verifyDest(destDir) != nil {
			_ = os.RemoveAll(destDir)
		}
		retryErr := renameFn(tmpDir, destDir)
		if retryErr == nil || verifyDest(destDir) == nil {
			return nil
		}
		return retryErr
	}
}

// ensureWindowsTool returns a verified cache directory for spec under toolsDir,
// downloading and atomically unpacking it if missing or invalid.
func ensureWindowsTool(toolsDir string, spec windowsToolSpec, client *http.Client, stderr io.Writer) (string, error) {
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		return "", fmt.Errorf("create tools dir %s: %w", toolsDir, err)
	}
	destDir := filepath.Join(toolsDir, spec.cacheDir)
	if err := spec.verifyDir(destDir); err == nil {
		return destDir, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		// Re-check immediately before removing in case another build finished first.
		if spec.verifyDir(destDir) == nil {
			return destDir, nil
		}
		if _, statErr := os.Stat(destDir); statErr == nil && spec.verifyDir(destDir) != nil {
			_ = os.RemoveAll(destDir)
		}
	}

	if stderr != nil {
		fmt.Fprintf(stderr, "gouri: downloading %s into %s\n", spec.name, destDir)
	}
	data, err := downloadVerifiedArchive(spec.url, spec.sha1, spec.sha256, spec.maxArchiveBytes, client)
	if err != nil {
		return "", fmt.Errorf("download %s: %w (to work offline, %s)", spec.name, err, spec.installHint)
	}

	tmpDir, err := os.MkdirTemp(toolsDir, "."+spec.cacheDir+".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	if err := extractZipSafely(data, tmpDir, spec.stripPrefix, spec.maxExtractBytes); err != nil {
		return "", fmt.Errorf("extract %s: %w", spec.name, err)
	}
	if err := spec.verifyDir(tmpDir); err != nil {
		return "", fmt.Errorf("verify extracted %s: %w", spec.name, err)
	}
	if err := renameToolDir(tmpDir, destDir, os.Rename, isTransientRenameErr, time.Sleep, spec.verifyDir); err != nil {
		return "", fmt.Errorf("publish %s into %s: %w", spec.name, destDir, err)
	}
	return destDir, nil
}

// resolveOrDownloadNSIS prefers an installed makensis (NSIS_PATH first, then
// PATH and Program Files\NSIS, matching tauri-bundler 2.11.1) and falls back
// to downloading the pinned NSIS 3.13 archive on Windows.
func resolveOrDownloadNSIS(toolsDir string, stderr io.Writer) (string, error) {
	if custom := strings.TrimSpace(os.Getenv("NSIS_PATH")); custom != "" {
		for _, name := range []string{"makensis.exe", "makensis"} {
			p := filepath.Join(custom, name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p, nil
			}
		}
	}
	if makensis, err := findWindowsTool("makensis",
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "NSIS"),
		filepath.Join(os.Getenv("ProgramFiles"), "NSIS")); err == nil {
		return makensis, nil
	}
	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("building the NSIS installer needs %s", nsisToolSpec().installHint)
	}
	dir, err := ensureWindowsTool(toolsDir, nsisToolSpec(), nil, stderr)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "makensis.exe"), nil
}

// resolveOrDownloadWix prefers an installed WiX Toolset v3 (PATH, %WIX%, or
// Program Files) and falls back to downloading tauri-bundler's pinned
// WiX 3.14.1 archive on Windows.
func resolveOrDownloadWix(toolsDir string, stderr io.Writer) (candle, light string, err error) {
	if candle, light, err = findWix(); err == nil {
		return candle, light, nil
	}
	if runtime.GOOS != "windows" {
		return "", "", fmt.Errorf("building the MSI installer needs %s", wixToolSpec().installHint)
	}
	dir, err := ensureWindowsTool(toolsDir, wixToolSpec(), nil, stderr)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(dir, "candle.exe"), filepath.Join(dir, "light.exe"), nil
}
