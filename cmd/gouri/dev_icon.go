package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// Tauri codegen uses the first ICNS in a macOS dev build. If none was
// configured, it tries icons/icon.png before the default window PNG.
// Carry the original bytes in the temporary dev override so the packaged
// application can keep using its bundle icon.
func embedDevDockIcon(dir string, cfg core.Config, patch []byte) ([]byte, error) {
	if !cfg.App.TauriWindowDefaults {
		return patch, nil
	}
	name := "icons/icon.png"
	for _, icon := range cfg.Bundle.Icon {
		if strings.HasSuffix(icon, ".icns") {
			name = icon
			break
		}
	}
	for _, candidate := range resolveIconCandidates(dir, name, name == "icons/icon.png") {
		raw, err := os.ReadFile(candidate)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("macOS dev icon: %w", err)
		}
		if bytes.Equal(raw, cfg.App.WindowIconData) {
			return patch, nil
		}
		icns := len(raw) >= 8 && string(raw[:4]) == "icns" && uint64(binary.BigEndian.Uint32(raw[4:8])) == uint64(len(raw))
		if !icns && !bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
			return nil, fmt.Errorf("macOS dev icon %q: expected ICNS or PNG", candidate)
		}
		data, err := json.Marshal(map[string]any{"app": map[string]any{"devDockIconData": raw}})
		if err != nil || patch == nil {
			return data, err
		}
		return core.MergeConfigJSON(patch, data)
	}
	return patch, nil
}
