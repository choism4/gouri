// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/target.rs (target metadata
// and discovery; xcodebuild/simctl/archive/export belong to later slices C3/C5/C7).

package apple

import cm "github.com/choism4/gouri/internal/port/cargomobile2"

// DefaultTargetKey mirrors Target::DEFAULT_KEY.
const DefaultTargetKey = "aarch64"

// Target mirrors cargo_mobile2::apple::target::Target.
type Target struct {
	Key    string
	Triple string
	Arch   string
	SDK    string
	alias  string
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
		Key:    "x86_64",
		Triple: "x86_64-apple-ios",
		Arch:   "x86_64",
		SDK:    "iphonesimulator",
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
