// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-utils 2.10.4, src/config.rs (WindowConfig, its default
// functions, Color, WindowEffectsConfig, PreventOverflowConfig, ScrollBarStyle)
// and src/lib.rs (Theme, TitleBarStyle, BackgroundThrottlingPolicy, WindowEffect).

package tauriutils

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// WindowConfig is tauri_utils::config::WindowConfig. Decoding it from JSON
// accepts and refuses what serde does with it: field names count exactly, each
// may be given once, under its own name or under its alias, unknown ones are
// errors, and so are values of another type, null where there is a default.
type WindowConfig struct {
	Label  string
	Create bool
	// URL is the string of the WebviewUrl.
	URL                               string
	UserAgent                         *string
	DragDropEnabled                   bool
	Center                            bool
	X, Y                              *float64
	Width, Height                     float64
	MinWidth, MinHeight               *float64
	MaxWidth, MaxHeight               *float64
	PreventOverflow                   *PreventOverflow
	Resizable                         bool
	Maximizable                       bool
	Minimizable                       bool
	Closable                          bool
	Title                             string
	Fullscreen                        bool
	Focus                             bool
	Focusable                         bool
	Transparent                       bool
	Maximized                         bool
	Visible                           bool
	Decorations                       bool
	AlwaysOnBottom                    bool
	AlwaysOnTop                       bool
	VisibleOnAllWorkspaces            bool
	ContentProtected                  bool
	SkipTaskbar                       bool
	WindowClassname                   *string
	NoRedirectionBitmap               bool
	Theme                             *string // "light" or "dark"
	TitleBarStyle                     string  // "Visible", "Transparent" or "Overlay"
	TrafficLightPosition              *LogicalPosition
	HiddenTitle                       bool
	AcceptFirstMouse                  bool
	TabbingIdentifier                 *string
	AdditionalBrowserArgs             *string
	Shadow                            bool
	WindowEffects                     *WindowEffects
	Incognito                         bool
	Parent                            *string
	ProxyURL                          *string
	ZoomHotkeysEnabled                bool
	BrowserExtensionsEnabled          bool
	UseHTTPSScheme                    bool
	Devtools                          *bool
	BackgroundColor                   *Color
	BackgroundThrottling              *string // "disabled", "suspend" or "throttle"
	JavascriptDisabled                bool
	AllowLinkPreview                  bool
	DisableInputAccessoryView         bool
	DataDirectory                     *string
	DataStoreIdentifier               *[16]uint8
	ScrollBarStyle                    string // "default" or "fluentOverlay"
	LimitNavigationsToAppBoundDomains bool
	ActivityName                      *string
	CreatedByActivityName             *string
	RequestedBySceneIdentifier        *string
	GeneralAutofillEnabled            bool
}

// DefaultWindowConfig is WindowConfig::default().
func DefaultWindowConfig() WindowConfig {
	return WindowConfig{
		Label: "main", Create: true, URL: "index.html", DragDropEnabled: true,
		Width: 800, Height: 600, Title: "Tauri App",
		Resizable: true, Maximizable: true, Minimizable: true, Closable: true,
		Focus: true, Focusable: true, Visible: true, Decorations: true, Shadow: true,
		TitleBarStyle: "Visible", ScrollBarStyle: "default",
		AllowLinkPreview: true, GeneralAutofillEnabled: true,
	}
}

// LogicalPosition is tauri_utils::config::LogicalPosition.
type LogicalPosition struct{ X, Y float64 }

// PreventOverflow is PreventOverflowConfig: on or off, or on with a margin.
type PreventOverflow struct {
	Enable        bool
	Width, Height uint32
}

// WindowEffects is WindowEffectsConfig.
type WindowEffects struct {
	Effects     []string
	State       *string
	Radius      *float64
	Color       *Color
	Interactive bool
}

// Color is tauri_utils::config::Color.
type Color struct{ R, G, B, A uint8 }

// Hex returns the color as #rrggbbaa.
func (c Color) Hex() string { return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A) }

// UnmarshalJSON decodes a WindowConfig over the default values.
func (c *WindowConfig) UnmarshalJSON(b []byte) error { return c.Decode(b, nil) }

// Decode is UnmarshalJSON with fields upstream does not have. They are decoded
// into the values of extra, by name, as strictly as the others.
func (c *WindowConfig) Decode(b []byte, extra map[string]any) error {
	cfg := DefaultWindowConfig()
	fields := fieldSet{
		{"label", "", &cfg.Label}, {"create", "", &cfg.Create}, {"url", "", &cfg.URL},
		{"userAgent", "user-agent", &cfg.UserAgent},
		{"dragDropEnabled", "drag-drop-enabled", &cfg.DragDropEnabled},
		{"center", "", &cfg.Center}, {"x", "", &cfg.X}, {"y", "", &cfg.Y},
		{"width", "", &cfg.Width}, {"height", "", &cfg.Height},
		{"minWidth", "min-width", &cfg.MinWidth}, {"minHeight", "min-height", &cfg.MinHeight},
		{"maxWidth", "max-width", &cfg.MaxWidth}, {"maxHeight", "max-height", &cfg.MaxHeight},
		{"preventOverflow", "prevent-overflow", &cfg.PreventOverflow},
		{"resizable", "", &cfg.Resizable}, {"maximizable", "", &cfg.Maximizable},
		{"minimizable", "", &cfg.Minimizable}, {"closable", "", &cfg.Closable},
		{"title", "", &cfg.Title}, {"fullscreen", "", &cfg.Fullscreen},
		{"focus", "", &cfg.Focus}, {"focusable", "", &cfg.Focusable},
		{"transparent", "", &cfg.Transparent}, {"maximized", "", &cfg.Maximized},
		{"visible", "", &cfg.Visible}, {"decorations", "", &cfg.Decorations},
		{"alwaysOnBottom", "always-on-bottom", &cfg.AlwaysOnBottom},
		{"alwaysOnTop", "always-on-top", &cfg.AlwaysOnTop},
		{"visibleOnAllWorkspaces", "visible-on-all-workspaces", &cfg.VisibleOnAllWorkspaces},
		{"contentProtected", "content-protected", &cfg.ContentProtected},
		{"skipTaskbar", "skip-taskbar", &cfg.SkipTaskbar},
		{"windowClassname", "", &cfg.WindowClassname},
		{"noRedirectionBitmap", "no-redirection-bitmap", &cfg.NoRedirectionBitmap},
		{"theme", "", decodeWith(func(raw []byte) error { return decodeOption(raw, &cfg.Theme, decodeTheme) })},
		{"titleBarStyle", "title-bar-style", decodeWith(func(raw []byte) error { return decodeTitleBarStyle(raw, &cfg.TitleBarStyle) })},
		{"trafficLightPosition", "traffic-light-position", &cfg.TrafficLightPosition},
		{"hiddenTitle", "hidden-title", &cfg.HiddenTitle},
		{"acceptFirstMouse", "accept-first-mouse", &cfg.AcceptFirstMouse},
		{"tabbingIdentifier", "tabbing-identifier", &cfg.TabbingIdentifier},
		{"additionalBrowserArgs", "additional-browser-args", &cfg.AdditionalBrowserArgs},
		{"shadow", "", &cfg.Shadow},
		{"windowEffects", "window-effects", &cfg.WindowEffects},
		{"incognito", "", &cfg.Incognito}, {"parent", "", &cfg.Parent},
		{"proxyUrl", "proxy-url", decodeWith(func(raw []byte) error { return decodeOption(raw, &cfg.ProxyURL, decodeURL) })},
		{"zoomHotkeysEnabled", "zoom-hotkeys-enabled", &cfg.ZoomHotkeysEnabled},
		{"browserExtensionsEnabled", "browser-extensions-enabled", &cfg.BrowserExtensionsEnabled},
		{"useHttpsScheme", "use-https-scheme", &cfg.UseHTTPSScheme},
		{"devtools", "", &cfg.Devtools},
		{"backgroundColor", "background-color", &cfg.BackgroundColor},
		{"backgroundThrottling", "background-throttling", decodeWith(func(raw []byte) error {
			return decodeOption(raw, &cfg.BackgroundThrottling, variant("disabled", "suspend", "throttle"))
		})},
		{"javascriptDisabled", "javascript-disabled", &cfg.JavascriptDisabled},
		{"allowLinkPreview", "allow-link-preview", &cfg.AllowLinkPreview},
		{"disableInputAccessoryView", "disable-input-accessory-view", &cfg.DisableInputAccessoryView},
		{"disableInputAccessoryView", "disable_input_accessory_view", &cfg.DisableInputAccessoryView},
		{"dataDirectory", "data-directory", &cfg.DataDirectory},
		{"dataStoreIdentifier", "data-store-identifier", decodeWith(func(raw []byte) error { return decodeOption(raw, &cfg.DataStoreIdentifier, decodeIdentifier) })},
		{"scrollBarStyle", "scroll-bar-style", decodeWith(func(raw []byte) error {
			return variant("default", "fluentOverlay")(raw, &cfg.ScrollBarStyle)
		})},
		{"limitNavigationsToAppBoundDomains", "limit-navigations-to-app-bound-domains", &cfg.LimitNavigationsToAppBoundDomains},
		{"activityName", "activity-name", &cfg.ActivityName},
		{"createdByActivityName", "created-by-activity-name", &cfg.CreatedByActivityName},
		{"requestedBySceneIdentifier", "requested-by-scene-identifier", &cfg.RequestedBySceneIdentifier},
		{"generalAutofillEnabled", "general-autofill-enabled", &cfg.GeneralAutofillEnabled},
	}
	for name, dst := range extra {
		fields = append(fields, field{name, "", dst})
	}
	if _, err := fields.decode(b, true); err != nil {
		return err
	}
	*c = cfg
	return nil
}

type field struct {
	name, alias string
	dst         any
}

type fieldSet []field

type decodeWith func(raw []byte) error

func (d decodeWith) UnmarshalJSON(raw []byte) error { return d(raw) }

// decode reads an object as the visitor of a derived Deserialize does and returns
// the names of the fields it had.
func (fields fieldSet) decode(b []byte, denyUnknown bool) (map[string]bool, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if tok, err := dec.Token(); err != nil {
		return nil, err
	} else if tok != json.Delim('{') {
		return nil, fmt.Errorf("invalid type: %s, expected an object", jsonType(b))
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		at := slices.IndexFunc(fields, func(f field) bool { return key == f.name || f.alias != "" && key == f.alias })
		if at < 0 {
			if denyUnknown {
				return nil, fmt.Errorf("unknown field `%s`", key)
			}
			continue
		}
		f := fields[at]
		if seen[f.name] {
			return nil, fmt.Errorf("duplicate field `%s`", f.name)
		}
		seen[f.name] = true
		if err := decodeValue(raw, f.dst); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	_, err := dec.Token()
	return seen, err
}

// decodeValue is json.Unmarshal, except that null is a value of pointers only.
func decodeValue(raw []byte, dst any) error {
	if d, ok := dst.(decodeWith); ok {
		return d(raw)
	}
	if string(bytes.TrimSpace(raw)) == "null" {
		switch dst.(type) {
		case *bool, *string, *float64, *uint8, *uint32, *[]json.RawMessage:
			return errors.New("invalid type: null")
		}
	}
	return json.Unmarshal(raw, dst)
}

func decodeOption[T any](raw []byte, dst **T, decode func([]byte, *T) error) error {
	if string(bytes.TrimSpace(raw)) == "null" {
		*dst = nil
		return nil
	}
	v := new(T)
	if err := decode(raw, v); err != nil {
		return err
	}
	*dst = v
	return nil
}

func jsonType(b []byte) string {
	switch b = bytes.TrimSpace(b); {
	case len(b) == 0:
		return "nothing"
	case b[0] == '"':
		return "string"
	case b[0] == '[':
		return "sequence"
	case b[0] == 't', b[0] == 'f':
		return "boolean"
	case b[0] == 'n':
		return "null"
	}
	return "number"
}

// decodeTheme: every string but "dark", in any case, is the light theme.
func decodeTheme(raw []byte, dst *string) error {
	var s string
	if err := decodeValue(raw, &s); err != nil {
		return err
	}
	*dst = "light"
	if strings.ToLower(s) == "dark" {
		*dst = "dark"
	}
	return nil
}

// decodeTitleBarStyle: every string but "transparent" and "overlay" is Visible.
func decodeTitleBarStyle(raw []byte, dst *string) error {
	var s string
	if err := decodeValue(raw, &s); err != nil {
		return err
	}
	switch strings.ToLower(s) {
	case "transparent":
		*dst = "Transparent"
	case "overlay":
		*dst = "Overlay"
	default:
		*dst = "Visible"
	}
	return nil
}

func decodeIdentifier(raw []byte, dst *[16]uint8) error {
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return err
	}
	if len(list) != len(dst) {
		return fmt.Errorf("invalid length %d, expected an array of length 16", len(list))
	}
	for i := range dst {
		if err := decodeValue(list[i], &dst[i]); err != nil {
			return err
		}
	}
	return nil
}

func decodeURL(raw []byte, dst *string) error {
	if err := decodeValue(raw, dst); err != nil {
		return err
	}
	u, err := url.Parse(*dst)
	if err != nil {
		return err
	}
	if u.Scheme == "" {
		return errors.New("relative URL without a base")
	}
	return nil
}

func variant(names ...string) func(raw []byte, dst *string) error {
	return func(raw []byte, dst *string) error {
		var s string
		if err := decodeValue(raw, &s); err != nil {
			return err
		}
		if !slices.Contains(names, s) {
			return fmt.Errorf("unknown variant `%s`, expected one of `%s`", s, strings.Join(names, "`, `"))
		}
		*dst = s
		return nil
	}
}

func missing(seen map[string]bool, names ...string) error {
	for _, n := range names {
		if !seen[n] {
			return fmt.Errorf("missing field `%s`", n)
		}
	}
	return nil
}

// UnmarshalJSON needs both coordinates and nothing else.
func (p *LogicalPosition) UnmarshalJSON(b []byte) error {
	seen, err := fieldSet{{"x", "", &p.X}, {"y", "", &p.Y}}.decode(b, true)
	if err != nil {
		return err
	}
	return missing(seen, "x", "y")
}

// UnmarshalJSON takes true, false or a margin of two numbers.
func (p *PreventOverflow) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, &p.Enable) == nil {
		return nil
	}
	p.Enable = true
	seen, err := fieldSet{{"width", "", &p.Width}, {"height", "", &p.Height}}.decode(b, true)
	if err == nil {
		err = missing(seen, "width", "height")
	}
	if err != nil {
		return errors.New("data did not match any variant of untagged enum PreventOverflowConfig")
	}
	return nil
}

var windowEffect = variant("appearanceBased", "light", "dark", "mediumLight", "ultraDark", "titlebar", "selection",
	"menu", "popover", "sidebar", "headerView", "sheet", "windowBackground", "hudWindow", "fullScreenUI", "tooltip",
	"contentBackground", "underWindowBackground", "underPageBackground", "liquidGlassRegular", "liquidGlassClear",
	"mica", "micaDark", "micaLight", "tabbed", "tabbedDark", "tabbedLight", "blur", "acrylic")

// UnmarshalJSON needs effects, a list of known names.
func (e *WindowEffects) UnmarshalJSON(b []byte) error {
	var effects []json.RawMessage
	seen, err := fieldSet{
		{"effects", "", &effects},
		{"state", "", decodeWith(func(raw []byte) error {
			return decodeOption(raw, &e.State, variant("followsWindowActiveState", "active", "inactive"))
		})},
		{"radius", "", &e.Radius}, {"color", "", &e.Color}, {"interactive", "", &e.Interactive},
	}.decode(b, true)
	if err != nil {
		return err
	}
	if err := missing(seen, "effects"); err != nil {
		return err
	}
	e.Effects = make([]string, len(effects))
	for i, raw := range effects {
		if err := windowEffect(raw, &e.Effects[i]); err != nil {
			return fmt.Errorf("effects: %w", err)
		}
	}
	return nil
}

// ParseColor is Color::from_str: rgb, rrggbb or rrggbbaa with or without #.
func ParseColor(s string) (Color, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	for _, c := range []byte(s) {
		if !strings.ContainsRune("0123456789abcdefABCDEF", rune(c)) {
			return Color{}, errors.New("Invalid hex color, must only contain hexadecimal digits, for example: #fff, #ffffff, or #ffffffff") //nolint:staticcheck // upstream text
		}
	}
	switch len(s) {
	case 3:
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]}) + "FF"
	case 6:
		s += "FF"
	case 8:
	default:
		return Color{}, errors.New("Invalid hex color length, must be either 3, 6 or 8, for example: #fff, #ffffff, or #ffffffff") //nolint:staticcheck // upstream text
	}
	v, err := strconv.ParseUint(s, 16, 32)
	return Color{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, err
}

// UnmarshalJSON takes the forms of InnerColor: a hex string, three or four
// numbers, or an object of red, green, blue and alpha.
func (c *Color) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		parsed, err := ParseColor(s)
		*c = parsed
		return err
	}
	noVariant := errors.New("data did not match any variant of untagged enum InnerColor")
	*c = Color{A: 255}
	var list []json.RawMessage
	if json.Unmarshal(b, &list) == nil {
		if len(list) != 3 && len(list) != 4 {
			return noVariant
		}
		for i, dst := range []*uint8{&c.R, &c.G, &c.B, &c.A}[:len(list)] {
			if decodeValue(list[i], dst) != nil {
				return noVariant
			}
		}
		return nil
	}
	seen, err := fieldSet{{"red", "", &c.R}, {"green", "", &c.G}, {"blue", "", &c.B}, {"alpha", "", &c.A}}.decode(b, false)
	if err != nil || missing(seen, "red", "green", "blue") != nil {
		return noVariant
	}
	return nil
}
