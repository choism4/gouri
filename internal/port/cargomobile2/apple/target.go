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

type simctlRuntimeList struct {
	Runtimes []simctlRuntime `json:"runtimes"`
}

type simctlRuntime struct {
	IsAvailable bool   `json:"isAvailable"`
	Version     string `json:"version"`
}

// ParseSDKSettingsVersion extracts the top-level plist "Version" string value
// from XML or binary (bplist00) SDKSettings.plist bytes without cgo or external tools.
func ParseSDKSettingsVersion(data []byte) (string, error) {
	if bytes.HasPrefix(data, []byte("bplist00")) {
		return parseBinaryPlistVersion(data)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("empty plist")}
	}
	return parseXMLPlistVersion(data)
}

func parseXMLPlistVersion(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	sawRootValue := false
	inRootDict := false
	dictDepth := 0
	var lastKey string
	expectValue := false
	foundVersion := false
	var versionVal string
	versionIsString := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "plist":
				continue
			case "dict":
				sawRootValue = true
				dictDepth++
				if dictDepth == 1 {
					inRootDict = true
				} else if inRootDict && dictDepth == 2 && expectValue {
					expectValue = false
					if lastKey == "Version" {
						foundVersion = true
						versionIsString = false
					}
				}
			case "key":
				if inRootDict && dictDepth == 1 {
					var k string
					if err := dec.DecodeElement(&k, &el); err != nil {
						return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
					}
					lastKey = k
					expectValue = true
				}
			case "string":
				sawRootValue = true
				if inRootDict && dictDepth == 1 && expectValue {
					var v string
					if err := dec.DecodeElement(&v, &el); err != nil {
						return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: err}
					}
					expectValue = false
					if lastKey == "Version" {
						foundVersion = true
						versionIsString = true
						versionVal = v
					}
				}
			default:
				sawRootValue = true
				if inRootDict && dictDepth == 1 && expectValue {
					expectValue = false
					if lastKey == "Version" {
						foundVersion = true
						versionIsString = false
					}
				}
			}
		case xml.EndElement:
			if el.Name.Local == "dict" {
				dictDepth--
				if dictDepth == 0 {
					inRootDict = false
				}
			}
		}
	}
	if !sawRootValue {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("plist contains no value")}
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

func parseBPListCount(data []byte, pos int, lowNibble byte) (int, int, error) {
	if lowNibble < 0x0F {
		return int(lowNibble), pos + 1, nil
	}
	if pos+1 >= len(data) {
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
	byteLen := 1 << shift
	start := pos + 2
	if start+byteLen > len(data) {
		return 0, 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist length value")}
	}
	n := readBEUint(data[start : start+byteLen])
	if n > uint64(len(data)) {
		return 0, 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist length %d exceeds file size", n)}
	}
	return int(n), start + byteLen, nil
}

func parseBPListString(data []byte, offset uint64, maxOffset uint64) (string, bool, error) {
	if offset >= maxOffset {
		return "", false, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist object offset out of range")}
	}
	pos := int(offset)
	marker := data[pos]
	kind := marker & 0xF0
	if kind != 0x50 && kind != 0x60 {
		return "", false, nil
	}
	count, bodyStart, err := parseBPListCount(data, pos, marker&0x0F)
	if err != nil {
		return "", false, err
	}
	if kind == 0x50 {
		end := bodyStart + count
		if end > int(maxOffset) || end < bodyStart {
			return "", false, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist ASCII string")}
		}
		return string(data[bodyStart:end]), true, nil
	}
	// 0x60: UTF-16BE string; count is in UTF-16 code units.
	byteLen := count * 2
	end := bodyStart + byteLen
	if end > int(maxOffset) || end < bodyStart {
		return "", false, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist UTF-16 string")}
	}
	units := make([]uint16, count)
	for i := 0; i < count; i++ {
		units[i] = binary.BigEndian.Uint16(data[bodyStart+i*2 : bodyStart+i*2+2])
	}
	return string(utf16.Decode(units)), true, nil
}

func parseBinaryPlistVersion(data []byte) (string, error) {
	if len(data) < 40 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist too short")}
	}
	trailer := data[len(data)-32:]
	offsetIntSize := int(trailer[6])
	objectRefSize := int(trailer[7])
	numObjects := binary.BigEndian.Uint64(trailer[8:16])
	topObject := binary.BigEndian.Uint64(trailer[16:24])
	offsetTableOffset := binary.BigEndian.Uint64(trailer[24:32])

	if offsetIntSize < 1 || offsetIntSize > 8 || objectRefSize < 1 || objectRefSize > 8 {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist trailer sizes")}
	}
	tableEnd := uint64(len(data) - 32)
	if offsetTableOffset < 8 || offsetTableOffset > tableEnd {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist offset table offset")}
	}
	if topObject >= numObjects {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("invalid bplist top object index")}
	}
	tableBytes := tableEnd - offsetTableOffset
	if numObjects > tableBytes/uint64(offsetIntSize) {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist offset table")}
	}

	readOffset := func(idx uint64) (uint64, error) {
		if idx >= numObjects {
			return 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist object ref out of bounds")}
		}
		p := offsetTableOffset + idx*uint64(offsetIntSize)
		off := readBEUint(data[p : p+uint64(offsetIntSize)])
		if off < 8 || off >= offsetTableOffset {
			return 0, &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist object offset %d out of bounds", off)}
		}
		return off, nil
	}

	topOff, err := readOffset(topObject)
	if err != nil {
		return "", err
	}
	topMarker := data[topOff]
	if topMarker&0xF0 != 0xD0 {
		// Valid bplist whose root is not a dictionary -> missing Version.
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	count, refsStart, err := parseBPListCount(data, int(topOff), topMarker&0x0F)
	if err != nil {
		return "", err
	}
	refsEnd := refsStart + count*2*objectRefSize
	if refsEnd > int(offsetTableOffset) || refsEnd < refsStart {
		return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("truncated bplist dict refs")}
	}

	found := false
	var versionValRef uint64
	for i := 0; i < count; i++ {
		kp := refsStart + i*objectRefSize
		vp := refsStart + (count+i)*objectRefSize
		kRef := readBEUint(data[kp : kp+objectRefSize])
		vRef := readBEUint(data[vp : vp+objectRefSize])
		kOff, err := readOffset(kRef)
		if err != nil {
			return "", err
		}
		key, isStr, err := parseBPListString(data, kOff, offsetTableOffset)
		if err != nil {
			return "", err
		}
		if !isStr {
			return "", &SdkError{Kind: SdkErrParseSdkSettings, Cause: fmt.Errorf("bplist dict key is not a string")}
		}
		if _, err := readOffset(vRef); err != nil {
			return "", err
		}
		if key == "Version" {
			found = true
			versionValRef = vRef
		}
	}
	if !found {
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	vOff, err := readOffset(versionValRef)
	if err != nil {
		return "", err
	}
	val, isStr, err := parseBPListString(data, vOff, offsetTableOffset)
	if err != nil {
		return "", err
	}
	if !isStr {
		return "", &SdkError{Kind: SdkErrMissingSdkVersion}
	}
	return val, nil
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

	out, err := util.RunCommand(runner, util.Command{
		Program: "xcrun",
		Args:    []string{"simctl", "list", "runtimes", "--json"},
	})
	if err != nil {
		return &SdkError{
			Kind:    SdkErrIO,
			Context: "failed to list installed runtimes with `xcrun simctl list runtimes --json`",
			Cause:   err,
		}
	}
	var runtimes simctlRuntimeList
	if err := json.Unmarshal(out.Stdout, &runtimes); err != nil {
		return &SdkError{Kind: SdkErrParseRuntimes, Cause: err}
	}

	// Upstream quirk preserved: lexicographic string comparison `runtime.version >= version`.
	found := false
	var available []string
	for _, rt := range runtimes.Runtimes {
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
	cmdEnv := env.ExplicitEnv()
	cmdEnv["FORCE_COLOR"] = "--force-color"
	_, err := util.RunCommand(runner, util.Command{
		Program:      "xcodebuild",
		Args:         args,
		Env:          cmdEnv,
		InheritStdio: true,
	})
	if err != nil {
		return &BuildError{Context: "failed to execute xcodebuild", Cause: err}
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
		_, err := util.RunCommand(runner, util.Command{
			Program:      "xcrun",
			Args:         []string{"agvtool", "new-version", "-all", *newVersion},
			Dir:          cfg.ProjectDir(),
			InheritStdio: true,
		})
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
	_, err := util.RunCommand(runner, util.Command{
		Program:      "xcodebuild",
		Args:         args,
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	})
	if err != nil {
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
	_, err := util.RunCommand(runner, util.Command{
		Program:      "xcodebuild",
		Args:         args,
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	})
	if err != nil {
		return &ExportError{Cause: err}
	}
	return nil
}
