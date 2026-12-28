package tauricmd

import (
	"context"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Config is a tauri::Config record. The resolved tauri-utils version
// determines its field names, defaults and serialized representation.
type Config struct {
	tauriutils.Config
	schema *tauriutils.ConfigSchema
}

// DefaultConfig mirrors Config::default() for a tauri-utils release.
// Set Identifier before using the resulting record in a command.
func DefaultConfig(version string) Config {
	s := tauriutils.ConfigSchemaForVersion(version)
	return Config{Config: s.DefaultConfig(), schema: &s}
}

// CurrentConfig returns an independent snapshot for the invoking desktop
// command, corresponding to app.config() in an app using generate_context!.
// It does not register a command or send any settings to the frontend.
func CurrentConfig(ctx context.Context) (Config, error) {
	w, err := commandWindow(ctx)
	if err != nil {
		return Config{}, err
	}
	c, s, err := w.CommandConfig()
	if err != nil {
		return Config{}, err
	}
	return Config{Config: c, schema: &s}, nil
}

func (c *Config) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func (c *Config) UnmarshalTauriValueWithHint(input Value, hint string) error {
	version, uuidHint, _ := strings.Cut(hint, "|")
	s := tauriutils.ConfigSchemaForVersion(version)
	v, err := tauri.DecodeConfigArgument(input.Value, s, uuidHint)
	if err != nil {
		return err
	}
	*c = Config{Config: v, schema: &s}
	return nil
}

func (c Config) MarshalJSON() ([]byte, error) {
	if c.schema == nil {
		return c.Config.MarshalJSON()
	}
	return c.schema.MarshalConfig(c.Config)
}
