package migrate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/pkg/core"
)

// ReadConfigOverride reads a Tauri CLI -c file, including JSON5 in .json
// files and TOML. Inline arguments are strict JSON and need no conversion.
func ReadConfigOverride(name string) ([]byte, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return tauriConfigBytesToJSON(filepath.Base(name), data)
}

// tauri-cli helpers/config.rs::merge_patches combines every -c first.
// In particular a null survives composition, but a subsequent object
// replaces that null before the patch ever touches the platform config.
func composeOverrides(values [][]byte) (*tauriConfigFile, error) {
	var result *serdejson.Object
	for i, raw := range values {
		value, err := serdejson.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("--config #%d: %w", i+1, err)
		}
		value, _ = serdejson.NormalizeValue(value, true)
		patch, ok := value.(*serdejson.Object)
		if !ok {
			return nil, fmt.Errorf("--config #%d: must be a JSON object", i+1)
		}
		result = mergeOrderedObject(result, patch, true)
	}
	s, err := serdejson.Marshal(result)
	if err != nil {
		return nil, err
	}
	data := []byte(s)
	v, err := decodeGenericObject(data)
	if err != nil {
		return nil, err
	}
	return &tauriConfigFile{Path: "--config", Value: v, source: data}, nil
}

type targetOverride struct {
	platform  string
	config    *tauriConfigFile
	effective core.Config
	delta     []byte
}

func newTargetOverride(goos string, values [][]byte) (*targetOverride, error) {
	if len(values) == 0 {
		return nil, nil
	}
	platform := strings.ToLower(goos)
	if platform == "darwin" {
		platform = "macos"
	}
	if core.PlatformConfigFileName(platform) == "" {
		return nil, fmt.Errorf("unknown Tauri platform %q", goos)
	}
	config, err := composeOverrides(values)
	if err != nil {
		return nil, err
	}
	return &targetOverride{platform: platform, config: config}, nil
}

// Translate from the same source objects used for the base and platform.
// Diffing the translated result keeps independent edits to the Go copy,
// while interpreting aliases, defaults, features and relative paths in Tauri.
func (c *targetOverride) translate(ctx translateContext, raw, platform map[string]any) error {
	merged, _ := core.MergePatch(raw, c.config.Value).(map[string]any)
	normalized, err := normalizeTauriConfigKeys("--config", merged)
	if err != nil {
		return err
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	ctx.cliConfig = c.config
	ctx.fileName = "--config"
	cfg, b, _, err := translateConfig(data, normalized, ctx)
	if err != nil {
		return fmt.Errorf("--config: %w", err)
	}
	c.effective = cfg
	target, err := decodeGenericObject(b)
	if err != nil {
		return err
	}
	if patch, changed := core.MergeDiff(platform, target); changed {
		c.delta, err = json.Marshal(patch)
	}
	return err
}
