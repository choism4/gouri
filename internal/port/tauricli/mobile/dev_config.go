// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Translated from tauri-cli 2.12.6, src/lib.rs (ConfigValue::from_str only).
package mobile

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// ResolveDevConfig resolves files before adding generated URL overlays.
// Preserve the order of individual merge patches, including null deletions.
func ResolveDevConfig(config []string, readFile func(string) ([]byte, error)) ([]string, error) {
	out := make([]string, 0, len(config))
	for _, arg := range config {
		if strings.HasPrefix(arg, "{") {
			if !json.Valid([]byte(arg)) {
				return nil, fmt.Errorf("failed to parse config as JSON")
			}
			out = append(out, arg)
			continue
		}
		raw, err := readFile(arg)
		if err != nil {
			return nil, fmt.Errorf("failed to read configuration file %s: %w", arg, err)
		}
		var value any
		switch filepath.Ext(arg) {
		case ".toml":
			value, err = tauriutils.ParseTOMLValue(string(raw), arg)
		default:
			value, err = tauriutils.ParseJSON5Value(string(raw), arg)
			if err != nil && filepath.Ext(arg) != ".json5" {
				value, err = tauriutils.ParseJSONValue(string(raw), arg)
			}
		}
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		out = append(out, string(data))
	}
	return out, nil
}
