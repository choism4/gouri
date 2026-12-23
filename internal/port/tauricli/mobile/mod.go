// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/mod.rs.
//
// Not translated in slice C1 (belong to dev/build slices C4-C7):
//   - DevChild (subprocess handle for dev)
//   - local_ip_address, use_network_address_for_dev_url (interactive network selection)
//   - env() (cargo_mobile2::env::Env host SDK discovery)
//   - RejectOrigin, OptionsHandle, write_options, fetch_options, read_options
//     (WebSocket JSON-RPC options server/client for IDE build scripts)
//
// Note on build tags: upstream gates Target::Ios with #[cfg(target_os = "macos")].
// Go keeps TargetIos available on all platforms so headless tests on macOS,
// Windows, and Linux can exercise iOS identifier, metadata, and ensure_init logic.

package mobile

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
)

const minDeviceMatchScore = 0

// Target mirrors crate::mobile::Target.
type Target int

const (
	TargetAndroid Target = iota
	TargetIos
)

func (t Target) IdeName() string {
	switch t {
	case TargetAndroid:
		return "Android Studio"
	case TargetIos:
		return "Xcode"
	default:
		return ""
	}
}

func (t Target) CommandName() string {
	switch t {
	case TargetAndroid:
		return "android"
	case TargetIos:
		return "ios"
	default:
		return ""
	}
}

func (t Target) IdeBuildScriptName() string {
	switch t {
	case TargetAndroid:
		return "android-studio-script"
	case TargetIos:
		return "xcode-script"
	default:
		return ""
	}
}

// PlatformTarget mirrors Target::platform_target (tauri_utils::platform::Target).
func (t Target) PlatformTarget() string {
	switch t {
	case TargetAndroid:
		return "android"
	case TargetIos:
		return "ios"
	default:
		return ""
	}
}

// TargetDevice mirrors crate::mobile::TargetDevice.
type TargetDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// DevHost mirrors crate::mobile::DevHost(Option<Option<IpAddr>>).
// Invariant: HasOuter==false means <none>; HasOuter==true && IP==nil means
// <public network address>; HasOuter==true && IP!=nil means a specific IP.
type DevHost struct {
	HasOuter bool
	IP       net.IP
}

// ParseDevHost mirrors DevHost::from_str.
func ParseDevHost(s string) (DevHost, error) {
	if s == "" || s == "<public network address>" {
		return DevHost{HasOuter: true, IP: nil}, nil
	}
	if s == "<none>" {
		return DevHost{HasOuter: false}, nil
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return DevHost{}, &net.ParseError{Type: "IP address", Text: s}
	}
	return DevHost{HasOuter: true, IP: ip}, nil
}

func (h DevHost) String() string {
	if !h.HasOuter {
		return "<none>"
	}
	if h.IP == nil {
		return "<public network address>"
	}
	return h.IP.String()
}

// DefaultDevHost mirrors DevHost::default.
func DefaultDevHost() DevHost {
	return DefaultDevHostForOS(runtime.GOOS)
}

// DefaultDevHostForOS allows testing both Windows and Unix defaults.
func DefaultDevHostForOS(goos string) DevHost {
	if goos == "windows" {
		return DevHost{HasOuter: true, IP: nil}
	}
	return DevHost{HasOuter: false}
}

// CliOptions mirrors crate::mobile::CliOptions.
type CliOptions struct {
	Dev          bool              `json:"dev"`
	Features     []string          `json:"features"`
	Args         []string          `json:"args"`
	NoiseLevel   cm.NoiseLevel     `json:"noise_level"`
	Vars         map[string]string `json:"vars"`
	Config       []json.RawMessage `json:"config"`
	TargetDevice *TargetDevice     `json:"target_device"`
}

func isSpecialScheme(scheme string) bool {
	switch strings.ToLower(scheme) {
	case "http", "https", "ws", "wss", "ftp", "file":
		return true
	default:
		return false
	}
}

// normalizeFullwidthASCII folds U+FF01..U+FF5E and fullwidth stop U+3002 to ASCII,
// covering the IDNA ASCII-mapping cases used by WHATWG URL host parsing.
func normalizeFullwidthASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		case r == 0x3002 || r == 0xFF0E || r == 0xFF61:
			b.WriteByte('.')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// parseWHATWGIPv4Number parses a single WHATWG IPv4 component (decimal, 0x hex, 0 octal).
func parseWHATWGIPv4Number(input string) (uint64, bool) {
	if input == "" {
		return 0, false
	}
	base := 10
	s := input
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		base = 16
		s = s[2:]
		if s == "" {
			return 0, true
		}
	} else if len(s) >= 2 && s[0] == '0' {
		base = 8
		s = s[1:]
	}
	v, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// parseWHATWGIPv4 implements the WHATWG URL IPv4 parser for special schemes.
func parseWHATWGIPv4(host string) (net.IP, bool) {
	if host == "" {
		return nil, false
	}
	parts := strings.Split(host, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return nil, false
		}
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return nil, false
	}
	nums := make([]uint64, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			return nil, false
		}
		n, ok := parseWHATWGIPv4Number(p)
		if !ok {
			return nil, false
		}
		nums = append(nums, n)
	}
	for i := 0; i < len(nums)-1; i++ {
		if nums[i] > 255 {
			return nil, false
		}
	}
	last := nums[len(nums)-1]
	maxLast := uint64(1) << (8 * (5 - len(nums)))
	if last >= maxLast {
		return nil, false
	}
	ipv4 := last
	for i := 0; i < len(nums)-1; i++ {
		ipv4 += nums[i] << (8 * (3 - i))
	}
	return net.IPv4(byte(ipv4>>24), byte(ipv4>>16), byte(ipv4>>8), byte(ipv4)).To4(), true
}

// IsLocalhostURL mirrors is_localhost_url in src/mobile/mod.rs.
// Matches Rust url::Url (WHATWG URL) semantics:
//   - Only special schemes (http, https, ws, wss, ftp, file) parse IPv4/IPv6 hosts
//     and percent-decode/IDNA-fold domain names.
//   - Domain comparison is case-insensitive.
//   - IPv4-mapped IPv6 addresses (::ffff:127.0.0.1, ::ffff:0.0.0.0) are NOT equal
//     to Ipv6Addr::LOCALHOST / UNSPECIFIED in Rust.
func IsLocalhostURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := u.Hostname()
	if host == "" {
		return false
	}
	if !isSpecialScheme(u.Scheme) {
		// Non-special schemes (e.g. tauri://127.0.0.1) keep IPv4 as Host::Domain,
		// not Host::Ipv4, but still parse bracketed IPv6 literals as Host::Ipv6.
		if strings.Contains(host, ":") {
			return isExactIPv6Localhost(host)
		}
		return host == "localhost"
	}
	if decoded, err := url.PathUnescape(host); err == nil {
		host = decoded
	}
	host = strings.ToLower(normalizeFullwidthASCII(host))
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		if strings.Contains(host, ":") {
			return isExactIPv6Localhost(host)
		}
		v4 := ip.To4()
		return v4 != nil && (v4.Equal(net.IPv4(127, 0, 0, 1)) || v4.Equal(net.IPv4zero))
	}
	if v4, ok := parseWHATWGIPv4(host); ok {
		return v4.Equal(net.IPv4(127, 0, 0, 1)) || v4.Equal(net.IPv4zero)
	}
	return false
}

// isExactIPv6Localhost checks for ::1 and :: without matching IPv4-mapped
// addresses such as ::ffff:127.0.0.1 or ::ffff:0.0.0.0.
func isExactIPv6Localhost(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	raw := ip.To16()
	if raw == nil {
		return false
	}
	for i := 0; i < 15; i++ {
		if raw[i] != 0 {
			return false
		}
	}
	return raw[15] == 0 || raw[15] == 1
}

// EnvVars mirrors env_vars in src/mobile/mod.rs.
func EnvVars(environ []string) map[string]string {
	vars := map[string]string{
		"RUST_LOG_STYLE": "always",
	}
	for _, entry := range environ {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if (strings.HasPrefix(k, "TAURI") &&
			k != "TAURI_SIGNING_PRIVATE_KEY" &&
			k != "TAURI_SIGNING_PRIVATE_KEY_PASSWORD") ||
			strings.HasPrefix(k, "WRY") ||
			strings.HasPrefix(k, "CARGO_") ||
			strings.HasPrefix(k, "RUST_") ||
			k == "TMPDIR" ||
			k == "PATH" {
			vars[k] = v
		}
	}
	return vars
}

// secretEnvVarFragments mirrors SECRET_ENV_VAR_FRAGMENTS.
var secretEnvVarFragments = []string{
	"TOKEN",
	"PASSWORD",
	"PASSWD",
	"PASSPHRASE",
	"SECRET",
	"CREDENTIAL",
	"API_KEY",
	"ACCESS_KEY",
	"PRIVATE_KEY",
	"SIGNING_KEY",
	"RPM_KEY",
}

// IsCargoRegistryAuthVar mirrors is_cargo_registry_auth_var.
func IsCargoRegistryAuthVar(name string) bool {
	isRegistryToken := name == "CARGO_REGISTRY_TOKEN" ||
		(strings.HasPrefix(name, "CARGO_REGISTRIES_") && strings.HasSuffix(name, "_TOKEN"))
	isCredentialSetting := strings.HasPrefix(name, "CARGO_") &&
		(strings.HasSuffix(name, "_CREDENTIAL_PROVIDER") ||
			name == "CARGO_REGISTRY_GLOBAL_CREDENTIAL_PROVIDERS" ||
			strings.HasPrefix(name, "CARGO_CREDENTIAL_ALIAS_") ||
			strings.HasSuffix(name, "_SECRET_KEY_SUBJECT"))
	return isRegistryToken || isCredentialSetting
}

// IsSecretEnvVar mirrors is_secret_env_var.
func IsSecretEnvVar(name string) bool {
	upper := strings.ToUpper(name)
	if IsCargoRegistryAuthVar(upper) {
		return false
	}
	for _, fragment := range secretEnvVarFragments {
		if strings.Contains(upper, fragment) {
			return true
		}
	}
	return false
}

// InvalidTokenErrorCode mirrors INVALID_TOKEN_ERROR_CODE.
const InvalidTokenErrorCode = -32001

// OptionsServerInfo mirrors OptionsServerInfo.
type OptionsServerInfo struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

// OptionsServerFile mirrors options_server_file.
func OptionsServerFile(target Target, tauriDir string) string {
	projectDir := "android"
	if target == TargetIos {
		projectDir = "apple"
	}
	return filepath.Join(tauriDir, "gen", projectDir, ".tauri", "cli-options-server.json")
}

// WriteOptionsServerFile mirrors write_options_server_file.
// Never writes through an existing file or symlink at path.
func WriteOptionsServerFile(path, contents string) error {
	dir := filepath.Dir(path)
	if dir == "" {
		return errors.New("options server file has no parent directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}
	gitignore := filepath.Join(dir, ".gitignore")
	if _, err := os.Lstat(gitignore); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(gitignore, []byte("*\n"), 0o644); err != nil {
			return fmt.Errorf("failed to write .gitignore %s: %w", gitignore, err)
		}
	}

	// Never write through a stale file or symlink left at this path.
	if _, err := os.Lstat(path); err == nil {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("failed to remove stale options server file %s: %w", path, err)
		}
	}

	mode := os.FileMode(0o600)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("failed to write options server file %s: %w", path, err)
	}
	_, writeErr := f.WriteString(contents)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("failed to write options server file %s: %w", path, writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("failed to write options server file %s: %w", path, closeErr)
	}
	return nil
}

// TokenMatches mirrors token_matches (constant-time compare for equal-length tokens).
func TokenMatches(expected, provided string) bool {
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

// TauriConfig holds the fields of crate::helpers::config::Config read by get_app.
type TauriConfig struct {
	Identifier  string
	ProductName *string
}

// AppSettings holds the subset of crate::interface::AppSettings read by get_app.
type AppSettings interface {
	AppName() (string, bool)
	LibName() (string, bool)
	OutDir(debug bool, target string, tauriDir string) (string, error)
}

// ErrEmptyIdentifier is returned when identifier is empty (upstream calls exit(1)).
var ErrEmptyIdentifier = errors.New("Bundle identifier set in `tauri.conf.json > identifier` cannot be empty")

// GetApp mirrors crate::mobile::get_app.
// Diverges from upstream only per port rule: returns an error instead of calling
// exit(1) on empty identifier or panicking on App::from_raw / out_dir failures.
func GetApp(target Target, config TauriConfig, settings AppSettings, tauriDir string) (*app.App, error) {
	var identifier string
	switch target {
	case TargetAndroid:
		identifier = strings.ReplaceAll(config.Identifier, "-", "_")
	case TargetIos:
		identifier = strings.ReplaceAll(config.Identifier, "_", "-")
	default:
		return nil, fmt.Errorf("unsupported mobile target %d", target)
	}

	if identifier == "" {
		slog.Error("tauri-cli: Bundle identifier set in `tauri.conf.json > identifier` cannot be empty")
		return nil, ErrEmptyIdentifier
	}

	appName := "app"
	if settings != nil {
		if n, ok := settings.AppName(); ok {
			appName = n
		}
	}
	libName := heck.ToSnekCase(appName)
	if settings != nil {
		if n, ok := settings.LibName(); ok {
			libName = n
		}
	}

	if config.ProductName == nil {
		slog.Warn("tauri-cli: `productName` is not set in the Tauri configuration", "appName", appName)
	}

	raw := app.Raw{
		Name:         appName,
		LibName:      &libName,
		StylizedName: config.ProductName,
		Identifier:   identifier,
	}

	a, err := app.FromRaw(tauriDir, raw)
	if err != nil {
		return nil, err
	}
	if settings != nil {
		a = a.WithTargetDirResolver(func(triple string, profile cm.Profile) string {
			out, err := settings.OutDir(profile.Debug(), triple, tauriDir)
			if err != nil {
				slog.Error("tauri-cli: failed to resolve target directory", "error", err)
				return ""
			}
			return out
		})
	}
	return a, nil
}

// ConfirmFunc prompts the user for confirmation. Used by EnsureInit instead of
// calling dialoguer directly so tests can run non-interactively on any OS.
type ConfirmFunc func(prompt string, defaultYes bool) bool

// EnsureInit mirrors crate::mobile::ensure_init.
func EnsureInit(
	identifier string,
	a *app.App,
	projectDir string,
	target Target,
	noninteractive bool,
	confirm ConfirmFunc,
) error {
	if _, err := os.Stat(projectDir); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf(
			"%s project directory %s doesn't exist. Please run `tauri %s init` and try again.",
			target.IdeName(),
			projectDir,
			target.CommandName(),
		)
	}

	var outdatedReasons []string

	switch target {
	case TargetAndroid:
		pkgRel := strings.ReplaceAll(strings.ReplaceAll(identifier, ".", "/"), "-", "_")
		javaFolder := filepath.Join(projectDir, "app", "src", "main", "java", filepath.FromSlash(pkgRel))
		if _, err := os.Stat(javaFolder); err == nil {
			if err := EnsureGradlew(projectDir); err != nil {
				return err
			}
		} else {
			outdatedReasons = append(outdatedReasons, `you have modified your "identifier" in the Tauri configuration`)
		}
	case TargetIos:
		xcodeprojPath, err := helpers.FindInDirectory(projectDir, "*.xcodeproj")
		if err != nil {
			return fmt.Errorf("failed to locate xcodeproj in %s: %w", projectDir, err)
		}
		base := filepath.Base(xcodeprojPath)
		xcodeprojName := strings.TrimSuffix(base, filepath.Ext(base))
		if xcodeprojName != a.Name() {
			renameTargets := [][2]string{
				// first rename the entitlements
				{
					fmt.Sprintf("%s_iOS/%s_iOS.entitlements", xcodeprojName, xcodeprojName),
					fmt.Sprintf("%s_iOS/%s_iOS.entitlements", xcodeprojName, a.Name()),
				},
				// then the scheme folder
				{
					fmt.Sprintf("%s_iOS", xcodeprojName),
					fmt.Sprintf("%s_iOS", a.Name()),
				},
				{
					fmt.Sprintf("%s.xcodeproj", xcodeprojName),
					fmt.Sprintf("%s.xcodeproj", a.Name()),
				},
			}
			var infoLines []string
			for _, pair := range renameTargets {
				infoLines = append(infoLines, fmt.Sprintf("- %s to %s", pair[0], pair[1]))
			}
			slog.Error(
				"tauri-cli: package name changed; Xcode project rename required",
				"from", xcodeprojName,
				"to", a.Name(),
				"changes", strings.Join(infoLines, "\n"),
			)
			if noninteractive {
				outdatedReasons = append(outdatedReasons, "you have modified your [lib.name] or [package.name] in the Cargo.toml file")
			} else {
				ok := false
				if confirm != nil {
					ok = confirm("Do you want to apply the name change to the Xcode project?", true)
				}
				if ok {
					for _, pair := range renameTargets {
						from := filepath.Join(projectDir, filepath.FromSlash(pair[0]))
						to := filepath.Join(projectDir, filepath.FromSlash(pair[1]))
						if err := os.Rename(from, to); err != nil {
							return fmt.Errorf("failed to rename %s to %s: %w", pair[0], pair[1], err)
						}
					}
					pbxprojPath := filepath.Join(projectDir, fmt.Sprintf("%s.xcodeproj", a.Name()), "project.pbxproj")
					raw, err := os.ReadFile(pbxprojPath)
					if err != nil {
						return fmt.Errorf("failed to read %s: %w", pbxprojPath, err)
					}
					updated := strings.ReplaceAll(string(raw), xcodeprojName+"_iOS", a.Name()+"_iOS")
					if err := os.WriteFile(pbxprojPath, []byte(updated), 0o644); err != nil {
						return fmt.Errorf("failed to write %s: %w", pbxprojPath, err)
					}
				} else {
					outdatedReasons = append(outdatedReasons, "you have modified your [lib.name] or [package.name] in the Cargo.toml file")
				}
			}
		}
	}

	if len(outdatedReasons) > 0 {
		reason := strings.Join(outdatedReasons, " and ")
		return fmt.Errorf(
			"%s project directory is outdated because %s. Please delete %s, run `tauri %s init` and try again.",
			target.IdeName(),
			reason,
			projectDir,
			target.CommandName(),
		)
	}

	return nil
}

// EnsureGradlew mirrors crate::mobile::ensure_gradlew.
func EnsureGradlew(projectDir string) error {
	return EnsureGradlewForOS(projectDir, runtime.GOOS)
}

// EnsureGradlewForOS allows testing Unix and Windows error/warn behavior deterministically.
func EnsureGradlewForOS(projectDir, goos string) error {
	gradlewPath := filepath.Join(projectDir, "gradlew")

	if goos != "windows" {
		if info, err := os.Stat(gradlewPath); err == nil {
			mode := info.Mode()
			if mode&0o111 == 0 {
				if err := os.Chmod(gradlewPath, mode|0o111); err != nil {
					return fmt.Errorf("failed to mark gradlew as executable %s: %w", gradlewPath, err)
				}
			}
		}
	}

	// Normalize CRLF to LF on all platforms (tauri PR #16017).
	if _, err := os.Stat(gradlewPath); err == nil {
		raw, err := os.ReadFile(gradlewPath)
		if err == nil && strings.Contains(string(raw), "\r\n") {
			err = os.WriteFile(gradlewPath, []byte(strings.ReplaceAll(string(raw), "\r\n", "\n")), 0o644)
		}
		if err != nil {
			if goos != "windows" {
				return fmt.Errorf("failed to normalize gradlew line endings %s: %w", gradlewPath, err)
			}
			slog.Warn("tauri-cli: failed to normalize gradlew line endings", "error", err)
		}
	}

	return nil
}

// LogFinished mirrors log_finished in src/mobile/mod.rs.
func LogFinished(outputs []string, kind string) {
	if len(outputs) == 0 {
		return
	}
	var b strings.Builder
	for _, p := range outputs {
		fmt.Fprintf(&b, "        %s\n", p)
	}
	plural := ""
	if len(outputs) != 1 {
		plural = "s"
	}
	slog.Info(fmt.Sprintf("tauri-cli: Finished %d %s%s at:\n%s", len(outputs), kind, plural, b.String()))
}
