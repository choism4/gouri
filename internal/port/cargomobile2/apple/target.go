// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/target.rs.
//
// Explicitly retired (Rust-only):
//   - Target.Check (invokes `cargo check --target <rust-triple>`)
//   - Target.CompileLib (invokes `cargo build --target <rust-triple>` to produce a staticlib)
// A Go project runs `go vet` / `go build` or `-buildmode=c-archive` for the target
// GOOS/GOARCH instead. All Xcode/simctl/agvtool operations go through util.Runner.

package apple

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/systemprofile"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
)

type configAlias = config.Config
type envAlias = cm.Env
type noiseAlias = cm.NoiseLevel
type profileAlias = cm.Profile

// DefaultTargetKey mirrors Target::DEFAULT_KEY.
const DefaultTargetKey = "aarch64"

type minXcodeReq struct {
	major uint32
	minor uint32
	msg   string
}

var x86SimulatorMinXcode = minXcodeReq{
	major: 11,
	minor: 0,
	msg:   "iOS Simulator doesn't support Metal until",
}

// Target mirrors cargo_mobile2::apple::target::Target.
type Target struct {
	Key             string
	Triple          string
	Arch            string
	SDK             string
	alias           string
	minXcodeVersion *minXcodeReq
}

// allTargets is ordered by BTreeMap key order ("aarch64", "aarch64-sim", "x86_64").
var allTargets = []Target{
	{
		Key:    "aarch64",
		Triple: "aarch64-apple-ios",
		Arch:   "arm64",
		SDK:    "iphoneos",
		alias:  "arm64e",
	},
	{
		Key:    "aarch64-sim",
		Triple: "aarch64-apple-ios-sim",
		Arch:   "arm64-sim",
		SDK:    "iphonesimulator",
		alias:  "arm64e-sim",
	},
	{
		Key:             "x86_64",
		Triple:          "x86_64-apple-ios",
		Arch:            "x86_64",
		SDK:             "iphonesimulator",
		minXcodeVersion: &x86SimulatorMinXcode,
	},
}

// All returns all Apple iOS targets in deterministic BTreeMap key order.
func All() []Target {
	out := make([]Target, len(allTargets))
	copy(out, allTargets)
	return out
}

// NameList mirrors Target::name_list.
func NameList() []string {
	out := make([]string, len(allTargets))
	for i, t := range allTargets {
		out[i] = t.Key
	}
	return out
}

// ForName mirrors TargetTrait::for_name.
func ForName(name string) (Target, bool) {
	for _, t := range allTargets {
		if t.Key == name {
			return t, true
		}
	}
	return Target{}, false
}

// MacOS mirrors Target::macos.
func MacOS() Target {
	return Target{
		Triple: "x86_64-apple-darwin",
		Arch:   "x86_64",
		SDK:    "macos",
	}
}

// IsMacOS mirrors Target::is_macos.
func (t Target) IsMacOS() bool {
	return t == MacOS()
}

// ForArch mirrors Target::for_arch (checks arch and alias).
func ForArch(arch string) (Target, bool) {
	for _, t := range allTargets {
		if t.Arch == arch || (t.alias != "" && t.alias == arch) {
			return t, true
		}
	}
	return Target{}, false
}

// DefaultTarget mirrors TargetTrait::default_ref.
func DefaultTarget() Target {
	return allTargets[0]
}

// TargetSet implements cargomobile2.TargetSet for Apple targets.
type TargetSet struct{}

func (TargetSet) DefaultKey() string              { return DefaultTargetKey }
func (TargetSet) Keys() []string                  { return NameList() }
func (TargetSet) ForName(n string) (Target, bool) { return ForName(n) }
func (TargetSet) Default() Target                 { return DefaultTarget() }

var _ cm.TargetSet[Target] = TargetSet{}

func verbosity(noiseLevel cm.NoiseLevel) (string, bool) {
	if noiseLevel.Pedantic() {
		return "", false
	}
	return "-quiet", true
}

// VersionCheckErrorKind tags VersionCheckError.
type VersionCheckErrorKind int

const (
	ErrVersionLookupFailed VersionCheckErrorKind = iota
	ErrVersionTooLow
)

// VersionCheckError mirrors cargo_mobile2::apple::target::VersionCheckError.
type VersionCheckError struct {
	Kind      VersionCheckErrorKind
	Msg       string
	HaveMajor uint32
	HaveMinor uint32
	NeedMajor uint32
	NeedMinor uint32
	Cause     error
}

func (e *VersionCheckError) Error() string {
	switch e.Kind {
	case ErrVersionLookupFailed:
		return fmt.Sprintf("Failed to lookup Xcode version: %v", e.Cause)
	case ErrVersionTooLow:
		return fmt.Sprintf("Installed Xcode version too low (%s Xcode %d.%d; you have Xcode %d.%d.); please upgrade and try again",
			e.Msg, e.NeedMajor, e.NeedMinor, e.HaveMajor, e.HaveMinor)
	default:
		return "Xcode version check failed"
	}
}

func (e *VersionCheckError) Unwrap() error { return e.Cause }

func (e *VersionCheckError) Report() util.Report {
	switch e.Kind {
	case ErrVersionLookupFailed:
		return util.ReportError("Failed to lookup Xcode version", e.Cause)
	case ErrVersionTooLow:
		return util.ReportActionRequest(
			"Installed Xcode version too low; please upgrade and try again",
			fmt.Sprintf("%s Xcode %d.%d; you have Xcode %d.%d.", e.Msg, e.NeedMajor, e.NeedMinor, e.HaveMajor, e.HaveMinor),
		)
	default:
		return util.ReportError("Failed to lookup Xcode version", e.Error())
	}
}

// CheckError mirrors cargo_mobile2::apple::target::CheckError.
type CheckError struct {
	Retired *deps.RetiredError
}

func (e *CheckError) Error() string { return e.Retired.Error() }
func (e *CheckError) Unwrap() error { return e.Retired }
func (e *CheckError) Report() util.Report {
	return util.ReportError("Failed to run `cargo check`", e.Retired)
}

// CompileLibError mirrors cargo_mobile2::apple::target::CompileLibError.
type CompileLibError struct {
	Retired *deps.RetiredError
}

func (e *CompileLibError) Error() string { return e.Retired.Error() }
func (e *CompileLibError) Unwrap() error { return e.Retired }
func (e *CompileLibError) Report() util.Report {
	return util.ReportError("Failed to run `cargo build`", e.Retired)
}

// SdkErrorKind tags SdkError.
type SdkErrorKind int

const (
	SdkErrXcodePath SdkErrorKind = iota
	SdkErrParseSdkSettings
	SdkErrMissingSdkVersion
	SdkErrIO
	SdkErrParseRuntimes
	SdkErrNotInstalled
)

// SdkError mirrors cargo_mobile2::apple::target::SdkError.
type SdkError struct {
	Kind    SdkErrorKind
	Context string
	Version string
	Cause   error
}

func (e *SdkError) Error() string {
	switch e.Kind {
	case SdkErrXcodePath:
		return fmt.Sprintf("failed to find xcode path: %s", e.Cause)
	case SdkErrParseSdkSettings:
		return fmt.Sprintf("failed to parse Xcode SDKSettings.plist: %v", e.Cause)
	case SdkErrMissingSdkVersion:
		return "SDKSettings.plist missing Version"
	case SdkErrIO:
		return fmt.Sprintf("%s: %v", e.Context, e.Cause)
	case SdkErrParseRuntimes:
		return fmt.Sprintf("failed to parse installed runtimes: %v", e.Cause)
	case SdkErrNotInstalled:
		return fmt.Sprintf("Xcode Simulator SDK %s is not installed, please open Xcode", e.Version)
	default:
		return "SDK validation error"
	}
}

func (e *SdkError) Unwrap() error { return e.Cause }

func (e *SdkError) Report() util.Report {
	return util.ReportError("Failed to validate SDK installation", e.Error())
}

// BuildError mirrors cargo_mobile2::apple::target::BuildError.
type BuildError struct {
	Context string
	SdkErr  *SdkError
	Cause   error
}

func (e *BuildError) Error() string {
	if e.SdkErr != nil {
		return e.SdkErr.Error()
	}
	return fmt.Sprintf("%s: %v", e.Context, e.Cause)
}

func (e *BuildError) Unwrap() error {
	if e.SdkErr != nil {
		return e.SdkErr
	}
	return e.Cause
}

func (e *BuildError) Report() util.Report {
	return util.ReportError("Failed to build via `xcodebuild`", e.Error())
}

// ArchiveErrorKind tags ArchiveError.
type ArchiveErrorKind int

const (
	ArchiveErrSetVersionFailed ArchiveErrorKind = iota
	ArchiveErrArchiveFailed
	ArchiveErrSdk
)

// ArchiveError mirrors cargo_mobile2::apple::target::ArchiveError.
type ArchiveError struct {
	Kind   ArchiveErrorKind
	SdkErr *SdkError
	Cause  error
}

func (e *ArchiveError) Error() string {
	switch e.Kind {
	case ArchiveErrSetVersionFailed:
		return fmt.Sprintf("Failed to set app version number: %v", e.Cause)
	case ArchiveErrArchiveFailed:
		return fmt.Sprintf("Failed to archive via `xcodebuild`: %v", e.Cause)
	case ArchiveErrSdk:
		return e.SdkErr.Error()
	default:
		return "archive error"
	}
}

func (e *ArchiveError) Unwrap() error {
	if e.SdkErr != nil {
		return e.SdkErr
	}
	return e.Cause
}

func (e *ArchiveError) Report() util.Report {
	switch e.Kind {
	case ArchiveErrSetVersionFailed:
		return util.ReportError("Failed to set app version number", e.Cause)
	case ArchiveErrArchiveFailed:
		return util.ReportError("Failed to archive via `xcodebuild`", e.Cause)
	case ArchiveErrSdk:
		return util.ReportError("SDK validation failed", e.SdkErr.Error())
	default:
		return util.ReportError("Failed to archive via `xcodebuild`", e.Error())
	}
}

// ExportError mirrors cargo_mobile2::apple::target::ExportError.
type ExportError struct {
	Cause error
}

func (e *ExportError) Error() string { return e.Cause.Error() }
func (e *ExportError) Unwrap() error { return e.Cause }
func (e *ExportError) Report() util.Report {
	return util.ReportError("Failed to export archive via `xcodebuild`", e.Cause)
}

// XcodebuildOptions mirrors cargo_mobile2::apple::target::XcodebuildOptions.
type XcodebuildOptions struct {
	allowProvisioningUpdates  bool
	skipCodesign              bool
	authenticationCredentials *AuthCredentials
}

func (o XcodebuildOptions) args() []string {
	var args []string
	if o.skipCodesign {
		args = append(args,
			"CODE_SIGNING_REQUIRED=NO",
			"CODE_SIGNING_ALLOWED=NO",
			`CODE_SIGN_IDENTITY=""`,
			`CODE_SIGN_ENTITLEMENTS=""`,
		)
	}
	if o.allowProvisioningUpdates {
		args = append(args, "-allowProvisioningUpdates")
	}
	if c := o.authenticationCredentials; c != nil {
		args = append(args,
			"-authenticationKeyID", c.KeyID,
			"-authenticationKeyPath", c.KeyPath,
			"-authenticationKeyIssuerID", c.KeyIssuerID,
		)
	}
	return args
}

// ExportConfig mirrors cargo_mobile2::apple::target::ExportConfig.
type ExportConfig struct {
	xcodebuildOptions XcodebuildOptions
}

func NewExportConfig() ExportConfig { return ExportConfig{} }
func (c ExportConfig) AllowProvisioningUpdates() ExportConfig {
	c.xcodebuildOptions.allowProvisioningUpdates = true
	return c
}
func (c ExportConfig) AuthenticationCredentials(creds AuthCredentials) ExportConfig {
	c.xcodebuildOptions.authenticationCredentials = &creds
	return c
}

// BuildConfig mirrors cargo_mobile2::apple::target::BuildConfig.
type BuildConfig struct {
	xcodebuildOptions XcodebuildOptions
}

func NewBuildConfig() BuildConfig { return BuildConfig{} }
func (c BuildConfig) AllowProvisioningUpdates() BuildConfig {
	c.xcodebuildOptions.allowProvisioningUpdates = true
	return c
}
func (c BuildConfig) SkipCodesign() BuildConfig {
	c.xcodebuildOptions.skipCodesign = true
	return c
}
func (c BuildConfig) AuthenticationCredentials(creds AuthCredentials) BuildConfig {
	c.xcodebuildOptions.authenticationCredentials = &creds
	return c
}

// ArchiveConfig mirrors cargo_mobile2::apple::target::ArchiveConfig.
type ArchiveConfig struct {
	xcodebuildOptions XcodebuildOptions
}

func NewArchiveConfig() ArchiveConfig { return ArchiveConfig{} }
func (c ArchiveConfig) AllowProvisioningUpdates() ArchiveConfig {
	c.xcodebuildOptions.allowProvisioningUpdates = true
	return c
}
func (c ArchiveConfig) SkipCodesign() ArchiveConfig {
	c.xcodebuildOptions.skipCodesign = true
	return c
}
func (c ArchiveConfig) AuthenticationCredentials(creds AuthCredentials) ArchiveConfig {
	c.xcodebuildOptions.authenticationCredentials = &creds
	return c
}

// MinXcodeVersionSatisfied mirrors Target::min_xcode_version_satisfied using runner.
func (t Target) MinXcodeVersionSatisfied(runner util.Runner) error {
	if t.minXcodeVersion == nil {
		return nil
	}
	info, err := systemprofile.NewDeveloperTools(runner)
	if err != nil {
		return &VersionCheckError{Kind: ErrVersionLookupFailed, Cause: err}
	}
	if info.AtLeast(t.minXcodeVersion.major, t.minXcodeVersion.minor) {
		return nil
	}
	return &VersionCheckError{
		Kind:      ErrVersionTooLow,
		Msg:       t.minXcodeVersion.msg,
		HaveMajor: info.Major,
		HaveMinor: info.Minor,
		NeedMajor: t.minXcodeVersion.major,
		NeedMinor: t.minXcodeVersion.minor,
	}
}

// Check mirrors Target::check. Explicitly retired (Rust-only `cargo check`).
func (t Target) Check(_ *config.Config, _ *config.Metadata, _ *cm.Env, _ cm.NoiseLevel) error {
	return &CheckError{
		Retired: &deps.RetiredError{
			Step:   "cargo check",
			Reason: "invokes cargo check for a Rust target triple; a Go project runs go vet or go build for the target GOOS/GOARCH instead",
		},
	}
}

// CompileLib mirrors Target::compile_lib. Explicitly retired (Rust-only `cargo build`).
func (t Target) CompileLib(_ *config.Config, _ *config.Metadata, _ cm.NoiseLevel, _ bool, _ cm.Profile, _ *cm.Env, _ map[string]string) error {
	return &CompileLibError{
		Retired: &deps.RetiredError{
			Step:   "cargo build",
			Reason: "invokes cargo build to produce a Rust staticlib (.a); a Go project builds a Go library or archive (e.g. -buildmode=c-archive) instead",
		},
	}
}

type simctlRuntime struct {
	IsAvailable bool   `json:"isAvailable"`
	Version     string `json:"version"`
}

// decodeStrictSimctlRuntimes mirrors serde_json::from_str::<SimctlRuntimeList>:
// requires non-null `runtimes` array, and each entry must be a non-null object with
// required non-null bool `isAvailable` and non-null string `version`; rejects duplicates.
func decodeStrictSimctlRuntimes(data []byte) ([]simctlRuntime, error) {
	if err := handlebars.ValidateSerdeJSONIgnoreOverflow(data); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if dl, ok := tok.(json.Delim); !ok || dl != '{' {
		return nil, fmt.Errorf("expected object for simctl runtimes")
	}
	seenRoot := make(map[string]bool)
	hasRuntimes := false
	var runtimes []simctlRuntime
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key")
		}
		if key != "runtimes" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		if seenRoot[key] {
			return nil, fmt.Errorf("duplicate field `%s`", key)
		}
		seenRoot[key] = true
		hasRuntimes = true
		aTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if dl, ok := aTok.(json.Delim); !ok || dl != '[' {
			return nil, fmt.Errorf("expected array for `runtimes`")
		}
		for dec.More() {
			rt, err := decodeStrictSimctlRuntime(dec)
			if err != nil {
				return nil, err
			}
			runtimes = append(runtimes, rt)
		}
		endArr, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if dl, ok := endArr.(json.Delim); !ok || dl != ']' {
			return nil, fmt.Errorf("expected end of `runtimes` array")
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if dl, ok := endObj.(json.Delim); !ok || dl != '}' {
		return nil, fmt.Errorf("expected end of object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON object")
	}
	if !hasRuntimes {
		return nil, fmt.Errorf("missing field `runtimes`")
	}
	return runtimes, nil
}

func decodeStrictSimctlRuntime(dec *json.Decoder) (simctlRuntime, error) {
	tok, err := dec.Token()
	if err != nil {
		return simctlRuntime{}, err
	}
	if dl, ok := tok.(json.Delim); !ok || dl != '{' {
		return simctlRuntime{}, fmt.Errorf("expected object for runtime")
	}
	seen := make(map[string]bool)
	var rt simctlRuntime
	var hasAvail, hasVer bool
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return simctlRuntime{}, err
		}
		key, ok := kTok.(string)
		if !ok {
			return simctlRuntime{}, fmt.Errorf("expected string key")
		}
		switch key {
		case "isAvailable":
			if seen[key] {
				return simctlRuntime{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return simctlRuntime{}, err
			}
			b, ok := vTok.(bool)
			if !ok {
				return simctlRuntime{}, fmt.Errorf("expected bool for `isAvailable`")
			}
			rt.IsAvailable = b
			hasAvail = true
		case "version":
			if seen[key] {
				return simctlRuntime{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return simctlRuntime{}, err
			}
			s, ok := vTok.(string)
			if !ok {
				return simctlRuntime{}, fmt.Errorf("expected string for `version`")
			}
			rt.Version = s
			hasVer = true
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return simctlRuntime{}, err
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return simctlRuntime{}, err
	}
	if dl, ok := endObj.(json.Delim); !ok || dl != '}' {
		return simctlRuntime{}, fmt.Errorf("expected end of runtime object")
	}
	if !hasAvail {
		return simctlRuntime{}, fmt.Errorf("missing field `isAvailable`")
	}
	if !hasVer {
		return simctlRuntime{}, fmt.Errorf("missing field `version`")
	}
	return rt, nil
}

// ParseSDKSettingsVersion extracts the top-level plist "Version" string value
// from binary (bplist00), XML, or ASCII (OpenStep) SDKSettings.plist bytes following
// plist 1.10.0 (src/stream/{mod,xml_reader,binary_reader,ascii_reader}.rs, src/date.rs, src/integer.rs).
//
// Documented safety departure from plist 1.10.0:
//   - Binary plist object offsets pointing into the 8-byte "bplist00" header (off < 8)
//     are rejected as corrupt rather than decoded as object markers.
//   - Binary plist traversal is memoized with a bounded expanded-work limit and depth cap.
func ParseSDKSettingsVersion(data []byte) (string, error) {
	if len(data) < 8 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("plist shorter than 8 bytes")}
	}
	if bytes.Equal(data[:8], []byte("bplist00")) {
		return parseBinaryPlistVersion(data)
	}
	// Match plist 1.10.0 stream/mod.rs: try XML first; fall back to ASCII only if
	// no XML document markup was started.
	ver, xmlStarted, err := parseXMLPlistVersion(data)
	if err == nil {
		return ver, nil
	}
	if xmlStarted {
		return "", err
	}
	return parseOpenStepPlistVersion(data)
}

const maxPlistDepth = 512

// parsePlistInteger mirrors plist::Integer::from_str (src/integer.rs).
func parsePlistInteger(s string) bool {
	if strings.HasPrefix(s, "0x") {
		trimmed := s
		for strings.HasPrefix(trimmed, "0x") {
			trimmed = trimmed[2:]
		}
		_, err := strconv.ParseUint(trimmed, 16, 64)
		return err == nil
	}
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return true
	}
	if strings.HasPrefix(s, "+") {
		_, err := strconv.ParseUint(s[1:], 10, 64)
		return err == nil
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// parsePlistReal mirrors Rust str::parse::<f64> (rejects whitespace, accepts inf/nan).
func parsePlistReal(s string) bool {
	if s == "" || strings.TrimSpace(s) != s {
		return false
	}
	lower := strings.ToLower(s)
	switch lower {
	case "inf", "+inf", "-inf", "infinity", "+infinity", "-infinity", "nan", "+nan", "-nan":
		return true
	}
	if strings.ContainsAny(s, "_") {
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		// Rust str::parse::<f64> accepts overflow to ±Inf and underflow to ±0.0.
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange && (math.IsInf(f, 0) || f == 0) {
			return true
		}
		return false
	}
	return true
}

// parsePlistRFC3339Date mirrors Date::from_xml_format (RFC 3339 via `time` crate).
func parsePlistRFC3339Date(s string) bool {
	if len(s) < 20 {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return true
	}
	// Accept lowercase 't' or 'z' or space separator per RFC 3339 / `time` crate.
	buf := []byte(s)
	if buf[10] == 't' || buf[10] == ' ' {
		buf[10] = 'T'
	}
	if buf[len(buf)-1] == 'z' {
		buf[len(buf)-1] = 'Z'
	}
	_, err := time.Parse(time.RFC3339Nano, string(buf))
	return err == nil
}

func isUnicodeWhitespace(r rune) bool {
	return unicode.IsSpace(r)
}

func isASCIIWS(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

// parseXMLPlistVersion mirrors plist 1.10.0 stream/xml_reader.rs.
func parseXMLPlistVersion(data []byte) (string, bool, error) {
	if !utf8.Valid(data) {
		return "", false, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid UTF-8 in XML plist")}
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	xmlStarted := false
	sawPlist := false
	plistClosed := false
	sawRootValue := false
	rootIsDict := false
	foundVersion := false
	var versionVal string
	versionIsString := false

	type dictState struct {
		expectVal bool
		lastKey   string
		isRoot    bool
	}
	var stack []string
	var dicts []dictState

	finishValue := func(isString bool, strVal string) error {
		if len(dicts) == 0 || stack[len(stack)-1] != "dict" {
			return nil
		}
		d := &dicts[len(dicts)-1]
		if !d.expectVal {
			return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected <key> in <dict>")}
		}
		d.expectVal = false
		if d.isRoot && d.lastKey == "Version" {
			foundVersion = true
			versionIsString = isString
			versionVal = strVal
		}
		return nil
	}

	readScalarText := func(endName string) (string, error) {
		var sb strings.Builder
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unclosed XML element <%s>", endName)}
			}
			if err != nil {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
			}
			switch t := tok.(type) {
			case xml.CharData:
				sb.Write(t)
			case xml.EndElement:
				if t.Name.Local != endName {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("mismatched closing tag </%s>, expected </%s>", t.Name.Local, endName)}
				}
				return sb.String(), nil
			case xml.StartElement:
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected opening tag <%s> inside <%s>", t.Name.Local, endName)}
			case xml.Comment, xml.ProcInst, xml.Directive:
				// Match xml_reader.rs read_content: skip.
			}
		}
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			// Match xml_reader.rs:90-94: ReadResult::Eof marks xml_doc_started() = true,
			// so <plist/> and <plist></plist> fail instead of falling back to AsciiReader.
			xmlStarted = true
			break
		}
		if err != nil {
			return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
		}
		switch el := tok.(type) {
		case xml.ProcInst, xml.Directive:
			xmlStarted = true
			continue
		case xml.Comment:
			continue
		case xml.CharData:
			for _, r := range string(el) {
				if !isUnicodeWhitespace(r) {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected character data in XML plist")}
				}
			}
		case xml.StartElement:
			name := el.Name.Local
			if !sawPlist {
				if name != "plist" {
					// Match xml_reader.rs: allow bare plist value elements (e.g. <dict>...</dict>)
					// only if they are valid plist tags; unknown tags error before xmlStarted is set.
					switch name {
					case "dict", "array", "string", "key", "data", "date", "integer", "real", "true", "false":
						sawPlist = true
						stack = append(stack, "plist")
					default:
						return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unknown plist XML element <%s>", name)}
					}
				} else {
					sawPlist = true
					stack = append(stack, "plist")
					continue
				}
			}
			if plistClosed {
				return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected element <%s> after </plist>", name)}
			}
			if len(stack) > maxPlistDepth {
				return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("XML plist nesting exceeds maximum depth")}
			}
			parent := stack[len(stack)-1]
			if parent == "plist" {
				if sawRootValue {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("multiple root values inside <plist>")}
				}
				sawRootValue = true
				if name == "dict" {
					rootIsDict = true
				}
			} else if parent == "dict" {
				d := &dicts[len(dicts)-1]
				if name == "key" {
					if d.expectVal {
						return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected value after <key> %q, got <key>", d.lastKey)}
					}
					k, err := readScalarText("key")
					if err != nil {
						return "", xmlStarted, err
					}
					d.lastKey = k
					d.expectVal = true
					continue
				}
				if !d.expectVal {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected <key> in <dict>, got <%s>", name)}
				}
			} else if parent != "array" {
				return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected element <%s> inside <%s>", name, parent)}
			}

			switch name {
			case "dict":
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
				dicts = append(dicts, dictState{isRoot: parent == "plist"})
				stack = append(stack, "dict")
			case "array":
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
				stack = append(stack, "array")
			case "string":
				v, err := readScalarText("string")
				if err != nil {
					return "", xmlStarted, err
				}
				if err := finishValue(true, v); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "data":
				raw, err := readScalarText("data")
				if err != nil {
					return "", xmlStarted, err
				}
				var clean strings.Builder
				clean.Grow(len(raw))
				for i := 0; i < len(raw); i++ {
					if !isASCIIWS(raw[i]) {
						clean.WriteByte(raw[i])
					}
				}
				if _, err := base64.StdEncoding.DecodeString(clean.String()); err != nil {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid base64 in <data>: %w", err)}
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "date":
				raw, err := readScalarText("date")
				if err != nil {
					return "", xmlStarted, err
				}
				if !parsePlistRFC3339Date(raw) {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid date %q in <date>", raw)}
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "integer":
				raw, err := readScalarText("integer")
				if err != nil {
					return "", xmlStarted, err
				}
				if !parsePlistInteger(raw) {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid integer %q in <integer>", raw)}
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "real":
				raw, err := readScalarText("real")
				if err != nil {
					return "", xmlStarted, err
				}
				if !parsePlistReal(raw) {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid real %q in <real>", raw)}
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "true", "false":
				// Match xml_reader.rs: emit boolean on start tag and let any non-whitespace
				// text or child element before </true> or </false> fail.
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
				stack = append(stack, name)
			default:
				return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unknown plist XML element <%s>", name)}
			}
		case xml.EndElement:
			name := el.Name.Local
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected closing tag </%s>", name)}
			}
			if name == "dict" {
				d := dicts[len(dicts)-1]
				if d.expectVal {
					return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("missing value for <key> %q in <dict>", d.lastKey)}
				}
				dicts = dicts[:len(dicts)-1]
			} else if name == "plist" {
				plistClosed = true
			}
			stack = stack[:len(stack)-1]
		}
	}
	if !sawPlist || !sawRootValue || len(stack) > 1 || (len(stack) == 1 && stack[0] != "plist") {
		if !xmlStarted {
			return "", false, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("empty XML plist")}
		}
		return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("incomplete XML plist")}
	}
	if !plistClosed && len(stack) == 1 && stack[0] == "plist" && bytes.Contains(data, []byte("<plist")) {
		return "", xmlStarted, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unclosed <plist> element")}
	}
	if !rootIsDict {
		return "", xmlStarted, &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	if foundVersion && versionIsString {
		return versionVal, xmlStarted, nil
	}
	return "", xmlStarted, &SdkError{Kind: SdkErrMissingSdkVersion}
}

func readBEUint(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = (v << 8) | uint64(c)
	}
	return v
}

func parseBPListCount(data []byte, pos uint64, maxOffset uint64, lowNibble byte) (uint64, uint64, error) {
	if lowNibble < 0x0F {
		return uint64(lowNibble), pos + 1, nil
	}
	if pos+1 >= maxOffset {
		return 0, 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist length marker")}
	}
	// Match plist 1.10.0 binary_reader.rs read_object_len: masks low 2 bits of int marker byte.
	shift := data[pos+1] & 0x03
	byteLen := uint64(1) << shift
	start := pos + 2
	if byteLen > maxOffset-start {
		return 0, 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist length value")}
	}
	n := readBEUint(data[start : start+byteLen])
	if n > maxOffset {
		return 0, 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist length %d exceeds data section", n)}
	}
	return n, start + byteLen, nil
}

func decodeStrictUTF16BE(raw []byte) (string, error) {
	if len(raw)%2 != 0 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("odd UTF-16BE byte length")}
	}
	count := len(raw) / 2
	units := make([]uint16, count)
	for i := 0; i < count; i++ {
		units[i] = binary.BigEndian.Uint16(raw[i*2 : i*2+2])
	}
	var out strings.Builder
	out.Grow(len(raw))
	for i := 0; i < len(units); i++ {
		u := units[i]
		if utf16.IsSurrogate(rune(u)) {
			if u >= 0xD800 && u <= 0xDBFF {
				if i+1 >= len(units) {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unpaired UTF-16BE high surrogate")}
				}
				lo := units[i+1]
				if lo < 0xDC00 || lo > 0xDFFF {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unpaired UTF-16BE high surrogate")}
				}
				out.WriteRune(utf16.DecodeRune(rune(u), rune(lo)))
				i++
			} else {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unpaired UTF-16BE low surrogate")}
			}
		} else {
			out.WriteRune(rune(u))
		}
	}
	return out.String(), nil
}

// isValidBPListTrailerSize mirrors binary_reader.rs: matches 1 | 2 | 3 | 4 | 8.
func isValidBPListTrailerSize(s uint64) bool {
	return s == 1 || s == 2 || s == 3 || s == 4 || s == 8
}

// parseBinaryPlistVersion mirrors plist 1.10.0 stream/binary_reader.rs.
func parseBinaryPlistVersion(data []byte) (string, error) {
	if len(data) < 40 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist too short")}
	}
	dataLen := uint64(len(data))
	tableEnd := dataLen - 32
	trailer := data[tableEnd:]
	offsetIntSize := uint64(trailer[6])
	objectRefSize := uint64(trailer[7])
	numObjects := binary.BigEndian.Uint64(trailer[8:16])
	topObject := binary.BigEndian.Uint64(trailer[16:24])
	offsetTableOffset := binary.BigEndian.Uint64(trailer[24:32])

	if !isValidBPListTrailerSize(offsetIntSize) || !isValidBPListTrailerSize(objectRefSize) {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist trailer sizes")}
	}
	if offsetTableOffset < 8 || offsetTableOffset > tableEnd {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist offset table offset")}
	}
	if topObject >= numObjects {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist top object index")}
	}
	tableBytes := tableEnd - offsetTableOffset
	if numObjects > tableBytes/offsetIntSize {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist offset table")}
	}

	readOffset := func(idx uint64) (uint64, error) {
		if idx >= numObjects {
			return 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist object ref out of bounds")}
		}
		p := offsetTableOffset + idx*offsetIntSize
		off := readBEUint(data[p : p+offsetIntSize])
		// Documented safety departure: reject offsets pointing into the 8-byte "bplist00" header.
		if off < 8 || off >= tableEnd {
			return 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist object offset %d out of bounds", off)}
		}
		return off, nil
	}

	// Validate the entire offset table up front? No — wait: plist 1.10.0 only visits reachable
	// objects from topObject, while we still validate bounds of all reachable refs AND guard
	// unreachable garbage? Wait: review-pr168-9c90e38 says keep offset table bounds check.
	for i := uint64(0); i < numObjects; i++ {
		if _, err := readOffset(i); err != nil {
			return "", err
		}
	}

	const (
		stateUnvisited byte = 0
		stateVisiting  byte = 1
		stateValid     byte = 2
	)
	state := make(map[uint64]byte)
	strCache := make(map[uint64]string)
	isStrObj := make(map[uint64]bool)

	maxWork := uint64(100000)
	if dataLen*16 > maxWork {
		maxWork = dataLen * 16
	}
	var work uint64
	charge := func(n uint64) error {
		if n > maxWork || work > maxWork-n {
			return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist expansion limit exceeded")}
		}
		work += n
		return nil
	}

	// Date bounds match Rust SystemTime::checked_add/checked_sub around plist epoch 2001-01-01.
	const plistEpochUnixSecs = 978307200.0

	var validateObj func(idx uint64, depth int) error
	validateObj = func(idx uint64, depth int) error {
		if depth > maxPlistDepth {
			return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist nesting exceeds maximum depth")}
		}
		switch state[idx] {
		case stateValid:
			return nil
		case stateVisiting:
			return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist contains cycle at object %d", idx)}
		}
		if err := charge(1); err != nil {
			return err
		}
		off, err := readOffset(idx)
		if err != nil {
			return err
		}
		state[idx] = stateVisiting
		marker := data[off]
		high := marker & 0xF0
		low := marker & 0x0F

		switch high {
		case 0x00:
			// plist 1.10.0 binary_reader.rs: 0x00 (null) and 0x0F (fill) are unimplemented errors!
			if low != 0x08 && low != 0x09 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unsupported bplist marker 0x%02x", marker)}
			}
		case 0x10:
			if low > 4 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist int size 0x%02x", marker)}
			}
			nBytes := uint64(1) << low
			if nBytes > tableEnd-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist integer")}
			}
			if low == 4 {
				// 16-byte signed big-endian i128 must fit in u64 (upper 64 bits == 0).
				hi64 := binary.BigEndian.Uint64(data[off+1 : off+9])
				if hi64 != 0 {
					return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist integer out of range")}
				}
			}
		case 0x20:
			if low != 2 && low != 3 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist real size 0x%02x", marker)}
			}
			nBytes := uint64(1) << low
			if nBytes > tableEnd-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist real")}
			}
		case 0x30:
			if low != 3 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist date marker 0x%02x", marker)}
			}
			if 8 > tableEnd-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist date")}
			}
			secs := math.Float64frombits(binary.BigEndian.Uint64(data[off+1 : off+9]))
			if math.IsNaN(secs) || math.IsInf(secs, 0) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("infinite or NaN bplist date")}
			}
			// Guard against huge timestamps overflowing Go/Rust SystemTime (approx u64 seconds).
			abs := math.Abs(secs)
			if abs+plistEpochUnixSecs > float64(math.MaxInt64) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist date out of range")}
			}
		case 0x40:
			count, bodyStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > tableEnd-bodyStart {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist data")}
			}
		case 0x50:
			count, bodyStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > tableEnd-bodyStart {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist ASCII string")}
			}
			raw := data[bodyStart : bodyStart+count]
			if !utf8.Valid(raw) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid UTF-8 in bplist string")}
			}
			strCache[idx] = string(raw)
			isStrObj[idx] = true
		case 0x60:
			count, bodyStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > (tableEnd-bodyStart)/2 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist UTF-16 string")}
			}
			s, err := decodeStrictUTF16BE(data[bodyStart : bodyStart+count*2])
			if err != nil {
				return err
			}
			strCache[idx] = s
			isStrObj[idx] = true
		case 0x80:
			if low >= 8 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist uid marker 0x%02x", marker)}
			}
			nBytes := uint64(low) + 1
			if nBytes > tableEnd-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist uid")}
			}
		case 0xA0:
			count, refsStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > (tableEnd-refsStart)/objectRefSize {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist array refs")}
			}
			if err := charge(count); err != nil {
				return err
			}
			for i := uint64(0); i < count; i++ {
				rp := refsStart + i*objectRefSize
				ref := readBEUint(data[rp : rp+objectRefSize])
				if err := validateObj(ref, depth+1); err != nil {
					return err
				}
			}
		case 0xD0:
			count, refsStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > (tableEnd-refsStart)/(2*objectRefSize) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist dict refs")}
			}
			if err := charge(count * 2); err != nil {
				return err
			}
			for i := uint64(0); i < count; i++ {
				kp := refsStart + i*objectRefSize
				vp := refsStart + (count+i)*objectRefSize
				kRef := readBEUint(data[kp : kp+objectRefSize])
				vRef := readBEUint(data[vp : vp+objectRefSize])
				if err := validateObj(kRef, depth+1); err != nil {
					return err
				}
				if !isStrObj[kRef] {
					return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist dict key is not a string")}
				}
				if err := validateObj(vRef, depth+1); err != nil {
					return err
				}
			}
		default:
			return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unknown bplist marker 0x%02x", marker)}
		}
		state[idx] = stateValid
		return nil
	}

	if err := validateObj(topObject, 0); err != nil {
		return "", err
	}
	topOff, err := readOffset(topObject)
	if err != nil {
		return "", err
	}
	topMarker := data[topOff]
	if topMarker&0xF0 != 0xD0 {
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	count, refsStart, err := parseBPListCount(data, topOff, tableEnd, topMarker&0x0F)
	if err != nil {
		return "", err
	}
	found := false
	var versionValRef uint64
	for i := uint64(0); i < count; i++ {
		kp := refsStart + i*objectRefSize
		vp := refsStart + (count+i)*objectRefSize
		kRef := readBEUint(data[kp : kp+objectRefSize])
		vRef := readBEUint(data[vp : vp+objectRefSize])
		if strCache[kRef] == "Version" {
			found = true
			versionValRef = vRef
		}
	}
	if !found || !isStrObj[versionValRef] {
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	return strCache[versionValRef], nil
}

// nextStepUnicodeMapping mirrors map_next_step_to_unicode in plist 1.10.0 stream/ascii_reader.rs.
var nextStepUnicodeMapping = [128]rune{
	0x00A0, 0x00C0, 0x00C1, 0x00C2, 0x00C3, 0x00C4, 0x00C5, 0x00C7,
	0x00C8, 0x00C9, 0x00CA, 0x00CB, 0x00CC, 0x00CD, 0x00CE, 0x00CF,
	0x00D0, 0x00D1, 0x00D2, 0x00D3, 0x00D4, 0x00D5, 0x00D6, 0x00D9,
	0x00DA, 0x00DB, 0x00DC, 0x00DD, 0x00DE, 0x00B5, 0x00D7, 0x00F7,
	0x00A9, 0x00A1, 0x00A2, 0x00A3, 0x2044, 0x00A5, 0x0192, 0x00A7,
	0x00A4, 0x2019, 0x201C, 0x00AB, 0x2039, 0x203A, 0xFB01, 0xFB02,
	0x00AE, 0x2013, 0x2020, 0x2021, 0x00B7, 0x00A6, 0x00B6, 0x2022,
	0x201A, 0x201E, 0x201D, 0x00BB, 0x2026, 0x2030, 0x00AC, 0x00BF,
	0x00B9, 0x02CB, 0x00B4, 0x02C6, 0x02DC, 0x00AF, 0x02D8, 0x02D9,
	0x00A8, 0x00B2, 0x02DA, 0x00B8, 0x00B3, 0x02DD, 0x02DB, 0x02C7,
	0x2014, 0x00B1, 0x00BC, 0x00BD, 0x00BE, 0x00E0, 0x00E1, 0x00E2,
	0x00E3, 0x00E4, 0x00E5, 0x00E7, 0x00E8, 0x00E9, 0x00EA, 0x00EB,
	0x00EC, 0x00C6, 0x00ED, 0x00AA, 0x00EE, 0x00EF, 0x00F0, 0x00F1,
	0x0141, 0x00D8, 0x0152, 0x00BA, 0x00F2, 0x00F3, 0x00F4, 0x00F5,
	0x00F6, 0x00E6, 0x00F9, 0x00FA, 0x00FB, 0x0131, 0x00FC, 0x00FD,
	0x0142, 0x00F8, 0x0153, 0x00DF, 0x00FE, 0x00FF, 0xFFFD, 0xFFFD,
}

func mapNextStepToUnicode(r rune) rune {
	if r < 128 || r > 0xff {
		return r
	}
	return nextStepUnicodeMapping[r-128]
}

// asciiReader mirrors plist 1.10.0 stream/ascii_reader.rs line-for-line.
type asciiReader struct {
	src     []byte
	pos     int
	hasCurr bool
	curr    byte
	hasPeek bool
	peek    byte
	started bool
}

type asciiEventKind uint8

const (
	asciiEvStartArray asciiEventKind = iota
	asciiEvStartDict
	asciiEvEndCollection
	asciiEvString
	asciiEvInteger
)

type asciiEvent struct {
	kind asciiEventKind
	str  string
}

func (r *asciiReader) readOne() (byte, bool) {
	if r.pos >= len(r.src) {
		return 0, false
	}
	b := r.src[r.pos]
	r.pos++
	return b, true
}

func (r *asciiReader) advance() (byte, bool) {
	r.curr, r.hasCurr = r.peek, r.hasPeek
	r.peek, r.hasPeek = r.readOne()
	if !r.started {
		r.started = true
		r.curr, r.hasCurr = r.peek, r.hasPeek
		r.peek, r.hasPeek = r.readOne()
	}
	return r.curr, r.hasCurr
}

func (r *asciiReader) advanceQuoted() (byte, error) {
	b, ok := r.advance()
	if !ok {
		return 0, fmt.Errorf("unclosed ASCII plist string")
	}
	return b, nil
}

func (r *asciiReader) readUTF16CodeUnit() (uint16, error) {
	var hex [4]byte
	for i := 0; i < 4; i++ {
		b, err := r.advanceQuoted()
		if err != nil {
			return 0, err
		}
		hex[i] = b
	}
	v, err := strconv.ParseUint(string(hex[:]), 16, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid UTF-16 escape in ASCII plist")
	}
	return uint16(v), nil
}

func (r *asciiReader) readUTF16Escape() (string, error) {
	u0, err := r.readUTF16CodeUnit()
	if err != nil {
		return "", err
	}
	if u0 >= 0xD800 && u0 <= 0xDFFF {
		b, err := r.advanceQuoted()
		if err != nil {
			return "", err
		}
		if b != '\\' || !r.hasPeek || (r.peek != 'u' && r.peek != 'U') {
			return "", fmt.Errorf("invalid UTF-16 surrogate in ASCII plist")
		}
		if _, err := r.advanceQuoted(); err != nil {
			return "", err
		}
		u1, err := r.readUTF16CodeUnit()
		if err != nil {
			return "", err
		}
		if u0 >= 0xDC00 || u1 < 0xDC00 || u1 > 0xDFFF {
			return "", fmt.Errorf("invalid UTF-16 surrogate pair in ASCII plist")
		}
		return string(utf16.DecodeRune(rune(u0), rune(u1))), nil
	}
	return string(rune(u0)), nil
}

func (r *asciiReader) readQuotedString(quote byte) (asciiEvent, error) {
	var acc strings.Builder
	for {
		c, err := r.advanceQuoted()
		if err != nil {
			return asciiEvent{}, err
		}
		if c == quote {
			return asciiEvent{kind: asciiEvString, str: acc.String()}, nil
		}
		if c == '\\' {
			esc, err := r.advanceQuoted()
			if err != nil {
				return asciiEvent{}, err
			}
			switch esc {
			case '\\', '"':
				acc.WriteByte(esc)
			case 'a':
				acc.WriteByte('\a')
			case 'b':
				acc.WriteByte('\b')
			case 'f':
				acc.WriteByte('\f')
			case 'n':
				acc.WriteByte('\n')
			case 'r':
				acc.WriteByte('\r')
			case 't':
				acc.WriteByte('\t')
			case 'v':
				acc.WriteByte('\v')
			case 'U':
				s, err := r.readUTF16Escape()
				if err != nil {
					return asciiEvent{}, err
				}
				acc.WriteString(s)
			case '0', '1', '2', '3', '4', '5', '6', '7':
				b1, err := r.advanceQuoted()
				if err != nil {
					return asciiEvent{}, err
				}
				b2, err := r.advanceQuoted()
				if err != nil {
					return asciiEvent{}, err
				}
				oct := string([]byte{esc, b1, b2})
				val, err := strconv.ParseUint(oct, 8, 16)
				if err != nil || !utf8.ValidRune(rune(val)) {
					return asciiEvent{}, fmt.Errorf("invalid octal escape in ASCII plist")
				}
				acc.WriteRune(mapNextStepToUnicode(rune(val)))
			default:
				return asciiEvent{}, fmt.Errorf("invalid escape sequence in ASCII plist")
			}
		} else {
			// Match ascii_reader.rs: `c as char` (Latin-1 byte to Unicode scalar).
			acc.WriteRune(rune(c))
		}
	}
}

func (r *asciiReader) readUnquotedString(first byte) (asciiEvent, error) {
	acc := []byte{first}
	// Exact delimiters from plist 1.10.0 ascii_reader.rs:88-93.
	for r.hasPeek {
		c := r.peek
		if c == ' ' || c == ')' || c == '\r' || c == '\t' || c == ';' || c == ',' {
			break
		}
		b, ok := r.advance()
		if !ok {
			return asciiEvent{}, fmt.Errorf("unclosed ASCII plist string")
		}
		acc = append(acc, b)
	}
	if !utf8.Valid(acc) {
		return asciiEvent{}, fmt.Errorf("invalid UTF-8 in ASCII plist")
	}
	s := string(acc)
	if parsePlistInteger(s) {
		return asciiEvent{kind: asciiEvInteger, str: s}, nil
	}
	return asciiEvent{kind: asciiEvString, str: s}, nil
}

func (r *asciiReader) readLineComment() {
	for r.hasPeek && r.peek != '\n' {
		r.advance()
	}
}

func (r *asciiReader) readBlockComment() error {
	var last byte = ' '
	for {
		if last == '*' {
			c, ok := r.advance()
			if ok && c == '/' {
				return nil
			}
			if !ok {
				return fmt.Errorf("incomplete ASCII plist comment")
			}
			last = c
			continue
		}
		c, ok := r.advance()
		if !ok {
			return fmt.Errorf("incomplete ASCII plist comment")
		}
		last = c
	}
}

func (r *asciiReader) nextEvent() (asciiEvent, bool, error) {
	for {
		c, ok := r.advance()
		if !ok {
			return asciiEvent{}, false, nil
		}
		switch c {
		case '(':
			return asciiEvent{kind: asciiEvStartArray}, true, nil
		case '{':
			return asciiEvent{kind: asciiEvStartDict}, true, nil
		case ')', '}':
			return asciiEvent{kind: asciiEvEndCollection}, true, nil
		case '\'', '"':
			ev, err := r.readQuotedString(c)
			return ev, true, err
		case '/':
			if !r.hasPeek {
				return asciiEvent{}, false, fmt.Errorf("incomplete ASCII plist comment")
			}
			switch r.peek {
			case '/':
				r.readLineComment()
			case '*':
				if err := r.readBlockComment(); err != nil {
					return asciiEvent{}, false, err
				}
			default:
				ev, err := r.readUnquotedString(r.peek)
				return ev, true, err
			}
		case ',', ';', '=', ' ', '\r', '\t', '\n':
			// Consumed without emitting an event.
		default:
			ev, err := r.readUnquotedString(c)
			return ev, true, err
		}
	}
}

// parseOpenStepPlistVersion mirrors plist 1.10.0 AsciiReader + Value::from_events (Builder).
func parseOpenStepPlistVersion(data []byte) (string, error) {
	r := asciiReader{src: data}
	type frame struct {
		isDict    bool
		expectVal bool
		lastKey   string
		isRoot    bool
	}
	var stack []frame
	sawRoot := false
	rootIsDict := false
	foundVersion := false
	versionIsStr := false
	var versionVal string

	recordScalar := func(isStr bool, str string) error {
		if len(stack) == 0 {
			if sawRoot {
				// Match plist 1.10.0 value.rs Builder::write_value: ExpectedEndOfEventStream.
				return fmt.Errorf("expected end of ASCII plist event stream")
			}
			sawRoot = true
			return nil
		}
		top := &stack[len(stack)-1]
		if !top.isDict {
			return nil
		}
		if !top.expectVal {
			if !isStr {
				return fmt.Errorf("expected dictionary key string in ASCII plist")
			}
			top.lastKey = str
			top.expectVal = true
			return nil
		}
		top.expectVal = false
		if top.isRoot && top.lastKey == "Version" {
			foundVersion = true
			versionIsStr = isStr
			versionVal = str
		}
		return nil
	}

	for {
		ev, ok, err := r.nextEvent()
		if err != nil {
			return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
		}
		if !ok {
			break
		}
		switch ev.kind {
		case asciiEvStartArray, asciiEvStartDict:
			isDict := ev.kind == asciiEvStartDict
			if len(stack) > maxPlistDepth {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("ASCII plist nesting exceeds maximum depth")}
			}
			isRoot := false
			if len(stack) == 0 {
				if sawRoot {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected end of ASCII plist event stream")}
				}
				sawRoot = true
				rootIsDict = isDict
				isRoot = true
			} else {
				top := &stack[len(stack)-1]
				if top.isDict {
					if !top.expectVal {
						return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected dictionary key string in ASCII plist")}
					}
					top.expectVal = false
					if top.isRoot && top.lastKey == "Version" {
						foundVersion = true
						versionIsStr = false
					}
				}
			}
			stack = append(stack, frame{isDict: isDict, isRoot: isRoot})
		case asciiEvEndCollection:
			if len(stack) == 0 {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected collection end in ASCII plist")}
			}
			top := stack[len(stack)-1]
			if top.isDict && top.expectVal {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected dictionary value in ASCII plist")}
			}
			stack = stack[:len(stack)-1]
		case asciiEvString:
			if err := recordScalar(true, ev.str); err != nil {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
			}
		case asciiEvInteger:
			if err := recordScalar(false, ""); err != nil {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
			}
		}
	}
	if !sawRoot || len(stack) != 0 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("incomplete ASCII plist")}
	}
	if !rootIsDict || !foundVersion || !versionIsStr {
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	return versionVal, nil
}

// ValidateSDK mirrors Target::validate_sdk using runner and reading SDKSettings.plist.
func (t Target) ValidateSDK(runner util.Runner) error {
	return t.ValidateSDKWithReader(runner, os.ReadFile)
}

// ValidateSDKWithReader mirrors Target::validate_sdk with an injectable plist file reader.
func (t Target) ValidateSDKWithReader(runner util.Runner, readFile func(string) ([]byte, error)) error {
	if t.SDK != "iphonesimulator" {
		return nil
	}
	devDir, err := deps.XcodeDeveloperDir(runner)
	if err != nil {
		return &SdkError{Kind: SdkErrXcodePath, Cause: err}
	}
	sdkSettingsPath := filepath.Join(
		devDir,
		"Platforms/iPhoneSimulator.platform/Developer/SDKs/iPhoneSimulator.sdk/SDKSettings.plist",
	)
	data, err := readFile(sdkSettingsPath)
	if err != nil {
		return &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
	}
	version, err := ParseSDKSettingsVersion(data)
	if err != nil {
		return err
	}

	rtCmd := util.Cmd(util.AddEnv(nil), "xcrun", "simctl", "list", "runtimes", "--json")
	rtCmd.Stdout = util.Capture
	rtCmd.Stderr = util.Capture
	out, err := util.RunCommand(runner, rtCmd)
	if err != nil {
		return &SdkError{
			Kind:    SdkErrIO,
			Context: "failed to list installed runtimes with `xcrun simctl list runtimes --json`",
			Cause:   err,
		}
	}
	runtimes, err := decodeStrictSimctlRuntimes(out.Stdout)
	if err != nil {
		return &SdkError{Kind: SdkErrParseRuntimes, Cause: err}
	}

	// Upstream quirk preserved: lexicographic string comparison `runtime.version >= version`.
	found := false
	var available []string
	for _, rt := range runtimes {
		if rt.IsAvailable {
			available = append(available, rt.Version)
		}
		if (rt.Version == version || rt.Version >= version) && rt.IsAvailable {
			found = true
		}
	}
	if !found {
		slog.Debug("installed runtimes", "versions", strings.Join(available, ", "))
		return &SdkError{Kind: SdkErrNotInstalled, Version: version}
	}
	return nil
}

func intelSimDestination(runner util.Runner, workspacePath, scheme string) (string, error) {
	destinations, err := ListDestinations(runner, workspacePath, scheme)
	if err != nil {
		return "", err
	}
	var best *Destination
	for i := range destinations {
		d := &destinations[i]
		if d.Platform == nil || *d.Platform != "iOS Simulator" {
			continue
		}
		if best == nil {
			best = d
			continue
		}
		curOS := ""
		if d.OS != nil {
			curOS = *d.OS
		}
		bestOS := ""
		if best.OS != nil {
			bestOS = *best.OS
		}
		if curOS >= bestOS {
			best = d
		}
	}
	name := "iPhone 13"
	if best != nil && best.Name != nil {
		name = *best.Name
	}
	return fmt.Sprintf("platform=iOS Simulator,name=%s", name), nil
}

// BuildArgs builds the xcodebuild arguments for Target.Build (pure helper for testing).
func (t Target) BuildArgs(targetDevice *device.Device, cfg *config.Config, profile cm.Profile, buildCfg BuildConfig, goarch string, simDest string) []string {
	args := buildCfg.xcodebuildOptions.args()
	if t.IsMacOS() {
		args = append(args, "-arch", t.Arch)
	}
	var destination string
	if targetDevice != nil {
		destination = fmt.Sprintf("id=%s", targetDevice.ID())
	} else if goarch == "amd64" && t.SDK == "iphonesimulator" {
		destination = simDest
	}
	if destination != "" {
		args = append(args, "-destination", destination)
	}
	if goarch == "amd64" && t.SDK == "iphonesimulator" {
		// On Intel we must force ARCHS when targeting the simulator.
		args = append(args, "ARCHS=x86_64")
	}
	args = append(args,
		"-scheme", cfg.Scheme(),
		"-workspace", cfg.WorkspacePath(),
		"-sdk", t.SDK,
		"-configuration", profile.String(),
		"build",
	)
	return args
}

// Build mirrors Target::build using runner.
func (t Target) Build(runner util.Runner, targetDevice *device.Device, cfg *config.Config, env *cm.Env, _ cm.NoiseLevel, profile cm.Profile, buildCfg BuildConfig, goarch string) error {
	return t.BuildWithReader(runner, os.ReadFile, targetDevice, cfg, env, profile, buildCfg, goarch)
}

// BuildWithReader mirrors Target::build with an injectable SDKSettings.plist reader.
func (t Target) BuildWithReader(runner util.Runner, readFile func(string) ([]byte, error), targetDevice *device.Device, cfg *config.Config, env *cm.Env, profile cm.Profile, buildCfg BuildConfig, goarch string) error {
	if err := t.ValidateSDKWithReader(runner, readFile); err != nil {
		return &BuildError{SdkErr: err.(*SdkError)}
	}
	simDest := ""
	if targetDevice == nil && goarch == "amd64" && t.SDK == "iphonesimulator" {
		dest, err := intelSimDestination(runner, cfg.WorkspacePath(), cfg.Scheme())
		if err != nil {
			return &BuildError{Context: "failed to list simulator destinations", Cause: err}
		}
		simDest = dest
	}
	args := t.BuildArgs(targetDevice, cfg, profile, buildCfg, goarch, simDest)
	// Match duct::cmd("xcodebuild", []).full_env(env.explicit_env()).env("FORCE_COLOR", "--force-color").before_spawn(...).dup_stdio():
	//   - inner full_env overwrites outer FORCE_COLOR, so FORCE_COLOR is NOT set;
	//   - args go in BeforeSpawn so checked ExitError never prints credentials or workspace path.
	cmd := util.Cmd(util.FullEnv(env.ExplicitEnv()), "xcodebuild").BeforeSpawn(args...).DupStdio()
	if exec, ok := runner.(util.Executor); ok {
		h, err := exec.Start(cmd)
		if err != nil {
			return &BuildError{Context: "failed to execute xcodebuild", Cause: err}
		}
		if _, err := h.Wait(); err != nil {
			return &BuildError{Context: "failed to build with xcodebuild", Cause: err}
		}
		return nil
	}
	if _, err := util.RunCommand(runner, cmd); err != nil {
		return &BuildError{Context: "failed to build with xcodebuild", Cause: err}
	}
	return nil
}

// ArchiveArgs builds the xcodebuild arguments for Target.Archive (pure helper for testing).
func (t Target) ArchiveArgs(cfg *config.Config, noiseLevel cm.NoiseLevel, profile cm.Profile, archiveCfg ArchiveConfig, goarch string, simDest string) []string {
	args := archiveCfg.xcodebuildOptions.args()
	if v, ok := verbosity(noiseLevel); ok {
		args = append(args, v)
	}
	if t.IsMacOS() {
		args = append(args, "-arch", t.Arch)
	}
	if goarch == "amd64" && t.SDK == "iphonesimulator" {
		args = append(args, "-destination", simDest, "ARCHS=x86_64")
	}
	archivePath := filepath.Join(cfg.ArchiveDir(), cfg.Scheme())
	args = append(args,
		"-scheme", cfg.Scheme(),
		"-workspace", cfg.WorkspacePath(),
		"-sdk", t.SDK,
		"-configuration", profile.String(),
		"-allowProvisioningUpdates",
		"archive",
		"-archivePath", archivePath,
	)
	return args
}

// Archive mirrors Target::archive using runner.
func (t Target) Archive(runner util.Runner, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, profile cm.Profile, newVersion *string, archiveCfg ArchiveConfig, goarch string) error {
	return t.ArchiveWithReader(runner, os.ReadFile, cfg, env, noiseLevel, profile, newVersion, archiveCfg, goarch)
}

// ArchiveWithReader mirrors Target::archive with an injectable SDKSettings.plist reader.
func (t Target) ArchiveWithReader(runner util.Runner, readFile func(string) ([]byte, error), cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, profile cm.Profile, newVersion *string, archiveCfg ArchiveConfig, goarch string) error {
	if err := t.ValidateSDKWithReader(runner, readFile); err != nil {
		return &ArchiveError{Kind: ArchiveErrSdk, SdkErr: err.(*SdkError)}
	}
	if newVersion != nil {
		agvCmd := util.Cmd(util.AddEnv(nil), "xcrun", "agvtool", "new-version", "-all", *newVersion).DupStdio()
		agvCmd.Dir = cfg.ProjectDir()
		_, err := util.RunCommand(runner, agvCmd)
		if err != nil {
			return &ArchiveError{Kind: ArchiveErrSetVersionFailed, Cause: err}
		}
	}
	simDest := ""
	if goarch == "amd64" && t.SDK == "iphonesimulator" {
		dest, err := intelSimDestination(runner, cfg.WorkspacePath(), cfg.Scheme())
		if err != nil {
			return &ArchiveError{Kind: ArchiveErrArchiveFailed, Cause: err}
		}
		simDest = dest
	}
	args := t.ArchiveArgs(cfg, noiseLevel, profile, archiveCfg, goarch, simDest)
	archCmd := util.Cmd(util.FullEnv(env.ExplicitEnv()), "xcodebuild").BeforeSpawn(args...).DupStdio()
	if exec, ok := runner.(util.Executor); ok {
		h, err := exec.Start(archCmd)
		if err != nil {
			return &ArchiveError{Kind: ArchiveErrArchiveFailed, Cause: err}
		}
		if _, err := h.Wait(); err != nil {
			return &ArchiveError{Kind: ArchiveErrArchiveFailed, Cause: err}
		}
		return nil
	}
	if _, err := util.RunCommand(runner, archCmd); err != nil {
		return &ArchiveError{Kind: ArchiveErrArchiveFailed, Cause: err}
	}
	return nil
}

// ExportArgs builds the xcodebuild arguments for Target.Export (pure helper for testing).
func (t Target) ExportArgs(cfg *config.Config, noiseLevel cm.NoiseLevel, exportCfg ExportConfig) []string {
	args := exportCfg.xcodebuildOptions.args()
	if v, ok := verbosity(noiseLevel); ok {
		args = append(args, v)
	}
	// Super fun discrepancy in expectation of `-archivePath` value: `.xcarchive` is required here.
	archivePath := filepath.Join(cfg.ArchiveDir(), cfg.Scheme()+".xcarchive")
	args = append(args,
		"-exportArchive",
		"-archivePath", archivePath,
		"-exportOptionsPlist", cfg.ExportPlistPath(),
		"-exportPath", cfg.ExportDir(),
	)
	return args
}

// Export mirrors Target::export using runner.
func (t Target) Export(runner util.Runner, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, exportCfg ExportConfig) error {
	args := t.ExportArgs(cfg, noiseLevel, exportCfg)
	expCmd := util.Cmd(util.FullEnv(env.ExplicitEnv()), "xcodebuild").BeforeSpawn(args...).DupStdio()
	if exec, ok := runner.(util.Executor); ok {
		h, err := exec.Start(expCmd)
		if err != nil {
			return &ExportError{Cause: err}
		}
		if _, err := h.Wait(); err != nil {
			return &ExportError{Cause: err}
		}
		return nil
	}
	if _, err := util.RunCommand(runner, expCmd); err != nil {
		return &ExportError{Cause: err}
	}
	return nil
}
