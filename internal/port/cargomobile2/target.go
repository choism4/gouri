// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/target.rs.
// Not translated: install, install_all (call rustup subprocess; C2/C3).

package cargomobile2

import (
	"fmt"
	"log/slog"
)

// TargetInvalid mirrors cargo_mobile2::target::TargetInvalid.
type TargetInvalid struct {
	Name     string
	Possible []string
}

func (e *TargetInvalid) Error() string {
	return fmt.Sprintf("Target %q is invalid; the possible targets are %v", e.Name, e.Possible)
}

// TargetSet exposes the metadata lookup methods of TargetTrait without Rust
// associated constants or rustup invocation.
type TargetSet[T any] interface {
	DefaultKey() string
	Keys() []string
	ForName(name string) (T, bool)
	Default() T
}

// GetTargets mirrors cargo_mobile2::target::get_targets.
func GetTargets[T any](set TargetSet[T], targets []string, fallback func() (T, bool)) ([]T, error) {
	if len(targets) > 0 {
		out := make([]T, 0, len(targets))
		for _, name := range targets {
			t, ok := set.ForName(name)
			if !ok {
				return nil, &TargetInvalid{
					Name:     name,
					Possible: set.Keys(),
				}
			}
			out = append(out, t)
		}
		return out, nil
	}
	if fallback != nil {
		if t, ok := fallback(); ok {
			return []T{t}, nil
		}
	}
	slog.Info("cargo-mobile2: falling back on default target", "target", set.DefaultKey())
	return []T{set.Default()}, nil
}
