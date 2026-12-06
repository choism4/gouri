package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

const (
	DefaultVersion      = "0.1.0"
	DefaultFrontendDist = "./dist"
	DefaultWindowLabel  = "main"
	DefaultWindowWidth  = 1024
	DefaultWindowHeight = 768
)

// Config defines the application configuration loaded from gouri.conf.json.
type Config struct {
	Schema      string       `json:"$schema,omitempty"`
	ProductName string       `json:"productName"`
	Version     string       `json:"version"`
	Identifier  string       `json:"identifier"`
	Build       BuildConfig  `json:"build"`
	App         AppConfig    `json:"app"`
	Bundle      BundleConfig `json:"bundle,omitempty"`
	Assets      fs.FS        `json:"-"`
}

// BundleConfig configures application bundle resources such as icons and native frameworks.
type BundleConfig struct {
	Icon       []string `json:"icon,omitempty"`
	Frameworks []string `json:"frameworks,omitempty"`
}

// BuildConfig configures development server and static frontend asset paths.
type BuildConfig struct {
	DevURL       string `json:"devUrl,omitempty"`
	FrontendDist string `json:"frontendDist,omitempty"`
}

// AppConfig holds window declarations and security settings.
type AppConfig struct {
	Windows  []WindowOptions `json:"windows"`
	Security SecurityConfig  `json:"security"`
}

// SecurityConfig defines webview content security settings.
type SecurityConfig struct {
	CSP string `json:"csp,omitempty"`
}

// WindowOptions configures a native application window.
type WindowOptions struct {
	Label         string `json:"label"`
	Title         string `json:"title"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	MinWidth      int    `json:"minWidth,omitempty"`
	MinHeight     int    `json:"minHeight,omitempty"`
	Resizable     bool   `json:"resizable"`
	Visible       *bool  `json:"visible,omitempty"`
	TitleBarStyle string `json:"titleBarStyle,omitempty"`
	HiddenTitle   bool   `json:"hiddenTitle,omitempty"`
	Transparent   bool   `json:"transparent,omitempty"`
	URL           string `json:"url,omitempty"`
}

// IsVisible reports whether the window should be shown immediately upon creation.
// A nil Visible pointer defaults to true for backwards compatibility.
func (w WindowOptions) IsVisible() bool {
	if w.Visible == nil {
		return true
	}
	return *w.Visible
}

// LoadConfig reads and parses a gouri.conf.json file from disk.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	return ParseConfig(data)
}

// ParseConfig unmarshals JSON configuration data, applies defaults, and validates fields.
func ParseConfig(data []byte) (Config, error) {
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config JSON: %w", err)
	}

	cfg.ProductName = strings.TrimSpace(cfg.ProductName)
	if cfg.ProductName == "" {
		return Config{}, errors.New("config: productName is required")
	}

	cfg.Identifier = strings.TrimSpace(cfg.Identifier)
	if cfg.Identifier == "" {
		return Config{}, errors.New("config: identifier is required")
	}

	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = DefaultVersion
	}

	if strings.TrimSpace(cfg.Build.FrontendDist) == "" {
		cfg.Build.FrontendDist = DefaultFrontendDist
	}

	if len(cfg.App.Windows) == 0 {
		cfg.App.Windows = []WindowOptions{
			{
				Label:     DefaultWindowLabel,
				Title:     cfg.ProductName,
				Width:     DefaultWindowWidth,
				Height:    DefaultWindowHeight,
				Resizable: true,
			},
		}
	}

	seenLabels := make(map[string]struct{}, len(cfg.App.Windows))
	for i := range cfg.App.Windows {
		w := &cfg.App.Windows[i]
		w.Label = strings.TrimSpace(w.Label)
		if w.Label == "" {
			if i == 0 {
				w.Label = DefaultWindowLabel
			} else {
				w.Label = fmt.Sprintf("window-%d", i)
			}
		}
		if _, dup := seenLabels[w.Label]; dup {
			return Config{}, fmt.Errorf("config: duplicate window label %q", w.Label)
		}
		seenLabels[w.Label] = struct{}{}

		if strings.TrimSpace(w.Title) == "" {
			w.Title = cfg.ProductName
		}

		if w.Width < 0 {
			return Config{}, fmt.Errorf("config: window %q width must be non-negative, got %d", w.Label, w.Width)
		}
		if w.Width == 0 {
			w.Width = DefaultWindowWidth
		}

		if w.Height < 0 {
			return Config{}, fmt.Errorf("config: window %q height must be non-negative, got %d", w.Label, w.Height)
		}
		if w.Height == 0 {
			w.Height = DefaultWindowHeight
		}

		if w.MinWidth < 0 {
			return Config{}, fmt.Errorf("config: window %q minWidth must be non-negative, got %d", w.Label, w.MinWidth)
		}
		if w.MinHeight < 0 {
			return Config{}, fmt.Errorf("config: window %q minHeight must be non-negative, got %d", w.Label, w.MinHeight)
		}
	}

	return cfg, nil
}
