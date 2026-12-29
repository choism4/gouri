package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// Match tauri-cli's custom_sign_settings and tauri-bundler's windows/sign.rs.
// Commands are executed as argument vectors, without a shell.
type windowsSigner struct {
	dir, tool string
	args      []string
	custom    bool
}

func windowsSignTool() (string, error) {
	if path := os.Getenv("TAURI_WINDOWS_SIGNTOOL_PATH"); path != "" {
		return path, nil
	}
	if tool := windowsSDKSignTool(); tool != "" {
		return tool, nil
	}
	return "", errors.New("Windows SDK signtool.exe not found, set TAURI_WINDOWS_SIGNTOOL_PATH")
}

func newWindowsSigner(dir string, cfg core.Config, noSign bool) (*windowsSigner, error) {
	w := cfg.Bundle.Windows
	if noSign || w == nil {
		return nil, nil
	}
	custom, err := tauriutils.UnmarshalSignCommandJSON(w.SignCommand)
	if err != nil {
		return nil, fmt.Errorf("bundle.windows.signCommand: %w", err)
	}
	if custom != nil {
		if w.SignCommandDir != "" {
			if filepath.IsAbs(w.SignCommandDir) {
				dir = w.SignCommandDir
			} else {
				dir = filepath.Join(dir, filepath.FromSlash(w.SignCommandDir))
			}
		}
		return customWindowsSigner(dir, *custom)
	}
	if w.CertificateThumbprint == nil || runtime.GOOS != "windows" {
		return nil, nil
	}
	tool, err := windowsSignTool()
	if err != nil {
		return nil, err
	}
	return &windowsSigner{dir: dir, tool: tool, args: windowsSignArgs(cfg.ProductName, w)}, nil
}

func windowsSignArgs(product string, w *core.WindowsBundleConfig) []string {
	digest := "sha256"
	if w.DigestAlgorithm != nil {
		digest = *w.DigestAlgorithm
	}
	args := []string{"sign", "/fd", digest, "/sha1", *w.CertificateThumbprint, "/d", product}
	if url := w.TimestampURL; url != nil {
		if w.TSP {
			args = append(args, "/tr", *url, "/td", digest)
		} else {
			args = append(args, "/t", *url)
		}
	}
	return args
}

func customWindowsSigner(dir string, c tauriutils.CustomSignCommandConfig) (*windowsSigner, error) {
	s := &windowsSigner{dir: dir, tool: c.Cmd, args: slices.Clone(c.Args), custom: true}
	if !c.IsObject {
		parts := strings.Split(c.Command, " ")
		s.tool, s.args = parts[0], parts[1:]
	}
	if s.tool == "" {
		return nil, errors.New("bundle.windows.signCommand: missing command")
	}
	for i, arg := range s.args {
		if arg == "" || arg == "%1" || filepath.IsAbs(arg) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, arg)); err == nil {
			s.args[i] = dir + string(filepath.Separator) + arg
		}
	}
	return s, nil
}

func (s *windowsSigner) arguments(file string) []string {
	args := slices.Clone(s.args)
	if !s.custom {
		return append(args, file)
	}
	for i, arg := range args {
		if arg == "%1" {
			args[i] = file
		}
	}
	return args
}

func (s *windowsSigner) sign(file string) error {
	cmd := exec.Command(s.tool, s.arguments(file)...)
	cmd.Dir = s.dir
	// A custom signer may print private inputs. Report the affected artifact
	// and exit status only.
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sign %s: %w", filepath.Base(file), err)
	}
	return nil
}

func signableWindowsResource(file string) bool {
	ext := filepath.Ext(file)
	return ext == ".dll" || ext == ".exe"
}

func windowsAlreadySigned(file string) (bool, error) {
	if runtime.GOOS != "windows" {
		return false, nil
	}
	tool, err := windowsSignTool()
	if err != nil {
		return false, err
	}
	err = exec.Command(tool, "verify", "/pa", file).Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	return err == nil, err
}

// Sign copies of the app-owned files only. Source sidecars and pre-signed
// dependencies must remain intact when preparing more than one installer.
func (s *windowsSigner) stage(app *builtApp, dir string) error {
	app.signer = s
	app.signed = make(map[string]string)
	for _, kind := range []string{claimKindSidecar, claimKindLibrary, claimKindResource} {
		if kind == claimKindSidecar && os.Getenv("TAURI_SKIP_SIDECAR_SIGNATURE_CHECK") == "true" {
			continue
		}
		entries, err := app.filesOfKind(kind)
		if err != nil {
			return err
		}
		for _, f := range entries {
			if kind != claimKindSidecar && !signableWindowsResource(f.src) {
				continue
			}
			signed, err := windowsAlreadySigned(f.src)
			if err != nil {
				return err
			}
			if signed {
				continue
			}
			dst := filepath.Join(dir, "payload", filepath.FromSlash(f.rel))
			if err := copyRegularFile(f.src, dst); err != nil {
				return err
			}
			if err := s.sign(dst); err != nil {
				return err
			}
			app.signed[f.src] = dst
		}
	}
	return nil
}

// Signing must follow the installer-specific binary patch and precede any
// updater signature or archive.
func (s *windowsSigner) signMain(app *builtApp, dir, target string) error {
	src := app.marked
	if src == "" {
		src = filepath.Join(app.dir, app.binaryName)
	}
	dst := filepath.Join(dir, target, app.binaryName)
	if err := copyRegularFile(src, dst); err != nil {
		return err
	}
	if err := s.sign(dst); err != nil {
		return err
	}
	app.marked = dst
	return nil
}

func signToolInSDK(bin, arch string) string {
	entries, _ := os.ReadDir(bin)
	for i := len(entries) - 1; i >= -1; i-- {
		root := bin
		if i >= 0 {
			if !entries[i].IsDir() {
				continue
			}
			root = filepath.Join(root, entries[i].Name())
		}
		path := filepath.Join(root, arch, "signtool.exe")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// makensis supplies the temporary uninstaller in place of %1. The template
// applies NSIS escaping to the quoted command as it does for other strings.
func (s *windowsSigner) uninstallerCommand() string {
	// NSIS runs the uninstaller finalizer from its own working directory.
	tool := s.tool
	if !filepath.IsAbs(tool) && strings.ContainsRune(filepath.ToSlash(tool), '/') {
		tool = filepath.Join(s.dir, tool)
	}
	args := append([]string{tool}, s.arguments("%1")...)
	for i, arg := range args {
		if runtime.GOOS != "windows" {
			arg = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", "\\$", "\x60", "\\\x60").Replace(arg)
		} else {
			// Backslashes are literal except before a quote or the closing quote.
			var out strings.Builder
			slashes := 0
			for _, r := range arg {
				if r == '\\' {
					slashes++
					continue
				}
				if r == '"' {
					slashes = slashes*2 + 1
				}
				out.WriteString(strings.Repeat(`\`, slashes))
				slashes = 0
				out.WriteRune(r)
			}
			out.WriteString(strings.Repeat(`\`, 2*slashes))
			arg = out.String()
		}
		args[i] = `"` + arg + `"`
	}
	return strings.Join(args, " ")
}
