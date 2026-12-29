// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/config.rs (bundle-related types,
// file associations, deep links, updater, iOS, and Android configs).

package tauriutils

import (
	"fmt"
	"sort"
	"strings"
)

// BundleType represents a bundle target referenced by tauri-bundler.
type BundleType string

const (
	BundleTypeDeb      BundleType = "deb"
	BundleTypeRpm      BundleType = "rpm"
	BundleTypeAppImage BundleType = "appimage"
	BundleTypePacman   BundleType = "pacman"
	BundleTypeMsi      BundleType = "msi"
	BundleTypeNsis     BundleType = "nsis"
	BundleTypeApp      BundleType = "app"
	BundleTypeDmg      BundleType = "dmg"
)

func allBundleTypes() []BundleType {
	return []BundleType{
		BundleTypeDeb,
		BundleTypeRpm,
		BundleTypeAppImage,
		BundleTypePacman,
		BundleTypeMsi,
		BundleTypeNsis,
		BundleTypeApp,
		BundleTypeDmg,
	}
}

func (b BundleType) String() string { return string(b) }

func decodeBundleType(v any) (BundleType, error) {
	s, err := serdeExpectString(v)
	if err != nil {
		return "", err
	}
	switch strings.ToLower(s) {
	case "deb":
		return BundleTypeDeb, nil
	case "rpm":
		return BundleTypeRpm, nil
	case "appimage":
		return BundleTypeAppImage, nil
	case "pacman":
		return BundleTypePacman, nil
	case "msi":
		return BundleTypeMsi, nil
	case "nsis":
		return BundleTypeNsis, nil
	case "app":
		return BundleTypeApp, nil
	case "dmg":
		return BundleTypeDmg, nil
	default:
		return "", fmt.Errorf("unknown bundle target '%s'", s)
	}
}

// BundleTargetKind identifies the BundleTarget variant.
type BundleTargetKind int

const (
	BundleTargetAll BundleTargetKind = iota
	BundleTargetList
	BundleTargetOne
)

// BundleTarget specifies which targets to bundle.
type BundleTarget struct {
	Kind BundleTargetKind
	List []BundleType
	One  BundleType
}

// DefaultBundleTarget returns BundleTarget::All.
func DefaultBundleTarget() BundleTarget { return BundleTarget{Kind: BundleTargetAll} }

// ToVec returns the targets as a slice matching BundleTarget::to_vec.
func (b BundleTarget) ToVec() []BundleType {
	switch b.Kind {
	case BundleTargetAll:
		return allBundleTypes()
	case BundleTargetList:
		cp := make([]BundleType, len(b.List))
		copy(cp, b.List)
		return cp
	case BundleTargetOne:
		return []BundleType{b.One}
	default:
		return allBundleTypes()
	}
}

// CheckBundleTarget uses the source release's list in errors as well as
// when accepting individual targets or arrays of targets.
func (s ConfigSchema) CheckBundleTarget(v any) error {
	_, err := decodeBundleTarget(v, s.Minor >= 11)
	return err
}

func decodeBundleTarget(v any, pacman bool) (BundleTarget, error) {
	// BundleTargetInner untagged order: List(Vec<BundleType>), One(BundleType), All(String).
	if arr, ok := v.([]any); ok {
		list := make([]BundleType, len(arr))
		for i, item := range arr {
			bt, err := decodeBundleType(item)
			if err != nil || !pacman && bt == BundleTypePacman {
				return BundleTarget{}, fmt.Errorf("data did not match any variant of untagged enum BundleTargetInner")
			}
			list[i] = bt
		}
		return BundleTarget{Kind: BundleTargetList, List: list}, nil
	}
	if s, ok := v.(string); ok {
		if bt, err := decodeBundleType(s); err == nil && (pacman || bt != BundleTypePacman) {
			return BundleTarget{Kind: BundleTargetOne, One: bt}, nil
		}
		if strings.ToLower(s) == "all" {
			return BundleTarget{Kind: BundleTargetAll}, nil
		}
		parts := allBundleTypes()
		formatted := make([]string, 0, len(parts))
		for _, b := range parts {
			if pacman || b != BundleTypePacman {
				formatted = append(formatted, "`"+string(b)+"`")
			}
		}
		return BundleTarget{}, fmt.Errorf("invalid bundle type %s, expected one of `all`, %s", s, strings.Join(formatted, ", "))
	}
	return BundleTarget{}, fmt.Errorf("data did not match any variant of untagged enum BundleTargetInner")
}

func (b BundleTarget) writeJSON(j *jsonBuf) {
	switch b.Kind {
	case BundleTargetList:
		j.writeByte('[')
		for i, t := range b.List {
			if i > 0 {
				j.writeByte(',')
			}
			j.writeString(string(t))
		}
		j.writeByte(']')
	case BundleTargetOne:
		j.writeString(string(b.One))
	default:
		j.writeString("all")
	}
}

// AppImageConfig mirrors AppImageConfig in config.rs.
type AppImageConfig struct {
	BundleMediaFramework bool
	Files                map[string]string
}

func defaultAppImageConfig() AppImageConfig {
	return AppImageConfig{Files: map[string]string{}}
}

var appImageKeys = map[string]string{
	"bundleMediaFramework":   "bundleMediaFramework",
	"bundle-media-framework": "bundleMediaFramework",
	"files":                  "files",
}

func decodeAppImageConfig(v any) (AppImageConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return AppImageConfig{}, err
	}
	fm, err := serdeMatchFields(m, appImageKeys, "`bundleMediaFramework`, `files`", true)
	if err != nil {
		return AppImageConfig{}, err
	}
	out := defaultAppImageConfig()
	if val, ok := fm["bundleMediaFramework"]; ok {
		b, err := serdeExpectBool(val)
		if err != nil {
			return AppImageConfig{}, err
		}
		out.BundleMediaFramework = b
	}
	if val, ok := fm["files"]; ok {
		sm, err := serdeExpectStringMap(val)
		if err != nil {
			return AppImageConfig{}, err
		}
		out.Files = sm
	}
	return out, nil
}

func (c AppImageConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	j.writeRaw(`"bundleMediaFramework":`)
	j.writeBool(c.BundleMediaFramework)
	j.writeRaw(`,"files":`)
	j.writeStringMapSorted(c.Files)
	j.writeByte('}')
}

// DebCompression has the same tagged variants and integer types as
// RpmCompression in tauri-utils 2.11.1.
type DebCompression = RpmCompression

// DebConfig mirrors DebConfig in config.rs (#[skip_serializing_none]).
type DebConfig struct {
	Compression       *DebCompression
	Depends           *[]string
	Recommends        *[]string
	Provides          *[]string
	Conflicts         *[]string
	Replaces          *[]string
	Files             map[string]string
	Section           *string
	Priority          *string
	Changelog         *string
	DesktopTemplate   *string
	PreInstallScript  *string
	PostInstallScript *string
	PreRemoveScript   *string
	PostRemoveScript  *string
}

func defaultDebConfig() DebConfig {
	return DebConfig{Files: map[string]string{}}
}

var debKeys = map[string]string{
	"compression":         "compression",
	"depends":             "depends",
	"recommends":          "recommends",
	"provides":            "provides",
	"conflicts":           "conflicts",
	"replaces":            "replaces",
	"files":               "files",
	"section":             "section",
	"priority":            "priority",
	"changelog":           "changelog",
	"desktopTemplate":     "desktopTemplate",
	"desktop-template":    "desktopTemplate",
	"preInstallScript":    "preInstallScript",
	"pre-install-script":  "preInstallScript",
	"postInstallScript":   "postInstallScript",
	"post-install-script": "postInstallScript",
	"preRemoveScript":     "preRemoveScript",
	"pre-remove-script":   "preRemoveScript",
	"postRemoveScript":    "postRemoveScript",
	"post-remove-script":  "postRemoveScript",
}

func decodeDebConfig(v any) (DebConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return DebConfig{}, err
	}
	fm, err := serdeMatchFields(m, debKeys, "`depends`, `recommends`, `provides`, `conflicts`, `replaces`, `files`, `section`, `priority`, `changelog`, `desktopTemplate`, `preInstallScript`, `postInstallScript`, `preRemoveScript`, `postRemoveScript`, `compression`", true)
	if err != nil {
		return DebConfig{}, err
	}
	out := defaultDebConfig()
	if val, ok := fm["depends"]; ok {
		if out.Depends, err = serdeExpectOptStringSlice(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["recommends"]; ok {
		if out.Recommends, err = serdeExpectOptStringSlice(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["provides"]; ok {
		if out.Provides, err = serdeExpectOptStringSlice(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["conflicts"]; ok {
		if out.Conflicts, err = serdeExpectOptStringSlice(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["replaces"]; ok {
		if out.Replaces, err = serdeExpectOptStringSlice(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["files"]; ok {
		if out.Files, err = serdeExpectStringMap(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["section"]; ok {
		if out.Section, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["priority"]; ok {
		if out.Priority, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["changelog"]; ok {
		if out.Changelog, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["desktopTemplate"]; ok {
		if out.DesktopTemplate, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["preInstallScript"]; ok {
		if out.PreInstallScript, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["postInstallScript"]; ok {
		if out.PostInstallScript, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["preRemoveScript"]; ok {
		if out.PreRemoveScript, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["postRemoveScript"]; ok {
		if out.PostRemoveScript, err = serdeExpectOptString(val); err != nil {
			return DebConfig{}, err
		}
	}
	if val, ok := fm["compression"]; ok && val != nil {
		comp, err := decodeRpmCompression(val)
		if err != nil {
			return DebConfig{}, err
		}
		out.Compression = &comp
	}
	return out, nil
}

func (c DebConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptStringSlice(&first, "depends", c.Depends, true)
	j.writeOptStringSlice(&first, "recommends", c.Recommends, true)
	j.writeOptStringSlice(&first, "provides", c.Provides, true)
	j.writeOptStringSlice(&first, "conflicts", c.Conflicts, true)
	j.writeOptStringSlice(&first, "replaces", c.Replaces, true)
	j.writeFieldPrefix(&first, "files")
	j.writeStringMapSorted(c.Files)
	j.writeOptString(&first, "section", c.Section, true)
	j.writeOptString(&first, "priority", c.Priority, true)
	j.writeOptString(&first, "changelog", c.Changelog, true)
	j.writeOptString(&first, "desktopTemplate", c.DesktopTemplate, true)
	j.writeOptString(&first, "preInstallScript", c.PreInstallScript, true)
	j.writeOptString(&first, "postInstallScript", c.PostInstallScript, true)
	j.writeOptString(&first, "preRemoveScript", c.PreRemoveScript, true)
	j.writeOptString(&first, "postRemoveScript", c.PostRemoveScript, true)
	if c.Compression != nil {
		j.writeFieldPrefix(&first, "compression")
		c.Compression.writeJSON(j)
	}
	j.writeByte('}')
}

// LinuxConfig mirrors LinuxConfig in config.rs.
type LinuxConfig struct {
	AppImage AppImageConfig
	Deb      DebConfig
	Rpm      RpmConfig
	// Keep the serialized defaults of older projects when this 2.13
	// field is absent.
	Pacman *PacmanConfig
}

func defaultLinuxConfig() LinuxConfig {
	return LinuxConfig{
		AppImage: defaultAppImageConfig(),
		Deb:      defaultDebConfig(),
		Rpm:      DefaultRpmConfig(),
	}
}

var linuxKeys = map[string]string{
	"appimage": "appimage",
	"deb":      "deb",
	"rpm":      "rpm",
	"pacman":   "pacman",
}

func decodeLinuxConfig(v any) (LinuxConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return LinuxConfig{}, err
	}
	fm, err := serdeMatchFields(m, linuxKeys, "`appimage`, `deb`, `rpm`, `pacman`", true)
	if err != nil {
		return LinuxConfig{}, err
	}
	out := defaultLinuxConfig()
	if val, ok := fm["appimage"]; ok {
		if out.AppImage, err = decodeAppImageConfig(val); err != nil {
			return LinuxConfig{}, err
		}
	}
	if val, ok := fm["deb"]; ok {
		if out.Deb, err = decodeDebConfig(val); err != nil {
			return LinuxConfig{}, err
		}
	}
	if val, ok := fm["rpm"]; ok {
		if out.Rpm, err = decodeRpmConfig(val); err != nil {
			return LinuxConfig{}, err
		}
	}
	if val, ok := fm["pacman"]; ok {
		if out.Pacman, err = decodePacmanConfig(val); err != nil {
			return LinuxConfig{}, err
		}
	}
	return out, nil
}

func (c LinuxConfig) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"appimage":`)
	c.AppImage.writeJSON(j)
	j.writeRaw(`,"deb":`)
	c.Deb.writeJSON(j)
	j.writeRaw(`,"rpm":`)
	c.Rpm.writeJSON(j)
	if c.Pacman != nil {
		j.writeRaw(`,"pacman":`)
		c.Pacman.writeJSON(j)
	}
	j.writeByte('}')
}

// RpmCompression mirrors RpmCompression (#[serde(tag = "type", rename_all = "camelCase", deny_unknown_fields)]).
type RpmCompression struct {
	Type     string // "gzip", "zstd", "xz", "bzip2", "none"
	LevelU32 uint32
	LevelI32 int32
}

func decodeRpmCompression(v any) (RpmCompression, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return RpmCompression{}, err
	}
	tv, rest, ok, err := takeTag(m, "type")
	if err != nil {
		return RpmCompression{}, err
	}
	if !ok {
		return RpmCompression{}, fmt.Errorf("missing field `type`")
	}
	typ, err := serdeExpectString(tv)
	if err != nil {
		return RpmCompression{}, err
	}
	switch typ {
	case "gzip", "xz", "bzip2":
		fm, err := serdeMatchFields(rest, map[string]string{"level": "level"}, "`level`", true)
		if err != nil {
			return RpmCompression{}, err
		}
		lv, ok := fm["level"]
		if !ok {
			return RpmCompression{}, serdeMissingField("level")
		}
		l, err := serdeExpectU32(lv)
		if err != nil {
			return RpmCompression{}, err
		}
		return RpmCompression{Type: typ, LevelU32: l}, nil
	case "zstd":
		fm, err := serdeMatchFields(rest, map[string]string{"level": "level"}, "`level`", true)
		if err != nil {
			return RpmCompression{}, err
		}
		lv, ok := fm["level"]
		if !ok {
			return RpmCompression{}, serdeMissingField("level")
		}
		l, err := serdeExpectI32(lv)
		if err != nil {
			return RpmCompression{}, err
		}
		return RpmCompression{Type: typ, LevelI32: l}, nil
	case "none":
		if _, err := serdeMatchFields(rest, map[string]string{}, "", true); err != nil {
			return RpmCompression{}, err
		}
		return RpmCompression{Type: "none"}, nil
	default:
		return RpmCompression{}, serdeUnknownVariant(typ, "`gzip`, `zstd`, `xz`, `bzip2`, `none`")
	}
}

func (c RpmCompression) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"type":`)
	j.writeString(c.Type)
	switch c.Type {
	case "gzip", "xz", "bzip2":
		j.writeRaw(`,"level":`)
		j.writeUint64(uint64(c.LevelU32))
	case "zstd":
		j.writeRaw(`,"level":`)
		j.writeInt64(int64(c.LevelI32))
	}
	j.writeByte('}')
}

// RpmConfig mirrors RpmConfig in config.rs (#[skip_serializing_none]).
type RpmConfig struct {
	Depends           *[]string
	Recommends        *[]string
	Provides          *[]string
	Conflicts         *[]string
	Obsoletes         *[]string
	Release           string
	Epoch             uint32
	Files             map[string]string
	DesktopTemplate   *string
	PreInstallScript  *string
	PostInstallScript *string
	PreRemoveScript   *string
	PostRemoveScript  *string
	Compression       *RpmCompression
}

// DefaultRpmConfig returns RpmConfig::default() (release = "1", epoch = 0).
func DefaultRpmConfig() RpmConfig {
	return RpmConfig{Release: "1", Epoch: 0, Files: map[string]string{}}
}

var rpmKeys = map[string]string{
	"depends":             "depends",
	"recommends":          "recommends",
	"provides":            "provides",
	"conflicts":           "conflicts",
	"obsoletes":           "obsoletes",
	"release":             "release",
	"epoch":               "epoch",
	"files":               "files",
	"desktopTemplate":     "desktopTemplate",
	"desktop-template":    "desktopTemplate",
	"preInstallScript":    "preInstallScript",
	"pre-install-script":  "preInstallScript",
	"postInstallScript":   "postInstallScript",
	"post-install-script": "postInstallScript",
	"preRemoveScript":     "preRemoveScript",
	"pre-remove-script":   "preRemoveScript",
	"postRemoveScript":    "postRemoveScript",
	"post-remove-script":  "postRemoveScript",
	"compression":         "compression",
}

func decodeRpmConfig(v any) (RpmConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return RpmConfig{}, err
	}
	fm, err := serdeMatchFields(m, rpmKeys, "`depends`, `recommends`, `provides`, `conflicts`, `obsoletes`, `release`, `epoch`, `files`, `desktopTemplate`, `preInstallScript`, `postInstallScript`, `preRemoveScript`, `postRemoveScript`, `compression`", true)
	if err != nil {
		return RpmConfig{}, err
	}
	out := DefaultRpmConfig()
	if val, ok := fm["depends"]; ok {
		if out.Depends, err = serdeExpectOptStringSlice(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["recommends"]; ok {
		if out.Recommends, err = serdeExpectOptStringSlice(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["provides"]; ok {
		if out.Provides, err = serdeExpectOptStringSlice(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["conflicts"]; ok {
		if out.Conflicts, err = serdeExpectOptStringSlice(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["obsoletes"]; ok {
		if out.Obsoletes, err = serdeExpectOptStringSlice(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["release"]; ok {
		if out.Release, err = serdeExpectString(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["epoch"]; ok {
		if out.Epoch, err = serdeExpectU32(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["files"]; ok {
		if out.Files, err = serdeExpectStringMap(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["desktopTemplate"]; ok {
		if out.DesktopTemplate, err = serdeExpectOptString(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["preInstallScript"]; ok {
		if out.PreInstallScript, err = serdeExpectOptString(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["postInstallScript"]; ok {
		if out.PostInstallScript, err = serdeExpectOptString(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["preRemoveScript"]; ok {
		if out.PreRemoveScript, err = serdeExpectOptString(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["postRemoveScript"]; ok {
		if out.PostRemoveScript, err = serdeExpectOptString(val); err != nil {
			return RpmConfig{}, err
		}
	}
	if val, ok := fm["compression"]; ok && val != nil {
		comp, err := decodeRpmCompression(val)
		if err != nil {
			return RpmConfig{}, err
		}
		out.Compression = &comp
	}
	return out, nil
}

func (c RpmConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptStringSlice(&first, "depends", c.Depends, true)
	j.writeOptStringSlice(&first, "recommends", c.Recommends, true)
	j.writeOptStringSlice(&first, "provides", c.Provides, true)
	j.writeOptStringSlice(&first, "conflicts", c.Conflicts, true)
	j.writeOptStringSlice(&first, "obsoletes", c.Obsoletes, true)
	j.writeFieldPrefix(&first, "release")
	j.writeString(c.Release)
	j.writeFieldPrefix(&first, "epoch")
	j.writeUint64(uint64(c.Epoch))
	j.writeFieldPrefix(&first, "files")
	j.writeStringMapSorted(c.Files)
	j.writeOptString(&first, "desktopTemplate", c.DesktopTemplate, true)
	j.writeOptString(&first, "preInstallScript", c.PreInstallScript, true)
	j.writeOptString(&first, "postInstallScript", c.PostInstallScript, true)
	j.writeOptString(&first, "preRemoveScript", c.PreRemoveScript, true)
	j.writeOptString(&first, "postRemoveScript", c.PostRemoveScript, true)
	if c.Compression != nil {
		j.writeFieldPrefix(&first, "compression")
		c.Compression.writeJSON(j)
	}
	j.writeByte('}')
}

// Position mirrors Position in config.rs.
type Position struct {
	X uint32
	Y uint32
}

func decodePosition(v any) (Position, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return Position{}, err
	}
	fm, err := serdeMatchFields(m, map[string]string{"x": "x", "y": "y"}, "`x`, `y`", true)
	if err != nil {
		return Position{}, err
	}
	xv, ok := fm["x"]
	if !ok {
		return Position{}, serdeMissingField("x")
	}
	yv, ok := fm["y"]
	if !ok {
		return Position{}, serdeMissingField("y")
	}
	x, err := serdeExpectU32(xv)
	if err != nil {
		return Position{}, err
	}
	y, err := serdeExpectU32(yv)
	if err != nil {
		return Position{}, err
	}
	return Position{X: x, Y: y}, nil
}

func (p Position) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"x":`)
	j.writeUint64(uint64(p.X))
	j.writeRaw(`,"y":`)
	j.writeUint64(uint64(p.Y))
	j.writeByte('}')
}

// LogicalPosition mirrors LogicalPosition in config.rs.
type LogicalPosition struct {
	X float64
	Y float64
}

func decodeLogicalPosition(v any) (LogicalPosition, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return LogicalPosition{}, err
	}
	fm, err := serdeMatchFields(m, map[string]string{"x": "x", "y": "y"}, "`x`, `y`", true)
	if err != nil {
		return LogicalPosition{}, err
	}
	xv, ok := fm["x"]
	if !ok {
		return LogicalPosition{}, serdeMissingField("x")
	}
	yv, ok := fm["y"]
	if !ok {
		return LogicalPosition{}, serdeMissingField("y")
	}
	x, err := serdeExpectF64(xv)
	if err != nil {
		return LogicalPosition{}, err
	}
	y, err := serdeExpectF64(yv)
	if err != nil {
		return LogicalPosition{}, err
	}
	return LogicalPosition{X: x, Y: y}, nil
}

func (p LogicalPosition) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"x":`)
	j.writeF64(p.X)
	j.writeRaw(`,"y":`)
	j.writeF64(p.Y)
	j.writeByte('}')
}

// Size mirrors Size in config.rs.
type Size struct {
	Width  uint32
	Height uint32
}

func decodeSize(v any) (Size, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return Size{}, err
	}
	fm, err := serdeMatchFields(m, map[string]string{"width": "width", "height": "height"}, "`width`, `height`", true)
	if err != nil {
		return Size{}, err
	}
	wv, ok := fm["width"]
	if !ok {
		return Size{}, serdeMissingField("width")
	}
	hv, ok := fm["height"]
	if !ok {
		return Size{}, serdeMissingField("height")
	}
	w, err := serdeExpectU32(wv)
	if err != nil {
		return Size{}, err
	}
	h, err := serdeExpectU32(hv)
	if err != nil {
		return Size{}, err
	}
	return Size{Width: w, Height: h}, nil
}

func (s Size) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"width":`)
	j.writeUint64(uint64(s.Width))
	j.writeRaw(`,"height":`)
	j.writeUint64(uint64(s.Height))
	j.writeByte('}')
}

// DmgConfig mirrors DmgConfig in config.rs (#[skip_serializing_none]).
type DmgConfig struct {
	Background                *string
	WindowPosition            *Position
	WindowSize                Size
	AppPosition               Position
	ApplicationFolderPosition Position
}

// DefaultDmgConfig returns DmgConfig::default().
func DefaultDmgConfig() DmgConfig {
	return DmgConfig{
		WindowSize:                Size{Width: 660, Height: 400},
		AppPosition:               Position{X: 180, Y: 170},
		ApplicationFolderPosition: Position{X: 480, Y: 170},
	}
}

var dmgKeys = map[string]string{
	"background":                  "background",
	"windowPosition":              "windowPosition",
	"windowSize":                  "windowSize",
	"window-size":                 "windowSize",
	"appPosition":                 "appPosition",
	"app-position":                "appPosition",
	"applicationFolderPosition":   "applicationFolderPosition",
	"application-folder-position": "applicationFolderPosition",
}

// UnmarshalDmgConfigJSON reads the dmg section using the same defaults and
// validation as the complete Tauri config.
func UnmarshalDmgConfigJSON(data []byte) (DmgConfig, error) {
	v, err := decodeStrictJSONRaw(data)
	if err != nil {
		return DmgConfig{}, err
	}
	return decodeDmgConfig(v)
}

// MarshalJSON writes the Tauri representation, including default positions.
func (c DmgConfig) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	c.writeJSON(&j)
	return []byte(j.b.String()), nil
}

func decodeDmgConfig(v any) (DmgConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return DmgConfig{}, err
	}
	fm, err := serdeMatchFields(m, dmgKeys, "`background`, `windowPosition`, `windowSize`, `appPosition`, `applicationFolderPosition`", true)
	if err != nil {
		return DmgConfig{}, err
	}
	out := DefaultDmgConfig()
	if val, ok := fm["background"]; ok {
		if out.Background, err = serdeExpectOptString(val); err != nil {
			return DmgConfig{}, err
		}
	}
	if val, ok := fm["windowPosition"]; ok && val != nil {
		pos, err := decodePosition(val)
		if err != nil {
			return DmgConfig{}, err
		}
		out.WindowPosition = &pos
	}
	if val, ok := fm["windowSize"]; ok {
		if out.WindowSize, err = decodeSize(val); err != nil {
			return DmgConfig{}, err
		}
	}
	if val, ok := fm["appPosition"]; ok {
		if out.AppPosition, err = decodePosition(val); err != nil {
			return DmgConfig{}, err
		}
	}
	if val, ok := fm["applicationFolderPosition"]; ok {
		if out.ApplicationFolderPosition, err = decodePosition(val); err != nil {
			return DmgConfig{}, err
		}
	}
	return out, nil
}

func (c DmgConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "background", c.Background, true)
	if c.WindowPosition != nil {
		j.writeFieldPrefix(&first, "windowPosition")
		c.WindowPosition.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "windowSize")
	c.WindowSize.writeJSON(j)
	j.writeFieldPrefix(&first, "appPosition")
	c.AppPosition.writeJSON(j)
	j.writeFieldPrefix(&first, "applicationFolderPosition")
	c.ApplicationFolderPosition.writeJSON(j)
	j.writeByte('}')
}

// MacConfig mirrors MacConfig in config.rs (#[skip_serializing_none]).
type MacConfig struct {
	Frameworks           *[]string
	Files                map[string]string
	BundleVersion        *string
	BundleName           *string
	MinimumSystemVersion *string
	ExceptionDomain      *string
	SigningIdentity      *string
	HardenedRuntime      bool
	ProviderShortName    *string
	Entitlements         *string
	InfoPlist            *string
	Dmg                  DmgConfig
}

// DefaultMacConfig returns MacConfig::default() (minimumSystemVersion = "10.13", hardenedRuntime = true).
func DefaultMacConfig() MacConfig {
	minVer := "10.13"
	return MacConfig{
		Files:                map[string]string{},
		MinimumSystemVersion: &minVer,
		HardenedRuntime:      true,
		Dmg:                  DefaultDmgConfig(),
	}
}

var macKeys = map[string]string{
	"frameworks":             "frameworks",
	"files":                  "files",
	"bundleVersion":          "bundleVersion",
	"bundle-version":         "bundleVersion",
	"bundleName":             "bundleName",
	"bundle-name":            "bundleName",
	"minimumSystemVersion":   "minimumSystemVersion",
	"minimum-system-version": "minimumSystemVersion",
	"exceptionDomain":        "exceptionDomain",
	"exception-domain":       "exceptionDomain",
	"signingIdentity":        "signingIdentity",
	"signing-identity":       "signingIdentity",
	"hardenedRuntime":        "hardenedRuntime",
	"hardened-runtime":       "hardenedRuntime",
	"providerShortName":      "providerShortName",
	"provider-short-name":    "providerShortName",
	"entitlements":           "entitlements",
	"infoPlist":              "infoPlist",
	"info-plist":             "infoPlist",
	"dmg":                    "dmg",
}

func decodeMacConfig(v any) (MacConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return MacConfig{}, err
	}
	fm, err := serdeMatchFields(m, macKeys, "`frameworks`, `files`, `bundleVersion`, `bundleName`, `minimumSystemVersion`, `exceptionDomain`, `signingIdentity`, `hardenedRuntime`, `providerShortName`, `entitlements`, `infoPlist`, `dmg`", true)
	if err != nil {
		return MacConfig{}, err
	}
	out := DefaultMacConfig()
	if val, ok := fm["frameworks"]; ok {
		if out.Frameworks, err = serdeExpectOptStringSlice(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["files"]; ok {
		if out.Files, err = serdeExpectStringMap(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["bundleVersion"]; ok {
		if out.BundleVersion, err = serdeExpectOptString(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["bundleName"]; ok {
		if out.BundleName, err = serdeExpectOptString(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["minimumSystemVersion"]; ok {
		// de_macos_minimum_system_version: "" becomes Some("10.13"); null becomes None.
		s, err := serdeExpectOptString(val)
		if err != nil {
			return MacConfig{}, err
		}
		if s != nil && *s == "" {
			def := "10.13"
			out.MinimumSystemVersion = &def
		} else {
			out.MinimumSystemVersion = s
		}
	}
	if val, ok := fm["exceptionDomain"]; ok {
		if out.ExceptionDomain, err = serdeExpectOptString(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["signingIdentity"]; ok {
		if out.SigningIdentity, err = serdeExpectOptString(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["hardenedRuntime"]; ok {
		if out.HardenedRuntime, err = serdeExpectBool(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["providerShortName"]; ok {
		if out.ProviderShortName, err = serdeExpectOptString(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["entitlements"]; ok {
		if out.Entitlements, err = serdeExpectOptString(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["infoPlist"]; ok {
		if out.InfoPlist, err = serdeExpectOptString(val); err != nil {
			return MacConfig{}, err
		}
	}
	if val, ok := fm["dmg"]; ok {
		if out.Dmg, err = decodeDmgConfig(val); err != nil {
			return MacConfig{}, err
		}
	}
	return out, nil
}

func (c MacConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptStringSlice(&first, "frameworks", c.Frameworks, true)
	j.writeFieldPrefix(&first, "files")
	j.writeStringMapSorted(c.Files)
	j.writeOptString(&first, "bundleVersion", c.BundleVersion, true)
	j.writeOptString(&first, "bundleName", c.BundleName, true)
	j.writeOptString(&first, "minimumSystemVersion", c.MinimumSystemVersion, true)
	j.writeOptString(&first, "exceptionDomain", c.ExceptionDomain, true)
	j.writeOptString(&first, "signingIdentity", c.SigningIdentity, true)
	j.writeFieldPrefix(&first, "hardenedRuntime")
	j.writeBool(c.HardenedRuntime)
	j.writeOptString(&first, "providerShortName", c.ProviderShortName, true)
	j.writeOptString(&first, "entitlements", c.Entitlements, true)
	j.writeOptString(&first, "infoPlist", c.InfoPlist, true)
	j.writeFieldPrefix(&first, "dmg")
	c.Dmg.writeJSON(j)
	j.writeByte('}')
}

// WixLanguageConfig mirrors WixLanguageConfig in config.rs (no skip_serializing_none).
type WixLanguageConfig struct {
	LocalePath *string
}

func decodeWixLanguageConfig(v any) (WixLanguageConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return WixLanguageConfig{}, err
	}
	fm, err := serdeMatchFields(m, map[string]string{"localePath": "localePath", "locale-path": "localePath"}, "`localePath`", true)
	if err != nil {
		return WixLanguageConfig{}, err
	}
	var out WixLanguageConfig
	if val, ok := fm["localePath"]; ok {
		if out.LocalePath, err = serdeExpectOptString(val); err != nil {
			return WixLanguageConfig{}, err
		}
	}
	return out, nil
}

func (c WixLanguageConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "localePath", c.LocalePath, false)
	j.writeByte('}')
}

// WixLanguageKind identifies the WixLanguage variant.
type WixLanguageKind int

const (
	WixLanguageOne WixLanguageKind = iota
	WixLanguageList
	WixLanguageLocalized
)

// WixLanguage mirrors WixLanguage in config.rs (#[serde(untagged)]).
type WixLanguage struct {
	Kind      WixLanguageKind
	One       string
	List      []string
	Localized map[string]WixLanguageConfig
}

// DefaultWixLanguage returns WixLanguage::One("en-US").
func DefaultWixLanguage() WixLanguage {
	return WixLanguage{Kind: WixLanguageOne, One: "en-US"}
}

func decodeWixLanguage(v any) (WixLanguage, error) {
	if s, ok := v.(string); ok {
		return WixLanguage{Kind: WixLanguageOne, One: s}, nil
	}
	if _, ok := v.([]any); ok {
		l, err := serdeExpectStringSlice(v)
		if err == nil {
			return WixLanguage{Kind: WixLanguageList, List: l}, nil
		}
	}
	if obj, ok := asRawObject(v); ok {
		loc := make(map[string]WixLanguageConfig, len(obj.Pairs))
		okAll := true
		for _, kv := range obj.Pairs {
			cfg, err := decodeWixLanguageConfig(kv.Val)
			if err != nil {
				okAll = false
				break
			}
			loc[kv.Key] = cfg
		}
		if okAll {
			return WixLanguage{Kind: WixLanguageLocalized, Localized: loc}, nil
		}
	}
	return WixLanguage{}, fmt.Errorf("data did not match any variant of untagged enum WixLanguage")
}

func (w WixLanguage) writeJSON(j *jsonBuf) {
	switch w.Kind {
	case WixLanguageList:
		j.writeStringSlice(w.List)
	case WixLanguageLocalized:
		keys := make([]string, 0, len(w.Localized))
		for k := range w.Localized {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		j.writeByte('{')
		for i, k := range keys {
			if i > 0 {
				j.writeByte(',')
			}
			j.writeString(k)
			j.writeByte(':')
			w.Localized[k].writeJSON(j)
		}
		j.writeByte('}')
	default:
		j.writeString(w.One)
	}
}

// WixConfig mirrors WixConfig in config.rs (no skip_serializing_none).
type WixConfig struct {
	Version                  *string
	UpgradeCode              *string
	Language                 WixLanguage
	Template                 *string
	FragmentPaths            []string
	ComponentGroupRefs       []string
	ComponentRefs            []string
	FeatureGroupRefs         []string
	FeatureRefs              []string
	MergeRefs                []string
	EnableElevatedUpdateTask bool
	BannerPath               *string
	DialogImagePath          *string
	FipsCompliant            bool
}

func defaultWixConfig() WixConfig {
	return WixConfig{
		Language:           DefaultWixLanguage(),
		FragmentPaths:      []string{},
		ComponentGroupRefs: []string{},
		ComponentRefs:      []string{},
		FeatureGroupRefs:   []string{},
		FeatureRefs:        []string{},
		MergeRefs:          []string{},
	}
}

var wixKeys = map[string]string{
	"version":                     "version",
	"upgradeCode":                 "upgradeCode",
	"upgrade-code":                "upgradeCode",
	"language":                    "language",
	"template":                    "template",
	"fragmentPaths":               "fragmentPaths",
	"fragment-paths":              "fragmentPaths",
	"componentGroupRefs":          "componentGroupRefs",
	"component-group-refs":        "componentGroupRefs",
	"componentRefs":               "componentRefs",
	"component-refs":              "componentRefs",
	"featureGroupRefs":            "featureGroupRefs",
	"feature-group-refs":          "featureGroupRefs",
	"featureRefs":                 "featureRefs",
	"feature-refs":                "featureRefs",
	"mergeRefs":                   "mergeRefs",
	"merge-refs":                  "mergeRefs",
	"enableElevatedUpdateTask":    "enableElevatedUpdateTask",
	"enable-elevated-update-task": "enableElevatedUpdateTask",
	"bannerPath":                  "bannerPath",
	"banner-path":                 "bannerPath",
	"dialogImagePath":             "dialogImagePath",
	"dialog-image-path":           "dialogImagePath",
	"fipsCompliant":               "fipsCompliant",
	"fips-compliant":              "fipsCompliant",
}

func decodeWixConfig(v any) (WixConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return WixConfig{}, err
	}
	fm, err := serdeMatchFields(m, wixKeys, "`version`, `upgradeCode`, `language`, `template`, `fragmentPaths`, `componentGroupRefs`, `componentRefs`, `featureGroupRefs`, `featureRefs`, `mergeRefs`, `enableElevatedUpdateTask`, `bannerPath`, `dialogImagePath`, `fipsCompliant`", true)
	if err != nil {
		return WixConfig{}, err
	}
	out := defaultWixConfig()
	if val, ok := fm["version"]; ok {
		if out.Version, err = serdeExpectOptString(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["upgradeCode"]; ok && val != nil {
		s, err := serdeExpectString(val)
		if err != nil {
			return WixConfig{}, err
		}
		u, err := parseUUID(s)
		if err != nil {
			return WixConfig{}, err
		}
		out.UpgradeCode = &u
	}
	if val, ok := fm["language"]; ok {
		if out.Language, err = decodeWixLanguage(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["template"]; ok {
		if out.Template, err = serdeExpectOptString(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["fragmentPaths"]; ok {
		if out.FragmentPaths, err = serdeExpectStringSlice(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["componentGroupRefs"]; ok {
		if out.ComponentGroupRefs, err = serdeExpectStringSlice(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["componentRefs"]; ok {
		if out.ComponentRefs, err = serdeExpectStringSlice(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["featureGroupRefs"]; ok {
		if out.FeatureGroupRefs, err = serdeExpectStringSlice(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["featureRefs"]; ok {
		if out.FeatureRefs, err = serdeExpectStringSlice(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["mergeRefs"]; ok {
		if out.MergeRefs, err = serdeExpectStringSlice(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["enableElevatedUpdateTask"]; ok {
		if out.EnableElevatedUpdateTask, err = serdeExpectBool(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["bannerPath"]; ok {
		if out.BannerPath, err = serdeExpectOptString(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["dialogImagePath"]; ok {
		if out.DialogImagePath, err = serdeExpectOptString(val); err != nil {
			return WixConfig{}, err
		}
	}
	if val, ok := fm["fipsCompliant"]; ok {
		if out.FipsCompliant, err = serdeExpectBool(val); err != nil {
			return WixConfig{}, err
		}
	}
	return out, nil
}

func (c WixConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "version", c.Version, false)
	j.writeOptString(&first, "upgradeCode", c.UpgradeCode, false)
	j.writeFieldPrefix(&first, "language")
	c.Language.writeJSON(j)
	j.writeOptString(&first, "template", c.Template, false)
	j.writeFieldPrefix(&first, "fragmentPaths")
	j.writeStringSlice(c.FragmentPaths)
	j.writeFieldPrefix(&first, "componentGroupRefs")
	j.writeStringSlice(c.ComponentGroupRefs)
	j.writeFieldPrefix(&first, "componentRefs")
	j.writeStringSlice(c.ComponentRefs)
	j.writeFieldPrefix(&first, "featureGroupRefs")
	j.writeStringSlice(c.FeatureGroupRefs)
	j.writeFieldPrefix(&first, "featureRefs")
	j.writeStringSlice(c.FeatureRefs)
	j.writeFieldPrefix(&first, "mergeRefs")
	j.writeStringSlice(c.MergeRefs)
	j.writeFieldPrefix(&first, "enableElevatedUpdateTask")
	j.writeBool(c.EnableElevatedUpdateTask)
	j.writeOptString(&first, "bannerPath", c.BannerPath, false)
	j.writeOptString(&first, "dialogImagePath", c.DialogImagePath, false)
	if j.contextSince(7) {
		j.writeFieldPrefix(&first, "fipsCompliant")
		j.writeBool(c.FipsCompliant)
	}
	j.writeByte('}')
}

// NsisCompression mirrors NsisCompression in config.rs.
type NsisCompression string

const (
	NsisCompressionZlib  NsisCompression = "zlib"
	NsisCompressionBzip2 NsisCompression = "bzip2"
	NsisCompressionLzma  NsisCompression = "lzma"
	NsisCompressionNone  NsisCompression = "none"
)

// NSISInstallerMode mirrors NSISInstallerMode in config.rs.
type NSISInstallerMode string

const (
	NSISInstallerModeCurrentUser NSISInstallerMode = "currentUser"
	NSISInstallerModePerMachine  NSISInstallerMode = "perMachine"
	NSISInstallerModeBoth        NSISInstallerMode = "both"
)

// NsisConfig mirrors NsisConfig in config.rs (no skip_serializing_none).
type NsisConfig struct {
	InstallerTarget         string
	Template                *string
	HeaderImage             *string
	SidebarImage            *string
	InstallerIcon           *string
	UninstallerIcon         *string
	UninstallerHeaderImage  *string
	InstallMode             NSISInstallerMode
	Languages               *[]string
	CustomLanguageFiles     *map[string]string
	DisplayLanguageSelector bool
	Compression             NsisCompression
	StartMenuFolder         *string
	InstallerHooks          *string
	MinimumWebview2Version  *string
}

func defaultNsisConfig() NsisConfig {
	return NsisConfig{
		InstallMode: NSISInstallerModeCurrentUser,
		Compression: NsisCompressionLzma,
	}
}

var nsisKeys = map[string]string{
	"installerTarget": "installerTarget", "installer-target": "installerTarget",
	"template":                  "template",
	"headerImage":               "headerImage",
	"header-image":              "headerImage",
	"sidebarImage":              "sidebarImage",
	"sidebar-image":             "sidebarImage",
	"installerIcon":             "installerIcon",
	"install-icon":              "installerIcon",
	"uninstallerIcon":           "uninstallerIcon",
	"uninstaller-icon":          "uninstallerIcon",
	"uninstallerHeaderImage":    "uninstallerHeaderImage",
	"uninstaller-header-image":  "uninstallerHeaderImage",
	"installMode":               "installMode",
	"install-mode":              "installMode",
	"languages":                 "languages",
	"customLanguageFiles":       "customLanguageFiles",
	"displayLanguageSelector":   "displayLanguageSelector",
	"display-language-selector": "displayLanguageSelector",
	"compression":               "compression",
	"startMenuFolder":           "startMenuFolder",
	"start-menu-folder":         "startMenuFolder",
	"installerHooks":            "installerHooks",
	"installer-hooks":           "installerHooks",
	"minimumWebview2Version":    "minimumWebview2Version",
	"minimum-webview2-version":  "minimumWebview2Version",
}

func decodeNsisConfig(v any) (NsisConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return NsisConfig{}, err
	}
	fm, err := serdeMatchFields(m, nsisKeys, "`template`, `headerImage`, `sidebarImage`, `installerIcon`, `uninstallerIcon`, `uninstallerHeaderImage`, `installMode`, `languages`, `customLanguageFiles`, `displayLanguageSelector`, `compression`, `startMenuFolder`, `installerHooks`, `minimumWebview2Version`", true)
	if err != nil {
		return NsisConfig{}, err
	}
	out := defaultNsisConfig()
	if val, ok := fm["installerTarget"]; ok {
		out.InstallerTarget, err = serdeExpectString(val)
		if err != nil {
			return NsisConfig{}, err
		}
		switch out.InstallerTarget {
		case "x86-unicode", "x86-ansi", "amd64-unicode":
		default:
			return NsisConfig{}, serdeUnknownVariant(out.InstallerTarget, "`x86-unicode`, `x86-ansi`, `amd64-unicode`")
		}
	}
	if val, ok := fm["template"]; ok {
		if out.Template, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["headerImage"]; ok {
		if out.HeaderImage, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["sidebarImage"]; ok {
		if out.SidebarImage, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["installerIcon"]; ok {
		if out.InstallerIcon, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["uninstallerIcon"]; ok {
		if out.UninstallerIcon, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["uninstallerHeaderImage"]; ok {
		if out.UninstallerHeaderImage, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["installMode"]; ok {
		s, err := serdeExpectString(val)
		if err != nil {
			return NsisConfig{}, err
		}
		switch NSISInstallerMode(s) {
		case NSISInstallerModeCurrentUser, NSISInstallerModePerMachine, NSISInstallerModeBoth:
			out.InstallMode = NSISInstallerMode(s)
		default:
			return NsisConfig{}, serdeUnknownVariant(s, "`currentUser`, `perMachine`, `both`")
		}
	}
	if val, ok := fm["languages"]; ok {
		if out.Languages, err = serdeExpectOptStringSlice(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["customLanguageFiles"]; ok && val != nil {
		sm, err := serdeExpectStringMap(val)
		if err != nil {
			return NsisConfig{}, err
		}
		out.CustomLanguageFiles = &sm
	}
	if val, ok := fm["displayLanguageSelector"]; ok {
		if out.DisplayLanguageSelector, err = serdeExpectBool(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["compression"]; ok {
		s, err := serdeExpectString(val)
		if err != nil {
			return NsisConfig{}, err
		}
		switch NsisCompression(s) {
		case NsisCompressionZlib, NsisCompressionBzip2, NsisCompressionLzma, NsisCompressionNone:
			out.Compression = NsisCompression(s)
		default:
			return NsisConfig{}, serdeUnknownVariant(s, "`zlib`, `bzip2`, `lzma`, `none`")
		}
	}
	if val, ok := fm["startMenuFolder"]; ok {
		if out.StartMenuFolder, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["installerHooks"]; ok {
		if out.InstallerHooks, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	if val, ok := fm["minimumWebview2Version"]; ok {
		if out.MinimumWebview2Version, err = serdeExpectOptString(val); err != nil {
			return NsisConfig{}, err
		}
	}
	return out, nil
}

func (c NsisConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "template", c.Template, false)
	if c.InstallerTarget != "" || j.context != nil && j.contextSince(11) {
		target := c.InstallerTarget
		if target == "" {
			target = "x86-unicode"
		}
		j.writeFieldPrefix(&first, "installerTarget")
		j.writeString(target)
	}
	j.writeOptString(&first, "headerImage", c.HeaderImage, false)
	j.writeOptString(&first, "sidebarImage", c.SidebarImage, false)
	j.writeOptString(&first, "installerIcon", c.InstallerIcon, false)
	if j.contextSince(9) {
		j.writeOptString(&first, "uninstallerIcon", c.UninstallerIcon, false)
		j.writeOptString(&first, "uninstallerHeaderImage", c.UninstallerHeaderImage, false)
	}
	j.writeFieldPrefix(&first, "installMode")
	j.writeString(string(c.InstallMode))
	j.writeOptStringSlice(&first, "languages", c.Languages, false)
	j.writeOptStringMap(&first, "customLanguageFiles", c.CustomLanguageFiles, false)
	j.writeFieldPrefix(&first, "displayLanguageSelector")
	j.writeBool(c.DisplayLanguageSelector)
	j.writeFieldPrefix(&first, "compression")
	j.writeString(string(c.Compression))
	j.writeOptString(&first, "startMenuFolder", c.StartMenuFolder, false)
	j.writeOptString(&first, "installerHooks", c.InstallerHooks, false)
	j.writeOptString(&first, "minimumWebview2Version", c.MinimumWebview2Version, false)
	j.writeByte('}')
}

// WebviewInstallMode mirrors WebviewInstallMode (#[serde(tag = "type", rename_all = "camelCase", deny_unknown_fields)]).
type WebviewInstallMode struct {
	Type   string // "skip", "downloadBootstrapper", "embedBootstrapper", "offlineInstaller", "fixedRuntime"
	Silent bool
	Path   string
}

// DefaultWebviewInstallMode returns DownloadBootstrapper { silent: true }.
func DefaultWebviewInstallMode() WebviewInstallMode {
	return WebviewInstallMode{Type: "downloadBootstrapper", Silent: true}
}

// UnmarshalWebviewInstallModeJSON uses the tagged variants from WindowsConfig
// when the configuration translator reads the field on its own.
func UnmarshalWebviewInstallModeJSON(data []byte) (WebviewInstallMode, error) {
	v, err := decodeStrictJSONRaw(data)
	if err != nil {
		return WebviewInstallMode{}, err
	}
	return decodeWebviewInstallMode(v)
}

func decodeWebviewInstallMode(v any) (WebviewInstallMode, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return WebviewInstallMode{}, err
	}
	tv, rest, ok, err := takeTag(m, "type")
	if err != nil {
		return WebviewInstallMode{}, err
	}
	if !ok {
		return WebviewInstallMode{}, serdeMissingField("type")
	}
	typ, err := serdeExpectString(tv)
	if err != nil {
		return WebviewInstallMode{}, err
	}
	switch typ {
	case "skip":
		if _, err := serdeMatchFields(rest, map[string]string{}, "", true); err != nil {
			return WebviewInstallMode{}, err
		}
		return WebviewInstallMode{Type: "skip"}, nil
	case "downloadBootstrapper", "embedBootstrapper", "offlineInstaller":
		fm, err := serdeMatchFields(rest, map[string]string{"silent": "silent"}, "`silent`", true)
		if err != nil {
			return WebviewInstallMode{}, err
		}
		silent := true
		if val, ok := fm["silent"]; ok {
			if silent, err = serdeExpectBool(val); err != nil {
				return WebviewInstallMode{}, err
			}
		}
		return WebviewInstallMode{Type: typ, Silent: silent}, nil
	case "fixedRuntime":
		fm, err := serdeMatchFields(rest, map[string]string{"path": "path"}, "`path`", true)
		if err != nil {
			return WebviewInstallMode{}, err
		}
		pv, ok := fm["path"]
		if !ok {
			return WebviewInstallMode{}, serdeMissingField("path")
		}
		p, err := serdeExpectString(pv)
		if err != nil {
			return WebviewInstallMode{}, err
		}
		return WebviewInstallMode{Type: "fixedRuntime", Path: p}, nil
	default:
		return WebviewInstallMode{}, serdeUnknownVariant(typ, "`skip`, `downloadBootstrapper`, `embedBootstrapper`, `offlineInstaller`, `fixedRuntime`")
	}
}

func (m WebviewInstallMode) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"type":`)
	j.writeString(m.Type)
	switch m.Type {
	case "downloadBootstrapper", "embedBootstrapper", "offlineInstaller":
		j.writeRaw(`,"silent":`)
		j.writeBool(m.Silent)
	case "fixedRuntime":
		j.writeRaw(`,"path":`)
		j.writeString(m.Path)
	}
	j.writeByte('}')
}

// CustomSignCommandConfig mirrors CustomSignCommandConfig (#[serde(untagged, deny_unknown_fields)]).
type CustomSignCommandConfig struct {
	IsObject bool
	Command  string
	Cmd      string
	Args     []string
}

// UnmarshalSignCommandJSON accepts either the Tauri CLI command string or
// an object with a command and a list of arguments.
func UnmarshalSignCommandJSON(data []byte) (*CustomSignCommandConfig, error) {
	if len(data) == 0 {
		return nil, nil
	}
	v, err := decodeStrictJSONRaw(data)
	if err != nil || v == nil {
		return nil, err
	}
	c, err := decodeCustomSignCommandConfig(v)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func decodeCustomSignCommandConfig(v any) (CustomSignCommandConfig, error) {
	if s, ok := v.(string); ok {
		return CustomSignCommandConfig{Command: s}, nil
	}
	if m, ok := asRawObject(v); ok {
		fm, err := serdeMatchFields(m, map[string]string{"cmd": "cmd", "args": "args"}, "`cmd`, `args`", true)
		if err == nil {
			cv, okC := fm["cmd"]
			av, okA := fm["args"]
			if okC && okA {
				cmd, errC := serdeExpectString(cv)
				args, errA := serdeExpectStringSlice(av)
				if errC == nil && errA == nil {
					return CustomSignCommandConfig{IsObject: true, Cmd: cmd, Args: args}, nil
				}
			}
		}
	}
	return CustomSignCommandConfig{}, fmt.Errorf("data did not match any variant of untagged enum CustomSignCommandConfig")
}

func (c CustomSignCommandConfig) writeJSON(j *jsonBuf) {
	if !c.IsObject {
		j.writeString(c.Command)
		return
	}
	j.writeRaw(`{"cmd":`)
	j.writeString(c.Cmd)
	j.writeRaw(`,"args":`)
	j.writeStringSlice(c.Args)
	j.writeByte('}')
}

// WindowsConfig mirrors WindowsConfig in config.rs (no skip_serializing_none).
type WindowsConfig struct {
	DigestAlgorithm        *string
	CertificateThumbprint  *string
	TimestampURL           *string
	Tsp                    bool
	WebviewInstallMode     WebviewInstallMode
	AllowDowngrades        bool
	MinimumWebview2Version *string
	Wix                    *WixConfig
	Nsis                   *NsisConfig
	SignCommand            *CustomSignCommandConfig
	BundleVCRuntime        bool
}

// DefaultWindowsConfig returns WindowsConfig::default().
func DefaultWindowsConfig() WindowsConfig {
	return WindowsConfig{
		WebviewInstallMode: DefaultWebviewInstallMode(),
		AllowDowngrades:    true,
	}
}

var windowsKeys = map[string]string{
	"digestAlgorithm":          "digestAlgorithm",
	"digest-algorithm":         "digestAlgorithm",
	"certificateThumbprint":    "certificateThumbprint",
	"certificate-thumbprint":   "certificateThumbprint",
	"timestampUrl":             "timestampUrl",
	"timestamp-url":            "timestampUrl",
	"tsp":                      "tsp",
	"webviewInstallMode":       "webviewInstallMode",
	"webview-install-mode":     "webviewInstallMode",
	"allowDowngrades":          "allowDowngrades",
	"allow-downgrades":         "allowDowngrades",
	"minimumWebview2Version":   "minimumWebview2Version",
	"minimum-webview2-version": "minimumWebview2Version",
	"wix":                      "wix",
	"nsis":                     "nsis",
	"signCommand":              "signCommand",
	"sign-command":             "signCommand",
	"bundleVCRuntime":          "bundleVCRuntime",
	"bundle-vc-runtime":        "bundleVCRuntime",
	"bundleVcRuntime":          "bundleVCRuntime",
}

func decodeWindowsConfig(v any) (WindowsConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return WindowsConfig{}, err
	}
	fm, err := serdeMatchFields(m, windowsKeys, "`digestAlgorithm`, `certificateThumbprint`, `timestampUrl`, `tsp`, `webviewInstallMode`, `allowDowngrades`, `minimumWebview2Version`, `wix`, `nsis`, `signCommand`, `bundleVCRuntime`", true)
	if err != nil {
		return WindowsConfig{}, err
	}
	out := DefaultWindowsConfig()
	if val, ok := fm["digestAlgorithm"]; ok {
		if out.DigestAlgorithm, err = serdeExpectOptString(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	if val, ok := fm["certificateThumbprint"]; ok {
		if out.CertificateThumbprint, err = serdeExpectOptString(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	if val, ok := fm["timestampUrl"]; ok {
		if out.TimestampURL, err = serdeExpectOptString(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	if val, ok := fm["tsp"]; ok {
		if out.Tsp, err = serdeExpectBool(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	if val, ok := fm["webviewInstallMode"]; ok {
		if out.WebviewInstallMode, err = decodeWebviewInstallMode(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	if val, ok := fm["allowDowngrades"]; ok {
		if out.AllowDowngrades, err = serdeExpectBool(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	if val, ok := fm["minimumWebview2Version"]; ok {
		if out.MinimumWebview2Version, err = serdeExpectOptString(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	if val, ok := fm["wix"]; ok && val != nil {
		w, err := decodeWixConfig(val)
		if err != nil {
			return WindowsConfig{}, err
		}
		out.Wix = &w
	}
	if val, ok := fm["nsis"]; ok && val != nil {
		n, err := decodeNsisConfig(val)
		if err != nil {
			return WindowsConfig{}, err
		}
		out.Nsis = &n
	}
	if val, ok := fm["signCommand"]; ok && val != nil {
		sc, err := decodeCustomSignCommandConfig(val)
		if err != nil {
			return WindowsConfig{}, err
		}
		out.SignCommand = &sc
	}
	if val, ok := fm["bundleVCRuntime"]; ok {
		if out.BundleVCRuntime, err = serdeExpectBool(val); err != nil {
			return WindowsConfig{}, err
		}
	}
	return out, nil
}

func (c WindowsConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "digestAlgorithm", c.DigestAlgorithm, false)
	j.writeOptString(&first, "certificateThumbprint", c.CertificateThumbprint, false)
	j.writeOptString(&first, "timestampUrl", c.TimestampURL, false)
	j.writeFieldPrefix(&first, "tsp")
	j.writeBool(c.Tsp)
	j.writeFieldPrefix(&first, "webviewInstallMode")
	c.WebviewInstallMode.writeJSON(j)
	j.writeFieldPrefix(&first, "allowDowngrades")
	j.writeBool(c.AllowDowngrades)
	if j.contextSince(9) {
		j.writeOptString(&first, "minimumWebview2Version", c.MinimumWebview2Version, false)
	}
	j.writeFieldPrefix(&first, "wix")
	if c.Wix == nil {
		j.writeRaw("null")
	} else {
		c.Wix.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "nsis")
	if c.Nsis == nil {
		j.writeRaw("null")
	} else {
		c.Nsis.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "signCommand")
	if c.SignCommand == nil {
		j.writeRaw("null")
	} else {
		c.SignCommand.writeJSON(j)
	}
	if j.contextSince(10) {
		j.writeFieldPrefix(&first, "bundleVCRuntime")
		j.writeBool(c.BundleVCRuntime)
	}
	j.writeByte('}')
}

// BundleTypeRole mirrors CFBundleTypeRole.
type BundleTypeRole string

const (
	BundleTypeRoleEditor      BundleTypeRole = "Editor"
	BundleTypeRoleViewer      BundleTypeRole = "Viewer"
	BundleTypeRoleShell       BundleTypeRole = "Shell"
	BundleTypeRoleQLGenerator BundleTypeRole = "QLGenerator"
	BundleTypeRoleNone        BundleTypeRole = "None"
)

func decodeBundleTypeRole(v any) (BundleTypeRole, error) {
	s, err := serdeExpectString(v)
	if err != nil {
		return "", err
	}
	switch BundleTypeRole(s) {
	case BundleTypeRoleEditor, BundleTypeRoleViewer, BundleTypeRoleShell, BundleTypeRoleQLGenerator, BundleTypeRoleNone:
		return BundleTypeRole(s), nil
	default:
		return "", serdeUnknownVariant(s, "`Editor`, `Viewer`, `Shell`, `QLGenerator`, `None`")
	}
}

// HandlerRank mirrors LSHandlerRank.
type HandlerRank string

const (
	HandlerRankDefault   HandlerRank = "Default"
	HandlerRankOwner     HandlerRank = "Owner"
	HandlerRankAlternate HandlerRank = "Alternate"
	HandlerRankNone      HandlerRank = "None"
)

func decodeHandlerRank(v any) (HandlerRank, error) {
	s, err := serdeExpectString(v)
	if err != nil {
		return "", err
	}
	switch HandlerRank(s) {
	case HandlerRankDefault, HandlerRankOwner, HandlerRankAlternate, HandlerRankNone:
		return HandlerRank(s), nil
	default:
		return "", serdeUnknownVariant(s, "`Default`, `Owner`, `Alternate`, `None`")
	}
}

// AssociationExt is a file extension with any leading `.` stripped on decode.
type AssociationExt string

func decodeAssociationExt(v any) (AssociationExt, error) {
	s, err := serdeExpectString(v)
	if err != nil {
		return "", err
	}
	return AssociationExt(strings.TrimPrefix(s, ".")), nil
}

// AndroidIntentAction mirrors AndroidIntentAction.
type AndroidIntentAction string

const (
	AndroidIntentActionSend         AndroidIntentAction = "send"
	AndroidIntentActionSendMultiple AndroidIntentAction = "sendMultiple"
	AndroidIntentActionView         AndroidIntentAction = "view"
)

// ExportedFileAssociation mirrors ExportedFileAssociation (no skip_serializing_none).
type ExportedFileAssociation struct {
	Identifier string
	ConformsTo *[]string
}

func decodeExportedFileAssociation(v any) (ExportedFileAssociation, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return ExportedFileAssociation{}, err
	}
	fm, err := serdeMatchFields(m, map[string]string{
		"identifier":  "identifier",
		"conformsTo":  "conformsTo",
		"conforms-to": "conformsTo",
	}, "`identifier`, `conformsTo`", true)
	if err != nil {
		return ExportedFileAssociation{}, err
	}
	iv, ok := fm["identifier"]
	if !ok {
		return ExportedFileAssociation{}, serdeMissingField("identifier")
	}
	id, err := serdeExpectString(iv)
	if err != nil {
		return ExportedFileAssociation{}, err
	}
	out := ExportedFileAssociation{Identifier: id}
	if val, ok := fm["conformsTo"]; ok {
		if out.ConformsTo, err = serdeExpectOptStringSlice(val); err != nil {
			return ExportedFileAssociation{}, err
		}
	}
	return out, nil
}

func (e ExportedFileAssociation) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "identifier")
	j.writeString(e.Identifier)
	j.writeOptStringSlice(&first, "conformsTo", e.ConformsTo, false)
	j.writeByte('}')
}

// FileAssociation mirrors FileAssociation (no skip_serializing_none).
type FileAssociation struct {
	Ext                        []AssociationExt
	ContentTypes               *[]string
	Name                       *string
	Description                *string
	Role                       BundleTypeRole
	MimeType                   *string
	Rank                       HandlerRank
	ExportedType               *ExportedFileAssociation
	AndroidIntentActionFilters *[]AndroidIntentAction
}

var fileAssocKeys = map[string]string{
	"ext":                           "ext",
	"contentTypes":                  "contentTypes",
	"content-types":                 "contentTypes",
	"name":                          "name",
	"description":                   "description",
	"role":                          "role",
	"mimeType":                      "mimeType",
	"mime-type":                     "mimeType",
	"rank":                          "rank",
	"exportedType":                  "exportedType",
	"androidIntentActionFilters":    "androidIntentActionFilters",
	"android-intent-action-filters": "androidIntentActionFilters",
}

// UnmarshalFileAssociationsJSON shares BundleConfig's defaults and validation
// with the desktop runtime and the platform installer templates.
func UnmarshalFileAssociationsJSON(data []byte) (*[]FileAssociation, error) {
	return unmarshalOptional(data, decodeFileAssociations)
}

func decodeFileAssociations(v any) ([]FileAssociation, error) {
	items, err := serdeExpectArray(v)
	if err != nil {
		return nil, err
	}
	list := make([]FileAssociation, len(items))
	for i, item := range items {
		if list[i], err = decodeFileAssociation(item); err != nil {
			return nil, fmt.Errorf("fileAssociations[%d]: %w", i, err)
		}
	}
	return list, nil
}

// MarshalJSON supplies the same field names as serde when rendering templates.
func (f FileAssociation) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	f.writeJSON(&j)
	return j.b.Bytes(), nil
}

func decodeFileAssociation(v any) (FileAssociation, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return FileAssociation{}, err
	}
	fm, err := serdeMatchFields(m, fileAssocKeys, "`ext`, `contentTypes`, `name`, `description`, `role`, `mimeType`, `rank`, `exportedType`, `androidIntentActionFilters`", true)
	if err != nil {
		return FileAssociation{}, err
	}
	ev, ok := fm["ext"]
	if !ok {
		return FileAssociation{}, serdeMissingField("ext")
	}
	arr, err := serdeExpectArray(ev)
	if err != nil {
		return FileAssociation{}, err
	}
	exts := make([]AssociationExt, len(arr))
	for i, item := range arr {
		e, err := decodeAssociationExt(item)
		if err != nil {
			return FileAssociation{}, err
		}
		exts[i] = e
	}
	out := FileAssociation{
		Ext:  exts,
		Role: BundleTypeRoleEditor,
		Rank: HandlerRankDefault,
	}
	if val, ok := fm["contentTypes"]; ok {
		if out.ContentTypes, err = serdeExpectOptStringSlice(val); err != nil {
			return FileAssociation{}, err
		}
	}
	if val, ok := fm["name"]; ok {
		if out.Name, err = serdeExpectOptString(val); err != nil {
			return FileAssociation{}, err
		}
	}
	if val, ok := fm["description"]; ok {
		if out.Description, err = serdeExpectOptString(val); err != nil {
			return FileAssociation{}, err
		}
	}
	if val, ok := fm["role"]; ok {
		if out.Role, err = decodeBundleTypeRole(val); err != nil {
			return FileAssociation{}, err
		}
	}
	if val, ok := fm["mimeType"]; ok {
		if out.MimeType, err = serdeExpectOptString(val); err != nil {
			return FileAssociation{}, err
		}
	}
	if val, ok := fm["rank"]; ok {
		if out.Rank, err = decodeHandlerRank(val); err != nil {
			return FileAssociation{}, err
		}
	}
	if val, ok := fm["exportedType"]; ok && val != nil {
		et, err := decodeExportedFileAssociation(val)
		if err != nil {
			return FileAssociation{}, err
		}
		out.ExportedType = &et
	}
	if val, ok := fm["androidIntentActionFilters"]; ok && val != nil {
		a, err := serdeExpectArray(val)
		if err != nil {
			return FileAssociation{}, err
		}
		actions := make([]AndroidIntentAction, len(a))
		for i, item := range a {
			s, err := serdeExpectString(item)
			if err != nil {
				return FileAssociation{}, err
			}
			switch AndroidIntentAction(s) {
			case AndroidIntentActionSend, AndroidIntentActionSendMultiple, AndroidIntentActionView:
				actions[i] = AndroidIntentAction(s)
			default:
				return FileAssociation{}, serdeUnknownVariant(s, "`send`, `sendMultiple`, `view`")
			}
		}
		out.AndroidIntentActionFilters = &actions
	}
	return out, nil
}

func (f FileAssociation) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "ext")
	j.writeByte('[')
	for i, e := range f.Ext {
		if i > 0 {
			j.writeByte(',')
		}
		j.writeString(string(e))
	}
	j.writeByte(']')
	if j.contextSince(8) {
		j.writeOptStringSlice(&first, "contentTypes", f.ContentTypes, false)
	}
	j.writeOptString(&first, "name", f.Name, false)
	j.writeOptString(&first, "description", f.Description, false)
	j.writeFieldPrefix(&first, "role")
	j.writeString(string(f.Role))
	j.writeOptString(&first, "mimeType", f.MimeType, false)
	if j.contextSince(4) {
		j.writeFieldPrefix(&first, "rank")
		j.writeString(string(f.Rank))
	}
	if j.contextSince(8) {
		j.writeFieldPrefix(&first, "exportedType")
		if f.ExportedType == nil {
			j.writeRaw("null")
		} else {
			f.ExportedType.writeJSON(j)
		}
	}
	if j.contextSince(9) {
		j.writeFieldPrefix(&first, "androidIntentActionFilters")
		if f.AndroidIntentActionFilters == nil {
			j.writeRaw("null")
		} else {
			j.writeByte('[')
			for i, a := range *f.AndroidIntentActionFilters {
				if i > 0 {
					j.writeByte(',')
				}
				j.writeString(string(a))
			}
			j.writeByte(']')
		}
	}
	j.writeByte('}')
}

// InferContentTypes mirrors FileAssociation::infer_content_types.
func (f FileAssociation) InferContentTypes() map[string]struct{} {
	set := make(map[string]struct{})
	if f.ExportedType != nil {
		set[f.ExportedType.Identifier] = struct{}{}
		return set
	}
	if f.ContentTypes != nil {
		for _, ct := range *f.ContentTypes {
			set[ct] = struct{}{}
		}
	}
	for _, ext := range f.Ext {
		if uti, ok := extensionToUTI(string(ext)); ok {
			set[uti] = struct{}{}
		}
	}
	if f.MimeType != nil {
		if uti, ok := mimeTypeToUTI(*f.MimeType); ok {
			set[uti] = struct{}{}
		}
	}
	return set
}

// FileAssociationsPlist mirrors file_associations_plist in config.rs, returning
// a plist-equivalent map containing UTExportedTypeDeclarations and CFBundleDocumentTypes.
func FileAssociationsPlist(associations []FileAssociation) map[string]any {
	if len(associations) == 0 {
		return nil
	}
	exported := make([]any, 0)
	for _, assoc := range associations {
		if assoc.ExportedType == nil {
			continue
		}
		dict := map[string]any{
			"UTTypeIdentifier": assoc.ExportedType.Identifier,
		}
		if assoc.Description != nil {
			dict["UTTypeDescription"] = *assoc.Description
		}
		if assoc.ExportedType.ConformsTo != nil {
			arr := make([]any, len(*assoc.ExportedType.ConformsTo))
			for i, s := range *assoc.ExportedType.ConformsTo {
				arr[i] = s
			}
			dict["UTTypeConformsTo"] = arr
		}
		exts := make([]any, len(assoc.Ext))
		for i, e := range assoc.Ext {
			exts[i] = string(e)
		}
		spec := map[string]any{
			"public.filename-extension": exts,
		}
		if assoc.MimeType != nil {
			spec["public.mime-type"] = *assoc.MimeType
		}
		dict["UTTypeTagSpecification"] = spec
		exported = append(exported, dict)
	}
	docs := make([]any, 0, len(associations))
	for _, assoc := range associations {
		dict := map[string]any{}
		if len(assoc.Ext) > 0 {
			exts := make([]any, len(assoc.Ext))
			for i, e := range assoc.Ext {
				exts[i] = string(e)
			}
			dict["CFBundleTypeExtensions"] = exts
		}
		uts := assoc.InferContentTypes()
		if len(uts) > 0 {
			sorted := make([]string, 0, len(uts))
			for u := range uts {
				sorted = append(sorted, u)
			}
			sort.Strings(sorted)
			arr := make([]any, len(sorted))
			for i, u := range sorted {
				arr[i] = u
			}
			dict["LSItemContentTypes"] = arr
		}
		typeName := ""
		if assoc.Name != nil {
			typeName = *assoc.Name
		} else if len(assoc.Ext) > 0 {
			typeName = string(assoc.Ext[0])
		}
		dict["CFBundleTypeName"] = typeName
		dict["CFBundleTypeRole"] = string(assoc.Role)
		dict["LSHandlerRank"] = string(assoc.Rank)
		docs = append(docs, dict)
	}
	if len(exported) == 0 && len(docs) == 0 {
		return nil
	}
	plist := map[string]any{}
	if len(exported) > 0 {
		plist["UTExportedTypeDeclarations"] = exported
	}
	if len(docs) > 0 {
		plist["CFBundleDocumentTypes"] = docs
	}
	return plist
}

func extensionToUTI(ext string) (string, bool) {
	switch strings.ToLower(ext) {
	case "png":
		return "public.png", true
	case "jpg", "jpeg":
		return "public.jpeg", true
	case "gif":
		return "com.compuserve.gif", true
	case "bmp":
		return "com.microsoft.bmp", true
	case "tiff", "tif":
		return "public.tiff", true
	case "ico":
		return "com.microsoft.ico", true
	case "heic", "heif":
		return "public.heif-standard-image", true
	case "webp":
		return "org.webmproject.webp", true
	case "svg":
		return "public.svg-image", true
	case "mp4":
		return "public.mpeg-4", true
	case "mov":
		return "com.apple.quicktime-movie", true
	case "avi":
		return "public.avi", true
	case "mkv":
		return "public.mpeg-4", true
	case "mp3":
		return "public.mp3", true
	case "wav":
		return "com.microsoft.waveform-audio", true
	case "aac":
		return "public.aac-audio", true
	case "m4a":
		return "public.mpeg-4-audio", true
	case "pdf":
		return "com.adobe.pdf", true
	case "txt":
		return "public.plain-text", true
	case "rtf":
		return "public.rtf", true
	case "html", "htm":
		return "public.html", true
	case "json":
		return "public.json", true
	case "xml":
		return "public.xml", true
	default:
		return "", false
	}
}

func mimeTypeToUTI(mimeType string) (string, bool) {
	switch {
	case mimeType == "image/png":
		return "public.png", true
	case mimeType == "image/jpeg" || mimeType == "image/jpg":
		return "public.jpeg", true
	case mimeType == "image/gif":
		return "com.compuserve.gif", true
	case mimeType == "image/bmp":
		return "com.microsoft.bmp", true
	case mimeType == "image/tiff":
		return "public.tiff", true
	case mimeType == "image/heic" || mimeType == "image/heif":
		return "public.heif-standard-image", true
	case mimeType == "image/webp":
		return "org.webmproject.webp", true
	case mimeType == "image/svg+xml":
		return "public.svg-image", true
	case strings.HasPrefix(mimeType, "image/"):
		return "public.image", true
	case mimeType == "video/mp4":
		return "public.mpeg-4", true
	case mimeType == "video/quicktime":
		return "com.apple.quicktime-movie", true
	case mimeType == "video/x-msvideo":
		return "public.avi", true
	case strings.HasPrefix(mimeType, "video/"):
		return "public.movie", true
	case mimeType == "audio/mpeg" || mimeType == "audio/mp3":
		return "public.mp3", true
	case mimeType == "audio/wav" || mimeType == "audio/wave":
		return "com.microsoft.waveform-audio", true
	case mimeType == "audio/aac":
		return "public.aac-audio", true
	case mimeType == "audio/mp4":
		return "public.mpeg-4-audio", true
	case strings.HasPrefix(mimeType, "audio/"):
		return "public.audio", true
	case mimeType == "application/pdf":
		return "com.adobe.pdf", true
	case mimeType == "text/plain":
		return "public.plain-text", true
	case mimeType == "text/rtf":
		return "public.rtf", true
	case mimeType == "text/html":
		return "public.html", true
	case mimeType == "application/json":
		return "public.json", true
	case mimeType == "application/xml" || mimeType == "text/xml":
		return "public.xml", true
	default:
		return "", false
	}
}

// DeepLinkProtocol mirrors DeepLinkProtocol in config.rs.
type DeepLinkProtocol struct {
	Schemes []string
	Domains []string
	Name    *string
	Role    BundleTypeRole
}

// BundleResources mirrors BundleResources (#[serde(untagged)]).
type BundleResources struct {
	IsMap bool
	List  []string
	Map   map[string]string
}

// Push adds a path matching BundleResources::push.
func (r *BundleResources) Push(path string) {
	if r.IsMap {
		if r.Map == nil {
			r.Map = map[string]string{}
		}
		r.Map[path] = path
		return
	}
	r.List = append(r.List, path)
}

func decodeBundleResources(v any) (BundleResources, error) {
	if _, ok := v.([]any); ok {
		l, err := serdeExpectStringSlice(v)
		if err == nil {
			return BundleResources{List: l}, nil
		}
	}
	if _, ok := asRawObject(v); ok {
		m, err := serdeExpectStringMap(v)
		if err == nil {
			return BundleResources{IsMap: true, Map: m}, nil
		}
	}
	return BundleResources{}, fmt.Errorf("data did not match any variant of untagged enum BundleResources")
}

func (r BundleResources) writeJSON(j *jsonBuf) {
	if r.IsMap {
		j.writeStringMapSorted(r.Map)
		return
	}
	j.writeStringSlice(r.List)
}

// Updater mirrors Updater in config.rs (#[serde(untagged)]).
type Updater struct {
	IsString bool
	String   string // "v1Compatible"
	Bool     bool
}

// DefaultUpdater returns Updater::Bool(false).
func DefaultUpdater() Updater { return Updater{Bool: false} }

func decodeUpdater(v any) (Updater, error) {
	if s, ok := v.(string); ok && s == "v1Compatible" {
		return Updater{IsString: true, String: "v1Compatible"}, nil
	}
	if b, ok := v.(bool); ok {
		return Updater{Bool: b}, nil
	}
	return Updater{}, fmt.Errorf("data did not match any variant of untagged enum Updater")
}

func (u Updater) writeJSON(j *jsonBuf) {
	if u.IsString {
		j.writeString(u.String)
		return
	}
	j.writeBool(u.Bool)
}

// IosConfig mirrors IosConfig in config.rs (#[skip_serializing_none]).
type IosConfig struct {
	Template             *string
	Frameworks           *[]string
	DevelopmentTeam      *string
	BundleVersion        *string
	MinimumSystemVersion string
	InfoPlist            *string
}

// DefaultIosConfig returns IosConfig::default() (minimumSystemVersion = "15.0").
func DefaultIosConfig() IosConfig {
	return IosConfig{MinimumSystemVersion: "15.0"}
}

var iosKeys = map[string]string{
	"template":               "template",
	"frameworks":             "frameworks",
	"developmentTeam":        "developmentTeam",
	"development-team":       "developmentTeam",
	"bundleVersion":          "bundleVersion",
	"bundle-version":         "bundleVersion",
	"minimumSystemVersion":   "minimumSystemVersion",
	"minimum-system-version": "minimumSystemVersion",
	"infoPlist":              "infoPlist",
	"info-plist":             "infoPlist",
}

// UnmarshalJSON accepts Tauri's field aliases, validates the input and applies defaults.
func (c *IosConfig) UnmarshalJSON(data []byte) error {
	v, err := decodeStrictJSONRaw(data)
	if err != nil {
		return err
	}
	out, err := decodeIosConfig(v)
	if err != nil {
		return err
	}
	*c = out
	return nil
}

// MarshalJSON writes the canonical Tauri configuration.
func (c IosConfig) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	c.writeJSON(&j)
	return []byte(j.b.String()), nil
}

func decodeIosConfig(v any) (IosConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return IosConfig{}, err
	}
	fm, err := serdeMatchFields(m, iosKeys, "`template`, `frameworks`, `developmentTeam`, `bundleVersion`, `minimumSystemVersion`, `infoPlist`", true)
	if err != nil {
		return IosConfig{}, err
	}
	out := DefaultIosConfig()
	if val, ok := fm["template"]; ok {
		if out.Template, err = serdeExpectOptString(val); err != nil {
			return IosConfig{}, err
		}
	}
	if val, ok := fm["frameworks"]; ok {
		if out.Frameworks, err = serdeExpectOptStringSlice(val); err != nil {
			return IosConfig{}, err
		}
	}
	if val, ok := fm["developmentTeam"]; ok {
		if out.DevelopmentTeam, err = serdeExpectOptString(val); err != nil {
			return IosConfig{}, err
		}
	}
	if val, ok := fm["bundleVersion"]; ok {
		if out.BundleVersion, err = serdeExpectOptString(val); err != nil {
			return IosConfig{}, err
		}
	}
	if val, ok := fm["minimumSystemVersion"]; ok {
		if out.MinimumSystemVersion, err = serdeExpectString(val); err != nil {
			return IosConfig{}, err
		}
	}
	if val, ok := fm["infoPlist"]; ok {
		if out.InfoPlist, err = serdeExpectOptString(val); err != nil {
			return IosConfig{}, err
		}
	}
	return out, nil
}

func (c IosConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "template", c.Template, true)
	j.writeOptStringSlice(&first, "frameworks", c.Frameworks, true)
	j.writeOptString(&first, "developmentTeam", c.DevelopmentTeam, true)
	j.writeOptString(&first, "bundleVersion", c.BundleVersion, true)
	j.writeFieldPrefix(&first, "minimumSystemVersion")
	j.writeString(c.MinimumSystemVersion)
	j.writeOptString(&first, "infoPlist", c.InfoPlist, true)
	j.writeByte('}')
}

// AndroidConfig mirrors AndroidConfig in config.rs (#[skip_serializing_none]).
type AndroidConfig struct {
	MinSDKVersion            uint32
	VersionCode              *uint32
	AutoIncrementVersionCode bool
	DebugApplicationIDSuffix *string
}

// DefaultAndroidConfig returns AndroidConfig::default() (minSdkVersion = 24).
func DefaultAndroidConfig() AndroidConfig {
	return AndroidConfig{MinSDKVersion: 24}
}

var androidKeys = map[string]string{
	"minSdkVersion":               "minSdkVersion",
	"min-sdk-version":             "minSdkVersion",
	"versionCode":                 "versionCode",
	"version-code":                "versionCode",
	"autoIncrementVersionCode":    "autoIncrementVersionCode",
	"auto-increment-version-code": "autoIncrementVersionCode",
	"debugApplicationIdSuffix":    "debugApplicationIdSuffix",
	"debug-application-id-suffix": "debugApplicationIdSuffix",
}

// UnmarshalJSON accepts Tauri's field aliases, validates the input and applies defaults.
func (c *AndroidConfig) UnmarshalJSON(data []byte) error {
	v, err := decodeStrictJSONRaw(data)
	if err != nil {
		return err
	}
	out, err := decodeAndroidConfig(v)
	if err != nil {
		return err
	}
	*c = out
	return nil
}

// MarshalJSON writes the canonical Tauri configuration.
func (c AndroidConfig) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	c.writeJSON(&j)
	return []byte(j.b.String()), nil
}

func decodeAndroidConfig(v any) (AndroidConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return AndroidConfig{}, err
	}
	fm, err := serdeMatchFields(m, androidKeys, "`minSdkVersion`, `versionCode`, `autoIncrementVersionCode`, `debugApplicationIdSuffix`", true)
	if err != nil {
		return AndroidConfig{}, err
	}
	out := DefaultAndroidConfig()
	if val, ok := fm["minSdkVersion"]; ok {
		if out.MinSDKVersion, err = serdeExpectU32(val); err != nil {
			return AndroidConfig{}, err
		}
	}
	if val, ok := fm["versionCode"]; ok {
		if out.VersionCode, err = serdeExpectOptU32(val); err != nil {
			return AndroidConfig{}, err
		}
	}
	if val, ok := fm["autoIncrementVersionCode"]; ok {
		if out.AutoIncrementVersionCode, err = serdeExpectBool(val); err != nil {
			return AndroidConfig{}, err
		}
	}
	if val, ok := fm["debugApplicationIdSuffix"]; ok {
		if out.DebugApplicationIDSuffix, err = serdeExpectOptString(val); err != nil {
			return AndroidConfig{}, err
		}
	}
	return out, nil
}

func (c AndroidConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "minSdkVersion")
	j.writeUint64(uint64(c.MinSDKVersion))
	j.writeOptU32(&first, "versionCode", c.VersionCode, true)
	if j.contextSince(8) {
		j.writeFieldPrefix(&first, "autoIncrementVersionCode")
		j.writeBool(c.AutoIncrementVersionCode)
	}
	j.writeOptString(&first, "debugApplicationIdSuffix", c.DebugApplicationIDSuffix, true)
	j.writeByte('}')
}

// BundleConfig mirrors BundleConfig in config.rs (#[skip_serializing_none]).
type BundleConfig struct {
	Active                 bool
	Targets                BundleTarget
	CreateUpdaterArtifacts Updater
	Publisher              *string
	Homepage               *string
	Icon                   []string
	Resources              *BundleResources
	Copyright              *string
	License                *string
	LicenseFile            *string
	Category               *string
	FileAssociations       *[]FileAssociation
	ShortDescription       *string
	LongDescription        *string
	UseLocalToolsDir       bool
	ExternalBin            *[]string
	Windows                WindowsConfig
	Linux                  LinuxConfig
	MacOS                  MacConfig
	Ios                    IosConfig
	Android                AndroidConfig
}

// DefaultBundleConfig returns BundleConfig::default().
func DefaultBundleConfig() BundleConfig {
	return BundleConfig{
		Targets:                DefaultBundleTarget(),
		CreateUpdaterArtifacts: DefaultUpdater(),
		Icon:                   []string{},
		Windows:                DefaultWindowsConfig(),
		Linux:                  defaultLinuxConfig(),
		MacOS:                  DefaultMacConfig(),
		Ios:                    DefaultIosConfig(),
		Android:                DefaultAndroidConfig(),
	}
}

var bundleKeys = map[string]string{
	"active":                 "active",
	"targets":                "targets",
	"createUpdaterArtifacts": "createUpdaterArtifacts",
	"publisher":              "publisher",
	"homepage":               "homepage",
	"icon":                   "icon",
	"resources":              "resources",
	"copyright":              "copyright",
	"license":                "license",
	"licenseFile":            "licenseFile",
	"license-file":           "licenseFile",
	"category":               "category",
	"fileAssociations":       "fileAssociations",
	"shortDescription":       "shortDescription",
	"short-description":      "shortDescription",
	"longDescription":        "longDescription",
	"long-description":       "longDescription",
	"useLocalToolsDir":       "useLocalToolsDir",
	"use-local-tools-dir":    "useLocalToolsDir",
	"externalBin":            "externalBin",
	"external-bin":           "externalBin",
	"windows":                "windows",
	"linux":                  "linux",
	"macOS":                  "macOS",
	"macos":                  "macOS",
	"iOS":                    "iOS",
	"ios":                    "iOS",
	"android":                "android",
}

func decodeBundleConfig(v any) (BundleConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return BundleConfig{}, err
	}
	fm, err := serdeMatchFields(m, bundleKeys, "`active`, `targets`, `createUpdaterArtifacts`, `publisher`, `homepage`, `icon`, `resources`, `copyright`, `license`, `licenseFile`, `category`, `fileAssociations`, `shortDescription`, `longDescription`, `useLocalToolsDir`, `externalBin`, `windows`, `linux`, `macOS`, `iOS`, `android`", true)
	if err != nil {
		return BundleConfig{}, err
	}
	out := DefaultBundleConfig()
	if val, ok := fm["active"]; ok {
		if out.Active, err = serdeExpectBool(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["targets"]; ok {
		if out.Targets, err = decodeBundleTarget(val, true); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["createUpdaterArtifacts"]; ok {
		if out.CreateUpdaterArtifacts, err = decodeUpdater(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["publisher"]; ok {
		if out.Publisher, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["homepage"]; ok {
		if out.Homepage, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["icon"]; ok {
		if out.Icon, err = serdeExpectStringSlice(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["resources"]; ok && val != nil {
		res, err := decodeBundleResources(val)
		if err != nil {
			return BundleConfig{}, err
		}
		out.Resources = &res
	}
	if val, ok := fm["copyright"]; ok {
		if out.Copyright, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["license"]; ok {
		if out.License, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["licenseFile"]; ok {
		if out.LicenseFile, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["category"]; ok {
		if out.Category, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["fileAssociations"]; ok && val != nil {
		list, err := decodeFileAssociations(val)
		if err != nil {
			return BundleConfig{}, err
		}
		out.FileAssociations = &list
	}
	if val, ok := fm["shortDescription"]; ok {
		if out.ShortDescription, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["longDescription"]; ok {
		if out.LongDescription, err = serdeExpectOptString(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["useLocalToolsDir"]; ok {
		if out.UseLocalToolsDir, err = serdeExpectBool(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["externalBin"]; ok {
		if out.ExternalBin, err = serdeExpectOptStringSlice(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["windows"]; ok {
		if out.Windows, err = decodeWindowsConfig(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["linux"]; ok {
		if out.Linux, err = decodeLinuxConfig(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["macOS"]; ok {
		if out.MacOS, err = decodeMacConfig(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["iOS"]; ok {
		if out.Ios, err = decodeIosConfig(val); err != nil {
			return BundleConfig{}, err
		}
	}
	if val, ok := fm["android"]; ok {
		if out.Android, err = decodeAndroidConfig(val); err != nil {
			return BundleConfig{}, err
		}
	}
	return out, nil
}

func (c BundleConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "active")
	j.writeBool(c.Active)
	j.writeFieldPrefix(&first, "targets")
	c.Targets.writeJSON(j)
	j.writeFieldPrefix(&first, "createUpdaterArtifacts")
	c.CreateUpdaterArtifacts.writeJSON(j)
	j.writeOptString(&first, "publisher", c.Publisher, true)
	j.writeOptString(&first, "homepage", c.Homepage, true)
	j.writeFieldPrefix(&first, "icon")
	j.writeStringSlice(c.Icon)
	if c.Resources != nil {
		j.writeFieldPrefix(&first, "resources")
		c.Resources.writeJSON(j)
	}
	j.writeOptString(&first, "copyright", c.Copyright, true)
	j.writeOptString(&first, "license", c.License, true)
	j.writeOptString(&first, "licenseFile", c.LicenseFile, true)
	j.writeOptString(&first, "category", c.Category, true)
	if c.FileAssociations != nil {
		j.writeFieldPrefix(&first, "fileAssociations")
		j.writeByte('[')
		for i, fa := range *c.FileAssociations {
			if i > 0 {
				j.writeByte(',')
			}
			fa.writeJSON(j)
		}
		j.writeByte(']')
	}
	j.writeOptString(&first, "shortDescription", c.ShortDescription, true)
	j.writeOptString(&first, "longDescription", c.LongDescription, true)
	j.writeFieldPrefix(&first, "useLocalToolsDir")
	j.writeBool(c.UseLocalToolsDir)
	j.writeOptStringSlice(&first, "externalBin", c.ExternalBin, true)
	j.writeFieldPrefix(&first, "windows")
	c.Windows.writeJSON(j)
	j.writeFieldPrefix(&first, "linux")
	c.Linux.writeJSON(j)
	j.writeFieldPrefix(&first, "macOS")
	c.MacOS.writeJSON(j)
	j.writeFieldPrefix(&first, "iOS")
	c.Ios.writeJSON(j)
	j.writeFieldPrefix(&first, "android")
	c.Android.writeJSON(j)
	j.writeByte('}')
}
