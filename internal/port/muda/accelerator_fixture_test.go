// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

type fixtureErr struct {
	Kind string `json:"kind"`
	Msg  string `json:"msg"`
	Arg  string `json:"arg"`
}

type fixtureAccelResult struct {
	OK   bool        `json:"ok"`
	Mods uint32      `json:"mods"`
	Key  string      `json:"key"`
	Err  *fixtureErr `json:"err"`
}

type fixtureKey struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type fixtureKeyAccelResult struct {
	OK   bool        `json:"ok"`
	Mods uint32      `json:"mods"`
	Key  *fixtureKey `json:"key"`
	Err  *fixtureErr `json:"err"`
}

type fixtureCase struct {
	Input          string                `json:"input"`
	Accelerator    fixtureAccelResult    `json:"accelerator"`
	KeyAccelerator fixtureKeyAccelResult `json:"key_accelerator"`
}

type accelFixture struct {
	Source  string        `json:"source"`
	Count   int           `json:"count"`
	MacOS   []fixtureCase `json:"macos"`
	Windows []fixtureCase `json:"windows"`
	Linux   []fixtureCase `json:"linux"`
}

func errKindName(k AcceleratorParseErrorKind) string {
	switch k {
	case AcceleratorParseErrorUnsupportedKey:
		return "UnsupportedKey"
	case AcceleratorParseErrorEmptyToken:
		return "EmptyToken"
	case AcceleratorParseErrorInvalidFormat:
		return "InvalidFormat"
	default:
		return "Unknown"
	}
}

func TestAcceleratorMatchesCompiledRustFixture(t *testing.T) {
	path := filepath.Join("testdata", "accelerator_fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var fix accelFixture
	if err := json.Unmarshal(raw, &fix); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	if fix.Count < 200 {
		t.Fatalf("fixture must have >= 200 cases, got %d", fix.Count)
	}

	osCases := []struct {
		name  string
		os    TargetOS
		cases []fixtureCase
	}{
		{"macos", TargetOSMacOS, fix.MacOS},
		{"windows", TargetOSWindows, fix.Windows},
		{"linux", TargetOSLinux, fix.Linux},
	}

	for _, group := range osCases {
		if len(group.cases) != fix.Count {
			t.Fatalf("%s: got %d cases, want %d", group.name, len(group.cases), fix.Count)
		}
		for _, tc := range group.cases {
			// Physical Accelerator
			gotAcc, gotErr := ParseAcceleratorFor(tc.Input, group.os)
			if tc.Accelerator.OK {
				if gotErr != nil {
					t.Errorf("[%s] ParseAcceleratorFor(%q) unexpected err: %v", group.name, tc.Input, gotErr)
				} else {
					if uint32(gotAcc.Modifiers()) != tc.Accelerator.Mods {
						t.Errorf("[%s] ParseAcceleratorFor(%q) mods = %d, want %d", group.name, tc.Input, gotAcc.Modifiers(), tc.Accelerator.Mods)
					}
					if gotAcc.Key().String() != tc.Accelerator.Key {
						t.Errorf("[%s] ParseAcceleratorFor(%q) key = %q, want %q", group.name, tc.Input, gotAcc.Key().String(), tc.Accelerator.Key)
					}
				}
			} else {
				if gotErr == nil {
					t.Errorf("[%s] ParseAcceleratorFor(%q) succeeded with (%d, %s), want err %+v", group.name, tc.Input, gotAcc.Modifiers(), gotAcc.Key(), tc.Accelerator.Err)
				} else {
					pe, ok := gotErr.(AcceleratorParseError)
					if !ok {
						t.Errorf("[%s] ParseAcceleratorFor(%q) err type %T, want AcceleratorParseError", group.name, tc.Input, gotErr)
					} else {
						if errKindName(pe.Kind) != tc.Accelerator.Err.Kind {
							t.Errorf("[%s] ParseAcceleratorFor(%q) err kind = %s, want %s (arg=%q vs %q)", group.name, tc.Input, errKindName(pe.Kind), tc.Accelerator.Err.Kind, pe.Value, tc.Accelerator.Err.Arg)
						}
						if pe.Value != tc.Accelerator.Err.Arg {
							t.Errorf("[%s] ParseAcceleratorFor(%q) err arg = %q, want %q", group.name, tc.Input, pe.Value, tc.Accelerator.Err.Arg)
						}
						if pe.Error() != tc.Accelerator.Err.Msg {
							t.Errorf("[%s] ParseAcceleratorFor(%q) err msg = %q, want %q", group.name, tc.Input, pe.Error(), tc.Accelerator.Err.Msg)
						}
					}
				}
			}

			// Logical KeyAccelerator
			gotKAcc, gotKErr := ParseKeyAcceleratorFor(tc.Input, group.os)
			if tc.KeyAccelerator.OK {
				if gotKErr != nil {
					t.Errorf("[%s] ParseKeyAcceleratorFor(%q) unexpected err: %v", group.name, tc.Input, gotKErr)
				} else {
					if uint32(gotKAcc.Modifiers()) != tc.KeyAccelerator.Mods {
						t.Errorf("[%s] ParseKeyAcceleratorFor(%q) mods = %d, want %d", group.name, tc.Input, gotKAcc.Modifiers(), tc.KeyAccelerator.Mods)
					}
					switch tc.KeyAccelerator.Key.Kind {
					case "Character":
						ch, ok := gotKAcc.Key().(kt.KeyCharacter)
						if !ok || ch.Value != tc.KeyAccelerator.Key.Value {
							t.Errorf("[%s] ParseKeyAcceleratorFor(%q) key = %#v, want Character(%q)", group.name, tc.Input, gotKAcc.Key(), tc.KeyAccelerator.Key.Value)
						}
					case "Named":
						nm, ok := gotKAcc.Key().(kt.KeyNamed)
						if !ok || nm.Value.String() != tc.KeyAccelerator.Key.Value {
							t.Errorf("[%s] ParseKeyAcceleratorFor(%q) key = %#v, want Named(%q)", group.name, tc.Input, gotKAcc.Key(), tc.KeyAccelerator.Key.Value)
						}
					default:
						t.Errorf("[%s] unknown fixture key kind %q", group.name, tc.KeyAccelerator.Key.Kind)
					}
				}
			} else {
				if gotKErr == nil {
					t.Errorf("[%s] ParseKeyAcceleratorFor(%q) succeeded with (%d, %#v), want err %+v", group.name, tc.Input, gotKAcc.Modifiers(), gotKAcc.Key(), tc.KeyAccelerator.Err)
				} else {
					pe, ok := gotKErr.(AcceleratorParseError)
					if !ok {
						t.Errorf("[%s] ParseKeyAcceleratorFor(%q) err type %T, want AcceleratorParseError", group.name, tc.Input, gotKErr)
					} else {
						if errKindName(pe.Kind) != tc.KeyAccelerator.Err.Kind {
							t.Errorf("[%s] ParseKeyAcceleratorFor(%q) err kind = %s, want %s", group.name, tc.Input, errKindName(pe.Kind), tc.KeyAccelerator.Err.Kind)
						}
						if pe.Value != tc.KeyAccelerator.Err.Arg {
							t.Errorf("[%s] ParseKeyAcceleratorFor(%q) err arg = %q, want %q", group.name, tc.Input, pe.Value, tc.KeyAccelerator.Err.Arg)
						}
						if pe.Error() != tc.KeyAccelerator.Err.Msg {
							t.Errorf("[%s] ParseKeyAcceleratorFor(%q) err msg = %q, want %q", group.name, tc.Input, pe.Error(), tc.KeyAccelerator.Err.Msg)
						}
					}
				}
			}
		}
	}
}
