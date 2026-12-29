package tauricmd

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// WindowConfig is tauri::utils::config::WindowConfig. Keep the selected
// schema on the record so returning it uses the same defaults and keys.
type WindowConfig struct {
	tauriutils.WindowConfig
	schema *tauriutils.WindowSchema
}

// DefaultWindowConfig creates a default record for a tauri-utils release.
// An empty version follows the default desktop bridge.
func DefaultWindowConfig(version string) WindowConfig {
	schema, ok := tauriutils.WindowSchemaForVersion(version)
	if !ok {
		schema = tauriutils.WindowSchema{Minor: 10}
	}
	return WindowConfig{WindowConfig: tauriutils.DefaultWindowConfig(), schema: &schema}
}

func (c *WindowConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}
func (c *WindowConfig) UnmarshalTauriValueWithHint(input Value, version string) error {
	next := DefaultWindowConfig(version)
	config, err := tauri.DecodeWindowConfigArgument(input.Value, *next.schema)
	if err != nil {
		return err
	}
	next.WindowConfig = config
	*c = next
	return nil
}
func (c WindowConfig) MarshalJSON() ([]byte, error) {
	if c.schema == nil {
		return c.WindowConfig.MarshalJSON()
	}
	return c.schema.MarshalWindowConfig(c.WindowConfig)
}
