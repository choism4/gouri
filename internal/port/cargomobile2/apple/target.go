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
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/systemprofile"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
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
		if seenRoot[key] {
			return nil, fmt.Errorf("duplicate field `%s`", key)
		}
		seenRoot[key] = true
		if key != "runtimes" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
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
		if seen[key] {
			return simctlRuntime{}, fmt.Errorf("duplicate field `%s`", key)
		}
		seen[key] = true
		switch key {
		case "isAvailable":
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
// from XML, binary (bplist00), or OpenStep SDKSettings.plist bytes without cgo or external tools.
// Parses and validates the complete plist before checking for a root dictionary and "Version" string.
func ParseSDKSettingsVersion(data []byte) (string, error) {
	if bytes.HasPrefix(data, []byte("bplist00")) {
		return parseBinaryPlistVersion(data)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("empty plist")}
	}
	if trimmed[0] == '{' || trimmed[0] == '(' || trimmed[0] == '"' || trimmed[0] == '\'' || trimmed[0] == '/' || isOpenStepDataPrefix(trimmed) {
		return parseOpenStepPlistVersion(trimmed)
	}
	return parseXMLPlistVersion(data)
}

func isOpenStepDataPrefix(b []byte) bool {
	if len(b) < 2 || b[0] != '<' {
		return false
	}
	if b[1] == '?' || b[1] == '!' || b[1] == '/' {
		return false
	}
	// If it looks like an XML tag such as <plist> or <dict>, route to XML parser.
	for i := 1; i < len(b); i++ {
		c := b[i]
		if c == '>' {
			return true
		}
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') || c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			continue
		}
		return false
	}
	return false
}

const maxPlistDepth = 512

func parseXMLPlistVersion(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []string
	sawPlist := false
	plistClosed := false
	sawRootValue := false
	rootIsDict := false
	foundVersion := false
	var versionVal string
	versionIsString := false

	// Track per-dict state on the stack for root validation and odd key/value pairs.
	type dictState struct {
		expectVal bool
		lastKey   string
		isRoot    bool
	}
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

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
		}
		switch el := tok.(type) {
		case xml.ProcInst, xml.Directive, xml.Comment:
			continue
		case xml.CharData:
			if len(bytes.TrimSpace(el)) > 0 {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected character data %q", string(bytes.TrimSpace(el)))}
			}
		case xml.StartElement:
			name := el.Name.Local
			if !sawPlist {
				if name != "plist" {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected <plist> root element, got <%s>", name)}
				}
				sawPlist = true
				stack = append(stack, "plist")
				continue
			}
			if plistClosed {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected element <%s> after </plist>", name)}
			}
			if len(stack) > maxPlistDepth {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("XML plist nesting exceeds maximum depth")}
			}
			parent := stack[len(stack)-1]
			if parent == "plist" {
				if sawRootValue {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("multiple root values inside <plist>")}
				}
				sawRootValue = true
				if name == "dict" {
					rootIsDict = true
				}
			} else if parent == "dict" {
				d := &dicts[len(dicts)-1]
				if name == "key" {
					if d.expectVal {
						return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected value after <key> %q, got <key>", d.lastKey)}
					}
					var k string
					if err := dec.DecodeElement(&k, &el); err != nil {
						return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
					}
					d.lastKey = k
					d.expectVal = true
					continue
				}
				if !d.expectVal {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("expected <key> in <dict>, got <%s>", name)}
				}
			} else if parent != "array" {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected element <%s> inside <%s>", name, parent)}
			}

			switch name {
			case "dict":
				if err := finishValue(false, ""); err != nil {
					return "", err
				}
				isRoot := parent == "plist"
				dicts = append(dicts, dictState{isRoot: isRoot})
				stack = append(stack, "dict")
			case "array":
				if err := finishValue(false, ""); err != nil {
					return "", err
				}
				stack = append(stack, "array")
			case "string":
				var v string
				if err := dec.DecodeElement(&v, &el); err != nil {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
				}
				if err := finishValue(true, v); err != nil {
					return "", err
				}
			case "integer", "real", "data", "date":
				var raw string
				if err := dec.DecodeElement(&raw, &el); err != nil {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
				}
				if err := finishValue(false, ""); err != nil {
					return "", err
				}
			case "true", "false":
				var empty string
				if err := dec.DecodeElement(&empty, &el); err != nil {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
				}
				if strings.TrimSpace(empty) != "" {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected text inside <%s/>", name)}
				}
				if err := finishValue(false, ""); err != nil {
					return "", err
				}
			default:
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unknown plist XML element <%s>", name)}
			}
		case xml.EndElement:
			name := el.Name.Local
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("unexpected closing tag </%s>", name)}
			}
			if name == "dict" {
				d := dicts[len(dicts)-1]
				if d.expectVal {
					return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("missing value for <key> %q in <dict>", d.lastKey)}
				}
				dicts = dicts[:len(dicts)-1]
			} else if name == "plist" {
				plistClosed = true
			}
			stack = stack[:len(stack)-1]
		}
	}
	if !sawPlist || !plistClosed || !sawRootValue {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("incomplete XML plist")}
	}
	if !rootIsDict {
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	if foundVersion && versionIsString {
		return versionVal, nil
	}
	return "", &SdkError{Kind: SdkErrMissingSdkVersion}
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
	intMarker := data[pos+1]
	if intMarker&0xF0 != 0x10 {
		return 0, 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist length int marker 0x%02x", intMarker)}
	}
	shift := intMarker & 0x0F
	if shift > 3 {
		return 0, 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist length int size too large")}
	}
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

	if offsetIntSize < 1 || offsetIntSize > 8 || objectRefSize < 1 || objectRefSize > 8 {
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
		// Reject offsets pointing into the 8-byte "bplist00" header or past the data section.
		if off < 8 || off >= offsetTableOffset {
			return 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist object offset %d out of bounds", off)}
		}
		return off, nil
	}

	// Validate the entire offset table up front.
	for i := uint64(0); i < numObjects; i++ {
		if _, err := readOffset(i); err != nil {
			return "", err
		}
	}

	// Memoized validation state prevents exponential DAG traversal and catches cycles.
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
			// null (0x00), false (0x08), true (0x09), fill (0x0F)
			if low != 0x00 && low != 0x08 && low != 0x09 && low != 0x0F {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist simple marker 0x%02x", marker)}
			}
		case 0x10:
			if low > 4 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist int size 0x%02x", marker)}
			}
			nBytes := uint64(1) << low
			if nBytes > offsetTableOffset-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist integer")}
			}
		case 0x20:
			if low != 2 && low != 3 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist real size 0x%02x", marker)}
			}
			nBytes := uint64(1) << low
			if nBytes > offsetTableOffset-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist real")}
			}
		case 0x30:
			if low != 3 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist date marker 0x%02x", marker)}
			}
			if 8 > offsetTableOffset-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist date")}
			}
		case 0x40:
			count, bodyStart, err := parseBPListCount(data, off, offsetTableOffset, low)
			if err != nil {
				return err
			}
			if count > offsetTableOffset-bodyStart {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist data")}
			}
		case 0x50:
			count, bodyStart, err := parseBPListCount(data, off, offsetTableOffset, low)
			if err != nil {
				return err
			}
			if count > offsetTableOffset-bodyStart {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist ASCII string")}
			}
			raw := data[bodyStart : bodyStart+count]
			if !utf8.Valid(raw) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid UTF-8 in bplist string")}
			}
			strCache[idx] = string(raw)
			isStrObj[idx] = true
		case 0x60:
			count, bodyStart, err := parseBPListCount(data, off, offsetTableOffset, low)
			if err != nil {
				return err
			}
			if count > (offsetTableOffset-bodyStart)/2 {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist UTF-16 string")}
			}
			s, err := decodeStrictUTF16BE(data[bodyStart : bodyStart+count*2])
			if err != nil {
				return err
			}
			strCache[idx] = s
			isStrObj[idx] = true
		case 0x80:
			nBytes := uint64(low) + 1
			if nBytes > offsetTableOffset-(off+1) {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist uid")}
			}
		case 0xA0, 0xC0:
			count, refsStart, err := parseBPListCount(data, off, offsetTableOffset, low)
			if err != nil {
				return err
			}
			if count > (offsetTableOffset-refsStart)/objectRefSize {
				return &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist array/set refs")}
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
			count, refsStart, err := parseBPListCount(data, off, offsetTableOffset, low)
			if err != nil {
				return err
			}
			if count > (offsetTableOffset-refsStart)/(2*objectRefSize) {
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
	count, refsStart, err := parseBPListCount(data, topOff, offsetTableOffset, topMarker&0x0F)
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

type openStepParser struct {
	src []byte
	pos int
}

func (p *openStepParser) skipWSAndComments() error {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			p.pos++
			continue
		}
		if c == '/' && p.pos+1 < len(p.src) {
			if p.src[p.pos+1] == '/' {
				p.pos += 2
				for p.pos < len(p.src) && p.src[p.pos] != '\n' {
					p.pos++
				}
				continue
			}
			if p.src[p.pos+1] == '*' {
				p.pos += 2
				closed := false
				for p.pos+1 < len(p.src) {
					if p.src[p.pos] == '*' && p.src[p.pos+1] == '/' {
						p.pos += 2
						closed = true
						break
					}
					p.pos++
				}
				if !closed {
					return fmt.Errorf("unterminated OpenStep block comment")
				}
				continue
			}
		}
		break
	}
	return nil
}

func isOpenStepUnquotedChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
		c == '_' || c == '$' || c == '.' || c == '/' || c == ':' || c == '-'
}

func (p *openStepParser) parseString() (string, error) {
	if err := p.skipWSAndComments(); err != nil {
		return "", err
	}
	if p.pos >= len(p.src) {
		return "", fmt.Errorf("unexpected EOF while reading OpenStep string")
	}
	c := p.src[p.pos]
	if c == '"' || c == '\'' {
		quote := c
		p.pos++
		var b strings.Builder
		for p.pos < len(p.src) {
			ch := p.src[p.pos]
			p.pos++
			if ch == quote {
				return b.String(), nil
			}
			if ch == '\\' {
				if p.pos >= len(p.src) {
					return "", fmt.Errorf("unterminated escape in OpenStep string")
				}
				esc := p.src[p.pos]
				p.pos++
				switch esc {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				case 'a':
					b.WriteByte('\a')
				case 'b':
					b.WriteByte('\b')
				case 'f':
					b.WriteByte('\f')
				case 'v':
					b.WriteByte('\v')
				case '\\', '"', '\'':
					b.WriteByte(esc)
				case 'U', 'u':
					if p.pos+4 > len(p.src) {
						return "", fmt.Errorf("truncated unicode escape in OpenStep string")
					}
					var cp rune
					for i := 0; i < 4; i++ {
						d, ok := fromHex(p.src[p.pos+i])
						if !ok {
							return "", fmt.Errorf("invalid hex digit in OpenStep unicode escape")
						}
						cp = (cp << 4) | rune(d)
					}
					p.pos += 4
					b.WriteRune(cp)
				default:
					if esc >= '0' && esc <= '7' {
						val := uint32(esc - '0')
						for i := 0; i < 2 && p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '7'; i++ {
							val = (val << 3) | uint32(p.src[p.pos]-'0')
							p.pos++
						}
						b.WriteByte(byte(val))
					} else {
						b.WriteByte(esc)
					}
				}
			} else {
				b.WriteByte(ch)
			}
		}
		return "", fmt.Errorf("unterminated OpenStep quoted string")
	}
	start := p.pos
	for p.pos < len(p.src) && isOpenStepUnquotedChar(p.src[p.pos]) {
		p.pos++
	}
	if p.pos == start {
		return "", fmt.Errorf("unexpected byte %q in OpenStep plist", c)
	}
	return string(p.src[start:p.pos]), nil
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func (p *openStepParser) parseValue(depth int) (isDict bool, isString bool, strVal string, dictVersion string, hasVersion bool, versionIsStr bool, err error) {
	if depth > maxPlistDepth {
		return false, false, "", "", false, false, fmt.Errorf("OpenStep plist nesting exceeds maximum depth")
	}
	if err = p.skipWSAndComments(); err != nil {
		return
	}
	if p.pos >= len(p.src) {
		err = fmt.Errorf("unexpected EOF in OpenStep plist")
		return
	}
	switch p.src[p.pos] {
	case '{':
		isDict = true
		p.pos++
		for {
			if err = p.skipWSAndComments(); err != nil {
				return
			}
			if p.pos >= len(p.src) {
				err = fmt.Errorf("unterminated OpenStep dictionary")
				return
			}
			if p.src[p.pos] == '}' {
				p.pos++
				return
			}
			var key string
			key, err = p.parseString()
			if err != nil {
				return
			}
			if err = p.skipWSAndComments(); err != nil {
				return
			}
			if p.pos >= len(p.src) || p.src[p.pos] != '=' {
				err = fmt.Errorf("expected '=' after key %q in OpenStep dictionary", key)
				return
			}
			p.pos++
			_, vIsStr, vStr, _, _, _, vErr := p.parseValue(depth + 1)
			if vErr != nil {
				err = vErr
				return
			}
			if key == "Version" {
				hasVersion = true
				versionIsStr = vIsStr
				dictVersion = vStr
			}
			if err = p.skipWSAndComments(); err != nil {
				return
			}
			if p.pos >= len(p.src) || p.src[p.pos] != ';' {
				err = fmt.Errorf("expected ';' after value for key %q in OpenStep dictionary", key)
				return
			}
			p.pos++
		}
	case '(':
		p.pos++
		for {
			if err = p.skipWSAndComments(); err != nil {
				return
			}
			if p.pos >= len(p.src) {
				err = fmt.Errorf("unterminated OpenStep array")
				return
			}
			if p.src[p.pos] == ')' {
				p.pos++
				return
			}
			if _, _, _, _, _, _, err = p.parseValue(depth + 1); err != nil {
				return
			}
			if err = p.skipWSAndComments(); err != nil {
				return
			}
			if p.pos >= len(p.src) {
				err = fmt.Errorf("unterminated OpenStep array")
				return
			}
			if p.src[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.src[p.pos] == ')' {
				p.pos++
				return
			}
			err = fmt.Errorf("expected ',' or ')' in OpenStep array")
			return
		}
	case '<':
		p.pos++
		hexDigits := 0
		for p.pos < len(p.src) && p.src[p.pos] != '>' {
			c := p.src[p.pos]
			p.pos++
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				continue
			}
			if _, ok := fromHex(c); !ok {
				err = fmt.Errorf("invalid hex character in OpenStep data")
				return
			}
			hexDigits++
		}
		if p.pos >= len(p.src) || p.src[p.pos] != '>' {
			err = fmt.Errorf("unterminated OpenStep data")
			return
		}
		if hexDigits%2 != 0 {
			err = fmt.Errorf("odd number of hex digits in OpenStep data")
			return
		}
		p.pos++
		return
	default:
		strVal, err = p.parseString()
		if err != nil {
			return
		}
		isString = true
		return
	}
}

func parseOpenStepPlistVersion(data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid UTF-8 in OpenStep plist")}
	}
	p := openStepParser{src: data}
	isDict, _, _, version, hasVersion, versionIsStr, err := p.parseValue(0)
	if err != nil {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
	}
	if err := p.skipWSAndComments(); err != nil {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
	}
	if p.pos != len(p.src) {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("trailing data in OpenStep plist")}
	}
	if !isDict || !hasVersion || !versionIsStr {
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	return version, nil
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
	// Match duct::cmd(...).full_env(env.explicit_env()).env("FORCE_COLOR", "--force-color").dup_stdio():
	// in duct 1.1.2, inner full_env overwrites the outer FORCE_COLOR setting, so FORCE_COLOR is NOT set.
	cmd := util.Cmd(util.FullEnv(env.ExplicitEnv()), "xcodebuild", args...).DupStdio()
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
	archCmd := util.Cmd(util.FullEnv(env.ExplicitEnv()), "xcodebuild", args...).DupStdio()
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
	expCmd := util.Cmd(util.FullEnv(env.ExplicitEnv()), "xcodebuild", args...).DupStdio()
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
