package tauricmd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Config is a tauri::Config record. The resolved tauri-utils version
// determines its field names, defaults and serialized representation.
type Config struct {
	tauriutils.Config
	configVersion
}

type configVersion struct {
	schema *tauriutils.ConfigSchema
}

func (v *configVersion) decode(input Value, hint string, dst any) error {
	version, uuidHint, _ := strings.Cut(hint, "|")
	s := tauriutils.ConfigSchemaForVersion(version)
	if err := tauri.DecodeConfigArgument(input.Value, s, uuidHint, dst); err != nil {
		return err
	}
	v.schema = &s
	return nil
}

// DefaultConfig mirrors Config::default() for a tauri-utils release.
// Set Identifier before using the resulting record in a command.
func DefaultConfig(version string) Config {
	s := tauriutils.ConfigSchemaForVersion(version)
	return Config{Config: s.DefaultConfig(), configVersion: configVersion{schema: &s}}
}

// CurrentConfig returns an independent snapshot for the invoking desktop
// command, corresponding to app.config() in an app using generate_context!.
// It does not register a command or send any settings to the frontend.
func CurrentConfig(ctx context.Context) (Config, error) {
	w, err := commandWindow(ctx)
	if err != nil {
		return Config{}, err
	}
	return snapshotConfig(w.AppHandle())
}

// ConfigFromHandle reads the same snapshot outside of an invocation.
// The application must have completed its native build.
func ConfigFromHandle(source interface{ TauriHandle() any }) (Config, error) {
	return snapshotConfig(nativeApp(source))
}

func nativeApp(source interface{ TauriHandle() any }) *tauri.AppHandle {
	var app *tauri.AppHandle
	if source != nil {
		app, _ = source.TauriHandle().(*tauri.AppHandle)
	}
	return app
}

func snapshotConfig(app *tauri.AppHandle) (Config, error) {
	if app == nil {
		return Config{}, errors.New("config: no running app")
	}
	c, s, err := app.CommandConfig()
	if err != nil {
		return Config{}, err
	}
	return Config{Config: c, configVersion: configVersion{schema: &s}}, nil
}

func (c *Config) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func (c *Config) UnmarshalTauriValueWithHint(input Value, hint string) error {
	return c.decode(input, hint, &c.Config)
}

func (c Config) MarshalJSON() ([]byte, error) {
	return c.schema.MarshalConfig(c.Config)
}

// AppConfig represents tauri::utils::config::AppConfig as command data.
type AppConfig struct {
	tauriutils.AppConfig
	configVersion
}

// AppConfig keeps the source schema when returning just this section.
func (c Config) AppConfig() AppConfig {
	return AppConfig{AppConfig: c.App, configVersion: c.configVersion}
}

func (c *AppConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func (c *AppConfig) UnmarshalTauriValueWithHint(input Value, hint string) error {
	return c.decode(input, hint, &c.AppConfig)
}

func (c AppConfig) MarshalJSON() ([]byte, error) {
	return c.schema.MarshalConfig(c.AppConfig)
}

// BuildConfig represents tauri::utils::config::BuildConfig as command data.
type BuildConfig struct {
	tauriutils.BuildConfig
	configVersion
}

// BuildConfig keeps the source schema when returning just this section.
func (c Config) BuildConfig() BuildConfig {
	return BuildConfig{BuildConfig: c.Build, configVersion: c.configVersion}
}

func (c *BuildConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func (c *BuildConfig) UnmarshalTauriValueWithHint(input Value, hint string) error {
	return c.decode(input, hint, &c.BuildConfig)
}

func (c BuildConfig) MarshalJSON() ([]byte, error) {
	return c.schema.MarshalConfig(c.BuildConfig)
}

// BundleConfig represents tauri::utils::config::BundleConfig as command data.
type BundleConfig struct {
	tauriutils.BundleConfig
	configVersion
}

// BundleConfig keeps the source schema when returning just this section.
func (c Config) BundleConfig() BundleConfig {
	return BundleConfig{BundleConfig: c.Bundle, configVersion: c.configVersion}
}

func (c *BundleConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func (c *BundleConfig) UnmarshalTauriValueWithHint(input Value, hint string) error {
	return c.decode(input, hint, &c.BundleConfig)
}

func (c BundleConfig) MarshalJSON() ([]byte, error) {
	return c.schema.MarshalConfig(c.BundleConfig)
}

// SecurityConfig represents tauri::utils::config::SecurityConfig as command data.
type SecurityConfig struct {
	tauriutils.SecurityConfig
	configVersion
}

// SecurityConfig keeps the source schema when returning just this section.
func (c Config) SecurityConfig() SecurityConfig {
	return SecurityConfig{SecurityConfig: c.App.Security, configVersion: c.configVersion}
}

func (c *SecurityConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func (c *SecurityConfig) UnmarshalTauriValueWithHint(input Value, hint string) error {
	return c.decode(input, hint, &c.SecurityConfig)
}

func (c SecurityConfig) MarshalJSON() ([]byte, error) {
	return c.schema.MarshalConfig(c.SecurityConfig)
}

// PluginConfig represents the map of plugin settings in tauri-utils.
// Values from a command are json.RawMessage so a plugin can decode its
// own settings without losing key order or numeric precision.
type PluginConfig tauriutils.PluginConfig

func (c Config) PluginConfig() PluginConfig {
	return PluginConfig(c.Plugins)
}

func (c *PluginConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func (c *PluginConfig) UnmarshalTauriValueWithHint(input Value, hint string) error {
	var v configVersion
	return v.decode(input, hint, (*tauriutils.PluginConfig)(c))
}

func (c PluginConfig) MarshalJSON() ([]byte, error) {
	if c == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(map[string]any(c))
}
