// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/mod.rs.
//
// Partially translated in slice C1 and extended in slice C4 (dev/run/options server):
//   - DevChild, local_ip_address, use_network_address_for_dev_url
//   - RejectOrigin, OptionsHandle, write_options, fetch_options, read_options
//     (pure-Go loopback WebSocket JSON-RPC 2.0 server and client; no external deps)
// Not translated:
//   - env() (cargo_mobile2::env::Env host SDK discovery; callers use android.ValidateEnv)
//
// Note on build tags: upstream gates Target::Ios with #[cfg(target_os = "macos")].
// Go keeps TargetIos available on all platforms so headless tests on macOS,
// Windows, and Linux can exercise iOS identifier, metadata, and ensure_init logic.

package mobile

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf16"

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

// serde encodes OsString as native code units. []byte would become
// a base64 string in encoding/json, so use an array of numeric units.
type nativeString struct {
	Unix    *[]uint16 `json:"Unix,omitempty"`
	Windows *[]uint16 `json:"Windows,omitempty"`
}
type plainOptions CliOptions
type wireOptions struct {
	plainOptions
	Vars map[string]nativeString `json:"vars"`
}

func (o CliOptions) MarshalJSON() ([]byte, error) {
	if o.Features == nil {
		o.Features = []string{}
	}
	if o.Args == nil {
		o.Args = []string{}
	}
	if o.Config == nil {
		o.Config = []json.RawMessage{}
	}
	w := wireOptions{plainOptions: plainOptions(o), Vars: make(map[string]nativeString, len(o.Vars))}
	for k, v := range o.Vars {
		if runtime.GOOS == "windows" {
			units := utf16.Encode([]rune(v))
			w.Vars[k] = nativeString{Windows: &units}
		} else {
			units := make([]uint16, len(v))
			for i, b := range []byte(v) {
				units[i] = uint16(b)
			}
			w.Vars[k] = nativeString{Unix: &units}
		}
	}
	return json.Marshal(w)
}
func (o *CliOptions) UnmarshalJSON(data []byte) error {
	var w wireOptions
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	vars := make(map[string]string, len(w.Vars))
	for k, v := range w.Vars {
		switch {
		case runtime.GOOS == "windows" && v.Windows != nil && v.Unix == nil:
			vars[k] = string(utf16.Decode(*v.Windows))
		case runtime.GOOS != "windows" && v.Unix != nil && v.Windows == nil:
			b := make([]byte, len(*v.Unix))
			for i, n := range *v.Unix {
				if n > 255 {
					return errors.New("invalid Unix environment byte")
				}
				b[i] = byte(n)
			}
			vars[k] = string(b)
		default:
			return errors.New("invalid native environment value")
		}
	}
	*o = CliOptions(w.plainOptions)
	o.Vars = vars
	return nil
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
func IsLocalhostURL(u *url.URL) bool { return isLocalhost(u, true) }

// Studio forwards only localhost and the IPv4 loopback address.
func IsForwardHost(u *url.URL) bool { return isLocalhost(u, false) }
func isLocalhost(u *url.URL, dev bool) bool {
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
			return dev && isExactIPv6Localhost(host)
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
			return dev && isExactIPv6Localhost(host)
		}
		v4 := ip.To4()
		return v4 != nil && (v4.Equal(net.IPv4(127, 0, 0, 1)) || dev && v4.Equal(net.IPv4zero))
	}
	if v4, ok := parseWHATWGIPv4(host); ok {
		return v4.Equal(net.IPv4(127, 0, 0, 1)) || dev && v4.Equal(net.IPv4zero)
	}
	return false
}

// IsUnspecifiedIPv4 also recognizes shortened and radix-prefixed IPv4 forms.
func IsUnspecifiedIPv4(u *url.URL) bool {
	if u == nil || !isSpecialScheme(u.Scheme) || strings.Contains(u.Hostname(), ":") {
		return false
	}
	host, err := url.PathUnescape(u.Hostname())
	if err != nil {
		return false
	}
	ip, ok := parseWHATWGIPv4(normalizeFullwidthASCII(host))
	return ok && ip.Equal(net.IPv4zero)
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

// NormalizeIdentifier mirrors crate::mobile::get_app identifier normalization
// (src/mobile/mod.rs:602-606): replaces '-' with '_' on Android and '_' with '-' on iOS.
func NormalizeIdentifier(target Target, identifier string) string {
	switch target {
	case TargetAndroid:
		return strings.ReplaceAll(identifier, "-", "_")
	case TargetIos:
		return strings.ReplaceAll(identifier, "_", "-")
	default:
		return identifier
	}
}

// AppFromProductName constructs an App consistently across mobile init and
// build, deriving the kebab-case package name from productName while keeping
// the original productName as StylizedName.
func AppFromProductName(root, productName, identifier string) (*app.App, error) {
	stylized := productName
	return app.FromRaw(root, app.Raw{
		Name:         heck.ToKebabCase(productName),
		StylizedName: &stylized,
		Identifier:   identifier,
	})
}

// AppFromProductNameForTarget is AppFromProductName with target-specific
// identifier normalization matching get_app (src/mobile/mod.rs:602-606).
func AppFromProductNameForTarget(target Target, root, productName, identifier string) (*app.App, error) {
	return AppFromProductName(root, productName, NormalizeIdentifier(target, identifier))
}

// GetApp mirrors crate::mobile::get_app.
// Diverges from upstream only per port rule: returns an error instead of calling
// exit(1) on empty identifier or panicking on App::from_raw / out_dir failures.
func GetApp(target Target, config TauriConfig, settings AppSettings, tauriDir string) (*app.App, error) {
	if target != TargetAndroid && target != TargetIos {
		return nil, fmt.Errorf("unsupported mobile target %d", target)
	}
	identifier := NormalizeIdentifier(target, config.Identifier)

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

// ChildHandle mirrors cargo_mobile2::ChildHandle for dev subprocess lifecycle.
type ChildHandle interface {
	Kill() error
	Wait() (int, error)
}

// DevProcess mirrors crate::interface::DevProcess.
type DevProcess interface {
	Kill() error
	Wait() (int, error)
	ManuallyKilledProcess() bool
}

// DevChild mirrors crate::mobile::DevChild.
type DevChild struct {
	child                 ChildHandle
	manuallyKilledProcess atomic.Bool
}

// NewDevChild wraps a ChildHandle in a DevChild.
func NewDevChild(handle ChildHandle) *DevChild {
	return &DevChild{child: handle}
}

// Kill kills the underlying child process and marks manuallyKilledProcess true.
func (c *DevChild) Kill() error {
	if err := c.child.Kill(); err != nil {
		return err
	}
	c.manuallyKilledProcess.Store(true)
	return nil
}

// Wait waits for the underlying child process and returns its exit code.
func (c *DevChild) Wait() (int, error) {
	return c.child.Wait()
}

// ManuallyKilledProcess reports whether Kill succeeded on this DevChild.
func (c *DevChild) ManuallyKilledProcess() bool {
	return c.manuallyKilledProcess.Load()
}

// OSChildHandle implements ChildHandle over a real *exec.Cmd with process-group
// cleanup on Unix and Process.Kill on Windows.
type OSChildHandle struct {
	cmd      *exec.Cmd
	waitOnce sync.Once
	exitCode int
	waitErr  error
}

// StartOSProcess starts a real child process without shell quoting.
func StartOSProcess(program string, args []string, dir string, env []string, stdout, stderr io.Writer) (*OSChildHandle, error) {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &OSChildHandle{cmd: cmd}, nil
}

// Kill terminates the started process (and its Unix process group).
func (h *OSChildHandle) Kill() error {
	return killProcessTree(h.cmd)
}

// Wait waits once for process exit and caches the exit code and error.
func (h *OSChildHandle) Wait() (int, error) {
	h.waitOnce.Do(func() {
		err := h.cmd.Wait()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				h.exitCode = exitErr.ExitCode()
				h.waitErr = nil
				return
			}
			h.waitErr = err
			return
		}
		h.exitCode = 0
	})
	return h.exitCode, h.waitErr
}

// PID returns the OS process id of the child, or 0 if not started.
func (h *OSChildHandle) PID() int {
	if h == nil || h.cmd == nil || h.cmd.Process == nil {
		return 0
	}
	return h.cmd.Process.Pid
}

// LocalIPDeps supplies injectable network enumeration and prompting for LocalIPAddress.
type LocalIPDeps struct {
	ListNetIfas   func() ([]net.IP, error)
	DetectLocalIP func() (net.IP, error)
	SelectIP      func(prompt string, addresses []net.IP) (int, error)
	Log           func(string)
}

func (d LocalIPDeps) withDefaults() LocalIPDeps {
	if d.ListNetIfas == nil {
		d.ListNetIfas = defaultListNetIfas
	}
	if d.DetectLocalIP == nil {
		d.DetectLocalIP = defaultDetectLocalIP
	}
	return d
}

func defaultListNetIfas() ([]net.IP, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	out := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP != nil {
			out = append(out, ipn.IP)
		}
	}
	return out, nil
}

func defaultDetectLocalIP() (net.IP, error) {
	conn, err := net.Dial("udp4", "8.8.8.8:80")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if la, ok := conn.LocalAddr().(*net.UDPAddr); ok && la.IP != nil {
		return la.IP, nil
	}
	return nil, errors.New("failed to determine local IP address")
}

// LocalIPCache caches a single resolved local IP like upstream's OnceLock<IpAddr>.
type LocalIPCache struct {
	once sync.Once
	ip   net.IP
	err  error
}

// Get mirrors local_ip_address(force) with OnceLock caching.
func (c *LocalIPCache) Get(force bool, deps LocalIPDeps) (net.IP, error) {
	c.once.Do(func() {
		c.ip, c.err = LocalIPAddress(force, deps)
	})
	return c.ip, c.err
}

// LocalIPAddress mirrors local_ip_address in src/mobile/mod.rs.
// Returns an error instead of panicking when no external IP is detected or
// network enumeration / prompting fails.
func LocalIPAddress(force bool, deps LocalIPDeps) (net.IP, error) {
	d := deps.withDefaults()
	promptForIP := func() (net.IP, error) {
		raw, err := d.ListNetIfas()
		if err != nil {
			return nil, fmt.Errorf("failed to list networks: %w", err)
		}
		var addresses []net.IP
		for _, ip := range raw {
			if ip == nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				if !v4.Equal(net.IPv4(127, 0, 0, 1)) {
					addresses = append(addresses, v4)
				}
			} else if strings.HasSuffix(ip.String(), "::2") {
				addresses = append(addresses, ip)
			}
		}
		switch len(addresses) {
		case 0:
			return nil, errors.New("No external IP detected.")
		case 1:
			return addresses[0], nil
		default:
			if d.SelectIP == nil {
				return nil, errors.New("failed to select external IP: not a terminal")
			}
			idx, err := d.SelectIP(
				"Failed to detect external IP, What IP should we use to access your development server?",
				addresses,
			)
			if err != nil {
				return nil, fmt.Errorf("failed to select external IP: %w", err)
			}
			if idx < 0 || idx >= len(addresses) {
				return nil, fmt.Errorf("selected IP index %d out of range", idx)
			}
			return addresses[idx], nil
		}
	}

	var ip net.IP
	var err error
	if force {
		ip, err = promptForIP()
	} else {
		ip, err = d.DetectLocalIP()
		if err != nil || ip == nil {
			ip, err = promptForIP()
		}
	}
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("Using %s to access the development server.", ip)
	if d.Log != nil {
		d.Log(msg)
	} else {
		slog.Info(msg)
	}
	return ip, nil
}

// DevURLConfig mirrors crate::mobile::DevUrlConfig.
type DevURLConfig struct {
	NoDevServerWait bool
}

// SetURLIPHost replaces only the host portion of u with ip, preserving port,
// path, query, and fragment (matching Rust url::Url::set_ip_host).
func SetURLIPHost(u *url.URL, ip net.IP) error {
	if u == nil || ip == nil {
		return errors.New("invalid URL or IP")
	}
	port := u.Port()
	var host string
	if ip.To4() != nil {
		host = ip.To4().String()
	} else {
		host = "[" + ip.String() + "]"
	}
	if port != "" {
		u.Host = host + ":" + port
	} else {
		u.Host = host
	}
	return nil
}

// UseNetworkAddressForDevURL mirrors use_network_address_for_dev_url in src/mobile/mod.rs.
// Returns the updated DevURLConfig, scoped environment additions (TAURI_DEV_HOST
// and TRUNK_SERVE_ADDRESS) without mutating process env, and any error.
func UseNetworkAddressForDevURL(
	devURL *url.URL,
	host *net.IP,
	noDevServer bool,
	forceIPPrompt bool,
	deps LocalIPDeps,
	reload func(newURL *url.URL) error,
) (DevURLConfig, map[string]string, error) {
	var ip net.IP
	if devURL != nil {
		if IsLocalhostURL(devURL) {
			if host != nil && *host != nil {
				ip = *host
			} else {
				resolved, err := LocalIPAddress(forceIPPrompt, deps)
				if err != nil {
					return DevURLConfig{}, nil, err
				}
				ip = resolved
			}
			msg := fmt.Sprintf(
				"Replacing devUrl host with %s. If your frontend is not listening on that address, try configuring your development server to use the `TAURI_DEV_HOST` environment variable or 0.0.0.0 as host.",
				ip,
			)
			if deps.Log != nil {
				deps.Log(msg)
			} else {
				slog.Info(msg)
			}
			cloned := *devURL
			if err := SetURLIPHost(&cloned, ip); err != nil {
				return DevURLConfig{}, nil, fmt.Errorf("failed to set the host of %s to %s", devURL.String(), ip)
			}
			*devURL = cloned
			if reload != nil {
				if err := reload(&cloned); err != nil {
					return DevURLConfig{}, nil, err
				}
			}
		}
	} else if !noDevServer {
		if host != nil && *host != nil {
			ip = *host
		} else {
			resolved, err := LocalIPAddress(forceIPPrompt, deps)
			if err != nil {
				return DevURLConfig{}, nil, err
			}
			ip = resolved
			if host != nil {
				*host = ip
			}
		}
	}

	cfg := DevURLConfig{}
	envAdd := map[string]string{}
	if ip != nil {
		envAdd["TAURI_DEV_HOST"] = ip.String()
		envAdd["TRUNK_SERVE_ADDRESS"] = ip.String()
		if ip.To4() == nil {
			cfg.NoDevServerWait = true
		}
	}
	return cfg, envAdd, nil
}

// OptionsHandle mirrors crate::mobile::OptionsHandle.
// Call Close() to stop the loopback options server and delete the server file
// if its contents still match what this handle wrote.
type OptionsHandle struct {
	// HTTP Server.Close leaves hijacked WebSockets to the handler.
	mu                 sync.Mutex
	closing            bool
	clients            map[net.Conn]struct{}
	closeErr           error
	server             *http.Server
	listener           net.Listener
	addr               string
	serverFile         string
	serverFileContents string
	closeOnce          sync.Once
	wg                 sync.WaitGroup
}

// Addr returns the bound loopback address ("127.0.0.1:<port>").
func (h *OptionsHandle) Addr() string { return h.addr }

// ServerFile returns the path of cli-options-server.json.
func (h *OptionsHandle) ServerFile() string { return h.serverFile }

// Close stops the WebSocket JSON-RPC server and removes cli-options-server.json
// only if its contents still match this session (matching Drop for OptionsHandle).
func (h *OptionsHandle) Close() error {
	if h == nil {
		return nil
	}
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closing = true
		for c := range h.clients {
			_ = c.Close()
		}
		h.mu.Unlock()
		if h.server != nil {
			h.closeErr = h.server.Close()
		} else if h.listener != nil {
			h.closeErr = h.listener.Close()
		}
		h.wg.Wait()
		if h.serverFile != "" {
			if raw, err := os.ReadFile(h.serverFile); err == nil && string(raw) == h.serverFileContents {
				h.closeErr = errors.Join(h.closeErr, os.Remove(h.serverFile))
			}
		}
	})
	return h.closeErr
}

const alphanumericAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func randomAlphanumericToken(n int) (string, error) {
	b := make([]byte, n)
	max := big.NewInt(int64(len(alphanumericAlphabet)))
	for i := range b {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = alphanumericAlphabet[v.Int64()]
	}
	return string(b), nil
}

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

func wsAcceptKey(key string) string {
	sum := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func wsReadFrame(r *bufio.Reader) (opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	opcode = hdr[0] & 0x0f
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	const maxWSFrame = 16 << 20
	if length > maxWSFrame {
		return 0, nil, errors.New("websocket frame too large")
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return opcode, payload, nil
}

func wsWriteFrame(w io.Writer, opcode byte, payload []byte, maskClient bool) error {
	var hdr []byte
	hdr = append(hdr, 0x80|opcode)
	maskBit := byte(0)
	if maskClient {
		maskBit = 0x80
	}
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, maskBit|byte(n))
	case n <= 65535:
		hdr = append(hdr, maskBit|126, byte(n>>8), byte(n))
	default:
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		hdr = append(hdr, maskBit|127)
		hdr = append(hdr, ext[:]...)
	}
	if maskClient {
		var mask [4]byte
		if _, err := rand.Read(mask[:]); err != nil {
			return err
		}
		hdr = append(hdr, mask[:]...)
		masked := make([]byte, len(payload))
		for i, b := range payload {
			masked[i] = b ^ mask[i%4]
		}
		payload = masked
	}
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

// WriteOptions mirrors write_options in src/mobile/mod.rs.
// Starts a loopback-only (127.0.0.1:0) WebSocket JSON-RPC 2.0 server that:
//   - rejects any HTTP request carrying an Origin header (403 Forbidden),
//   - requires a 32-char alphanumeric token verified in constant time,
//   - strips secret env vars via IsSecretEnvVar while keeping Cargo registry auth vars,
//   - writes cli-options-server.json with mode 0600 without following symlinks.
func WriteOptions(target Target, tauriDir string, options CliOptions, environ []string) (*OptionsHandle, error) {
	mergedVars := make(map[string]string, len(options.Vars))
	for k, v := range options.Vars {
		mergedVars[k] = v
	}
	for k, v := range EnvVars(environ) {
		mergedVars[k] = v
	}
	for k := range mergedVars {
		if IsSecretEnvVar(k) {
			delete(mergedVars, k)
		}
	}
	options.Vars = mergedVars
	snapshot, err := json.Marshal(options)
	if err != nil {
		return nil, fmt.Errorf("cannot serialize build options: %w", err)
	}
	h := &OptionsHandle{clients: make(map[net.Conn]struct{})}

	token, err := randomAlphanumericToken(32)
	if err != nil {
		return nil, fmt.Errorf("failed to generate options server token: %w", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to build WebSocket server: %w", err)
	}
	addr := ln.Addr().String()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// RejectOrigin middleware: browsers always send Origin on WS upgrades.
		// Match upstream headers().contains_key("origin") by rejecting presence even if empty.
		if _, present := r.Header["Origin"]; present {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		wsKey := r.Header.Get("Sec-WebSocket-Key")
		if wsKey == "" {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		// Serialize hijacking with shutdown so no handler can join after Wait.
		h.mu.Lock()
		if h.closing {
			h.mu.Unlock()
			return
		}
		conn, rw, err := hj.Hijack()
		if err == nil {
			h.clients[conn] = struct{}{}
			h.wg.Add(1)
		}
		h.mu.Unlock()
		if err != nil {
			return
		}
		defer func() {
			_ = conn.Close()
			h.mu.Lock()
			delete(h.clients, conn)
			h.mu.Unlock()
			h.wg.Done()
		}()
		resp := "HTTP/1.1 101 Switching Protocols\r\n" +
			"Upgrade: websocket\r\n" +
			"Connection: Upgrade\r\n" +
			"Sec-WebSocket-Accept: " + wsAcceptKey(wsKey) + "\r\n\r\n"
		if _, err := rw.WriteString(resp); err != nil {
			return
		}
		if err := rw.Flush(); err != nil {
			return
		}

		for {
			op, payload, err := wsReadFrame(rw.Reader)
			if err != nil {
				return
			}
			switch op {
			case 0x8: // close
				_ = wsWriteFrame(conn, 0x8, nil, false)
				return
			case 0x9: // ping
				_ = wsWriteFrame(conn, 0xA, payload, false)
			case 0x1: // text (JSON-RPC)
				var req jsonRPCRequest
				if err := json.Unmarshal(payload, &req); err != nil {
					b, _ := json.Marshal(jsonRPCResponse{
						JSONRPC: "2.0",
						ID:      json.RawMessage("null"),
						Error:   &jsonRPCError{Code: -32700, Message: "Parse error"},
					})
					_ = wsWriteFrame(conn, 0x1, b, false)
					continue
				}
				var rpcResp jsonRPCResponse
				rpcResp.JSONRPC = "2.0"
				rpcResp.ID = req.ID
				if req.Method != "options" {
					rpcResp.Error = &jsonRPCError{Code: -32601, Message: "Method not found"}
				} else {
					var params []string
					if err := json.Unmarshal(req.Params, &params); err != nil || len(params) != 1 {
						rpcResp.Error = &jsonRPCError{Code: -32602, Message: "Invalid params"}
					} else if !TokenMatches(token, params[0]) {
						rpcResp.Error = &jsonRPCError{Code: InvalidTokenErrorCode, Message: "invalid options server token"}
					} else {
						rpcResp.Result = json.RawMessage(snapshot)
					}
				}
				b, e := json.Marshal(rpcResp)
				if e != nil {
					return
				}
				if err := wsWriteFrame(conn, 0x1, b, false); err != nil {
					return
				}
			}
		}
	})

	srv := &http.Server{Handler: mux}
	h.server, h.listener, h.addr, h.serverFile = srv, ln, addr, OptionsServerFile(target, tauriDir)
	infoBytes, err := json.Marshal(OptionsServerInfo{Addr: addr, Token: token})
	if err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("failed to serialize options server details: %w", err)
	}
	h.serverFileContents = string(infoBytes)

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		_ = srv.Serve(ln)
	}()

	if err := WriteOptionsServerFile(h.serverFile, h.serverFileContents); err != nil {
		_ = h.Close()
		return nil, err
	}
	return h, nil
}

// FetchOptions mirrors fetch_options in src/mobile/mod.rs.
func FetchOptions(target Target, tauriDir string) (CliOptions, error) {
	notRunning := func() string {
		return fmt.Sprintf(
			"the `tauri %s dev` or `tauri %s build` command must be running while %s builds the app",
			target.CommandName(),
			target.CommandName(),
			target.IdeName(),
		)
	}
	serverFile := OptionsServerFile(target, tauriDir)
	raw, err := os.ReadFile(serverFile)
	if err != nil {
		return CliOptions{}, fmt.Errorf("failed to read %s; %s: %w", serverFile, notRunning(), err)
	}
	var info OptionsServerInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return CliOptions{}, fmt.Errorf("failed to parse %s: %w", serverFile, err)
	}
	return requestOptionsWS(info.Addr, info.Token, nil, notRunning)
}

func requestOptionsWS(addr, token string, extraHeaders map[string]string, notRunning func() string) (CliOptions, error) {
	return requestOptionsWSParams(addr, []string{token}, extraHeaders, notRunning)
}

func requestOptionsWSParams(addr string, params []string, extraHeaders map[string]string, notRunning func() string) (CliOptions, error) {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		if notRunning != nil {
			return CliOptions{}, fmt.Errorf("failed to connect to the Tauri CLI; %s: %w", notRunning(), err)
		}
		return CliOptions{}, fmt.Errorf("failed to connect to options server: %w", err)
	}
	defer conn.Close()

	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)
	var reqBuf strings.Builder
	fmt.Fprintf(&reqBuf, "GET / HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", addr, wsKey)
	for k, v := range extraHeaders {
		fmt.Fprintf(&reqBuf, "%s: %s\r\n", k, v)
	}
	reqBuf.WriteString("\r\n")
	if _, err := conn.Write([]byte(reqBuf.String())); err != nil {
		return CliOptions{}, fmt.Errorf("failed to send websocket handshake: %w", err)
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return CliOptions{}, fmt.Errorf("failed to read websocket handshake response: %w", err)
	}
	if !strings.Contains(statusLine, " 101 ") {
		return CliOptions{}, fmt.Errorf("websocket upgrade rejected: %s", strings.TrimSpace(statusLine))
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return CliOptions{}, err
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}

	paramsBytes, _ := json.Marshal(params)
	rpcReq, _ := json.Marshal(jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  "options",
		Params:  paramsBytes,
	})
	if err := wsWriteFrame(conn, 0x1, rpcReq, true); err != nil {
		return CliOptions{}, fmt.Errorf("failed to request options from the Tauri CLI: %w", err)
	}
	op, payload, err := wsReadFrame(br)
	if err != nil {
		return CliOptions{}, fmt.Errorf("failed to read options response: %w", err)
	}
	if op != 0x1 {
		return CliOptions{}, fmt.Errorf("unexpected websocket opcode %d", op)
	}
	var rpcResp struct {
		Result CliOptions    `json:"result"`
		Error  *jsonRPCError `json:"error"`
	}
	if err := json.Unmarshal(payload, &rpcResp); err != nil {
		return CliOptions{}, fmt.Errorf("failed to parse options response: %w", err)
	}
	if rpcResp.Error != nil {
		return CliOptions{}, fmt.Errorf("options server error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	_ = wsWriteFrame(conn, 0x8, nil, true)
	return rpcResp.Result, nil
}

// ReadOptions mirrors read_options in src/mobile/mod.rs.
// Returns the fetched CliOptions and the environment variables map instead of
// calling unsafe set_var on the global process environment.
func ReadOptions(target Target, tauriDir string) (CliOptions, map[string]string, error) {
	opts, err := FetchOptions(target, tauriDir)
	if err != nil {
		return CliOptions{}, nil, err
	}
	vars := make(map[string]string, len(opts.Vars))
	for k, v := range opts.Vars {
		vars[k] = v
	}
	return opts, vars, nil
}
