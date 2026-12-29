// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/config.rs (WebviewUrl, Color,
// WindowEffectsConfig, PreventOverflowConfig, ScrollBarStyle, WindowConfig).

package tauriutils

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
	porturl "github.com/choism4/gouri/internal/port/url"
)

// WebviewUrlKind identifies the WebviewUrl variant.
type WebviewUrlKind int

const (
	WebviewUrlApp WebviewUrlKind = iota
	WebviewUrlExternal
	WebviewUrlCustomProtocol
)

// WebviewUrl mirrors tauri_utils::config::WebviewUrl.
type WebviewUrl struct {
	Kind  WebviewUrlKind
	Value string
}

// DefaultWebviewUrl returns WebviewUrl::App("index.html").
func DefaultWebviewUrl() WebviewUrl {
	return WebviewUrl{Kind: WebviewUrlApp, Value: "index.html"}
}

func (u WebviewUrl) String() string { return u.Value }

func decodeWebviewUrl(v any) (WebviewUrl, error) {
	s, err := serdeExpectString(v)
	if err != nil {
		return WebviewUrl{}, fmt.Errorf("data did not match any variant of untagged enum WebviewUrlDeserializer")
	}
	return ParseWebviewUrl(s), nil
}

// ParseWebviewUrl follows src/config.rs:88-107. Parse via WHATWG url first,
// then select External (http/https), CustomProtocol (other schemes) or App (path).
func ParseWebviewUrl(s string) WebviewUrl {
	if u, err := porturl.Parse(s); err == nil {
		if u.Scheme() == "https" || u.Scheme() == "http" {
			return WebviewUrl{Kind: WebviewUrlExternal, Value: u.AsStr()}
		}
		return WebviewUrl{Kind: WebviewUrlCustomProtocol, Value: u.AsStr()}
	}
	return WebviewUrl{Kind: WebviewUrlApp, Value: s}
}

func (u WebviewUrl) writeJSON(j *jsonBuf) {
	j.writeString(u.Value)
}

// Color represents an RGBA color with channels in [0, 255].
type Color struct {
	R uint8
	G uint8
	B uint8
	A uint8
}

// WindowSchema selects the formats of WindowConfig and WindowEffectsConfig
// for both project files and IPC. Cargo can update tauri-utils independently.
type WindowSchema struct {
	Minor uint64
	Color ColorFormat
}

var currentWindowSchema = WindowSchema{Minor: 11}

// WindowSchemaForVersion returns the current schema and false without a
// recognized lock. Callers can supply a fallback for older Tauri versions.
func WindowSchemaForVersion(version string) (WindowSchema, bool) {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return currentWindowSchema, false
	}
	return windowSchema(v), true
}

func windowSchema(v semver.Version) WindowSchema {
	s := WindowSchema{Minor: v.Minor}
	switch {
	case v.Minor == 0:
		s.Color = TupleColor
	case v.Minor < 10 || v.Minor == 10 && v.Patch < 3:
		s.Color = RadixColor
	}
	return s
}

// HasField checks a canonical name from the current WindowConfig.
func (s WindowSchema) HasField(name string) bool { return s.Minor >= windowFieldSince(name) }

func windowFieldSince(name string) uint64 {
	switch name {
	case "windowClassname", "useHttpsScheme", "devtools", "backgroundColor":
		return 1
	case "backgroundThrottling":
		return 2
	case "trafficLightPosition", "javascriptDisabled":
		return 3
	case "preventOverflow", "allowLinkPreview", "disableInputAccessoryView":
		return 4
	case "focusable":
		return 7
	case "dataDirectory", "dataStoreIdentifier", "scrollBarStyle":
		return 8
	case "activityName", "createdByActivityName", "requestedBySceneIdentifier", "generalAutofillEnabled":
		return 9
	case "noRedirectionBitmap", "limitNavigationsToAppBoundDomains":
		return 10
	case "browserAcceleratorKeys", "profileIdentifier", "onNewWindow":
		return 11
	}
	return 0
}

// ColorFormat selects the Color deserializer of a tauri-utils release.
type ColorFormat uint8

const (
	CurrentColor ColorFormat = iota
	TupleColor               // 2.0 accepted only a tuple struct with four u8 values.
	RadixColor               // 2.1 through 2.10.2 parsed each byte before reporting invalid digits.
)

// ParseColor mirrors Color::from_str in src/config.rs:1766-1791.
func ParseColor(color string) (Color, error) {
	return CurrentColor.parse(color)
}

func (format ColorFormat) parse(color string) (Color, error) {
	s, hash := strings.CutPrefix(strings.TrimSpace(color), "#")
	if format == RadixColor {
		if !hash {
			s = color
		}
	} else {
		for i := 0; i < len(s); i++ {
			if !isASCIIHexDigit(s[i]) {
				return Color{}, fmt.Errorf("Invalid hex color, must only contain hexadecimal digits, for example: #fff, #ffffff, or #ffffffff")
			}
		}
	}
	switch len(s) {
	case 3:
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2], 'f', 'f'})
	case 6:
		s = s + "FF"
	case 8:
	default:
		return Color{}, fmt.Errorf("Invalid hex color length, must be either 3, 6 or 8, for example: #fff, #ffffff, or #ffffffff")
	}
	if format == RadixColor {
		// Rust u8::from_str_radix permits an initial '+' in a pair.
		var hex [8]byte
		for i := range hex {
			hex[i] = s[i]
			if i%2 == 0 && hex[i] == '+' {
				hex[i] = '0'
			}
			if !isASCIIHexDigit(hex[i]) {
				return Color{}, fmt.Errorf("invalid digit found in string")
			}
		}
		s = string(hex[:])
	}
	r, err := strconv.ParseUint(s[0:2], 16, 8)
	if err != nil {
		return Color{}, err
	}
	g, err := strconv.ParseUint(s[2:4], 16, 8)
	if err != nil {
		return Color{}, err
	}
	b, err := strconv.ParseUint(s[4:6], 16, 8)
	if err != nil {
		return Color{}, err
	}
	a, err := strconv.ParseUint(s[6:8], 16, 8)
	if err != nil {
		return Color{}, err
	}
	return Color{R: uint8(r), G: uint8(g), B: uint8(b), A: uint8(a)}, nil
}

var colorObjectKeys = map[string]string{
	"red":   "red",
	"green": "green",
	"blue":  "blue",
	"alpha": "alpha",
}

// Decode accepts values from the serde_json parser.
func (format ColorFormat) Decode(v any) (Color, error) {
	if format == TupleColor {
		items, ok := v.([]any)
		if !ok {
			return Color{}, fmt.Errorf("invalid type: %s, expected tuple struct Color", serdeTypeName(v))
		}
		var rgba [4]uint8
		for i := range rgba {
			if i >= len(items) {
				return Color{}, fmt.Errorf("invalid length %d, expected tuple struct Color with 4 elements", i)
			}
			n, err := serdeExpectU8(items[i])
			if err != nil {
				return Color{}, err
			}
			rgba[i] = n
		}
		if len(items) > len(rgba) {
			return Color{}, fmt.Errorf("invalid length %d, expected fewer elements in array", len(items))
		}
		return Color{R: rgba[0], G: rgba[1], B: rgba[2], A: rgba[3]}, nil
	}
	switch x := v.(type) {
	case string:
		return format.parse(x)
	case []any:
		if len(x) == 3 {
			r, err1 := serdeExpectU8(x[0])
			g, err2 := serdeExpectU8(x[1])
			b, err3 := serdeExpectU8(x[2])
			if err1 == nil && err2 == nil && err3 == nil {
				return Color{R: r, G: g, B: b, A: 255}, nil
			}
		}
		if len(x) == 4 {
			r, err1 := serdeExpectU8(x[0])
			g, err2 := serdeExpectU8(x[1])
			b, err3 := serdeExpectU8(x[2])
			a, err4 := serdeExpectU8(x[3])
			if err1 == nil && err2 == nil && err3 == nil && err4 == nil {
				return Color{R: r, G: g, B: b, A: a}, nil
			}
		}
	default:
		if obj, ok := asRawObject(v); ok {
			fm, err := serdeMatchFields(obj, colorObjectKeys, "`red`, `green`, `blue`, `alpha`", false)
			if err == nil {
				rv, okR := fm["red"]
				gv, okG := fm["green"]
				bv, okB := fm["blue"]
				if okR && okG && okB {
					r, errR := serdeExpectU8(rv)
					g, errG := serdeExpectU8(gv)
					b, errB := serdeExpectU8(bv)
					a := uint8(255)
					var errA error
					if av, okA := fm["alpha"]; okA {
						a, errA = serdeExpectU8(av)
					}
					if errR == nil && errG == nil && errB == nil && errA == nil {
						return Color{R: r, G: g, B: b, A: a}, nil
					}
				}
			}
		}
	}
	return Color{}, fmt.Errorf("data did not match any variant of untagged enum InnerColor")
}

func (c Color) writeJSON(j *jsonBuf) {
	j.writeByte('[')
	j.writeUint64(uint64(c.R))
	j.writeByte(',')
	j.writeUint64(uint64(c.G))
	j.writeByte(',')
	j.writeUint64(uint64(c.B))
	j.writeByte(',')
	j.writeUint64(uint64(c.A))
	j.writeByte(']')
}

// BackgroundThrottlingPolicy mirrors BackgroundThrottlingPolicy in config.rs.
type BackgroundThrottlingPolicy string

const (
	BackgroundThrottlingDisabled BackgroundThrottlingPolicy = "disabled"
	BackgroundThrottlingSuspend  BackgroundThrottlingPolicy = "suspend"
	BackgroundThrottlingThrottle BackgroundThrottlingPolicy = "throttle"
)

func decodeBackgroundThrottlingPolicy(v any) (BackgroundThrottlingPolicy, error) {
	s, err := serdeExpectString(v)
	if err != nil {
		return "", err
	}
	switch BackgroundThrottlingPolicy(s) {
	case BackgroundThrottlingDisabled, BackgroundThrottlingSuspend, BackgroundThrottlingThrottle:
		return BackgroundThrottlingPolicy(s), nil
	default:
		return "", serdeUnknownVariant(s, "`disabled`, `suspend`, `throttle`")
	}
}

// WindowEffectsConfig mirrors WindowEffectsConfig (#[skip_serializing_none]).
type WindowEffectsConfig struct {
	Effects     []WindowEffect
	State       *WindowEffectState
	Radius      *float64
	Color       *Color
	Interactive bool
}

// Clone owns all the values that a builder can keep until the window
// is created or the event loop applies an effects change.
func (c WindowEffectsConfig) Clone() WindowEffectsConfig {
	c.Effects = slices.Clone(c.Effects)
	if c.State != nil {
		v := *c.State
		c.State = &v
	}
	if c.Radius != nil {
		v := *c.Radius
		c.Radius = &v
	}
	if c.Color != nil {
		v := *c.Color
		c.Color = &v
	}
	return c
}

var windowEffectsKeys = map[string]string{
	"effects":     "effects",
	"state":       "state",
	"radius":      "radius",
	"color":       "color",
	"interactive": "interactive",
}

func (schema WindowSchema) decodeWindowEffectsConfig(v any) (WindowEffectsConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return WindowEffectsConfig{}, err
	}
	fm, err := serdeMatchFields(m, windowEffectsKeys, "`effects`, `state`, `radius`, `color`, `interactive`", true)
	if err != nil {
		return WindowEffectsConfig{}, err
	}
	if _, present := fm["interactive"]; present && schema.Minor < 10 {
		return WindowEffectsConfig{}, fmt.Errorf("unknown field `interactive`, expected one of `effects`, `state`, `radius`, `color`")
	}
	ev, ok := fm["effects"]
	if !ok {
		return WindowEffectsConfig{}, serdeMissingField("effects")
	}
	arr, err := serdeExpectArray(ev)
	if err != nil {
		return WindowEffectsConfig{}, err
	}
	effects := make([]WindowEffect, len(arr))
	for i, item := range arr {
		s, err := serdeExpectString(item)
		if err != nil {
			return WindowEffectsConfig{}, err
		}
		if schema.Minor < 10 && (WindowEffect(s) == WindowEffectLiquidGlassRegular || WindowEffect(s) == WindowEffectLiquidGlassClear) {
			return WindowEffectsConfig{}, serdeUnknownVariant(s, strings.Replace(windowEffectVariants, "`liquidGlassRegular`, `liquidGlassClear`, ", "", 1))
		}
		if !validWindowEffects[WindowEffect(s)] {
			return WindowEffectsConfig{}, serdeUnknownVariant(s, windowEffectVariants)
		}
		effects[i] = WindowEffect(s)
	}
	out := WindowEffectsConfig{Effects: effects}
	if val, ok := fm["state"]; ok && val != nil {
		s, err := serdeExpectString(val)
		if err != nil {
			return WindowEffectsConfig{}, err
		}
		if !validWindowEffectStates[WindowEffectState(s)] {
			return WindowEffectsConfig{}, serdeUnknownVariant(s, windowEffectStateVariants)
		}
		st := WindowEffectState(s)
		out.State = &st
	}
	if val, ok := fm["radius"]; ok {
		if out.Radius, err = serdeExpectOptF64(val); err != nil {
			return WindowEffectsConfig{}, err
		}
	}
	if val, ok := fm["color"]; ok && val != nil {
		c, err := schema.Color.Decode(val)
		if err != nil {
			return WindowEffectsConfig{}, err
		}
		out.Color = &c
	}
	if val, ok := fm["interactive"]; ok {
		if out.Interactive, err = serdeExpectBool(val); err != nil {
			return WindowEffectsConfig{}, err
		}
	}
	return out, nil
}

func (c WindowEffectsConfig) writeJSON(j *jsonBuf, interactive bool) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "effects")
	j.writeByte('[')
	for i, e := range c.Effects {
		if i > 0 {
			j.writeByte(',')
		}
		j.writeString(string(e))
	}
	j.writeByte(']')
	if c.State != nil {
		j.writeFieldPrefix(&first, "state")
		j.writeString(string(*c.State))
	}
	j.writeOptF64(&first, "radius", c.Radius, true)
	if c.Color != nil {
		j.writeFieldPrefix(&first, "color")
		c.Color.writeJSON(j)
	}
	if interactive {
		j.writeFieldPrefix(&first, "interactive")
		j.writeBool(c.Interactive)
	}
	j.writeByte('}')
}

// PreventOverflowMargin mirrors PreventOverflowMargin.
type PreventOverflowMargin struct {
	Width  uint32
	Height uint32
}

// PreventOverflowConfig mirrors PreventOverflowConfig (#[serde(untagged)]).
type PreventOverflowConfig struct {
	IsMargin bool
	Enable   bool
	Margin   PreventOverflowMargin
}

func decodePreventOverflowConfig(v any) (PreventOverflowConfig, error) {
	if b, ok := v.(bool); ok {
		return PreventOverflowConfig{Enable: b}, nil
	}
	if m, ok := asRawObject(v); ok {
		fm, err := serdeMatchFields(m, map[string]string{"width": "width", "height": "height"}, "`width`, `height`", true)
		if err == nil {
			wv, okW := fm["width"]
			hv, okH := fm["height"]
			if okW && okH {
				w, errW := serdeExpectU32(wv)
				h, errH := serdeExpectU32(hv)
				if errW == nil && errH == nil {
					return PreventOverflowConfig{IsMargin: true, Margin: PreventOverflowMargin{Width: w, Height: h}}, nil
				}
			}
		}
	}
	return PreventOverflowConfig{}, fmt.Errorf("data did not match any variant of untagged enum PreventOverflowConfig")
}

func (c PreventOverflowConfig) writeJSON(j *jsonBuf) {
	if !c.IsMargin {
		j.writeBool(c.Enable)
		return
	}
	j.writeRaw(`{"width":`)
	j.writeUint64(uint64(c.Margin.Width))
	j.writeRaw(`,"height":`)
	j.writeUint64(uint64(c.Margin.Height))
	j.writeByte('}')
}

// ScrollBarStyle mirrors ScrollBarStyle.
type ScrollBarStyle string

const (
	ScrollBarStyleDefault       ScrollBarStyle = "default"
	ScrollBarStyleFluentOverlay ScrollBarStyle = "fluentOverlay"
)

func decodeScrollBarStyle(v any) (ScrollBarStyle, error) {
	s, err := serdeExpectString(v)
	if err != nil {
		return "", err
	}
	switch ScrollBarStyle(s) {
	case ScrollBarStyleDefault, ScrollBarStyleFluentOverlay:
		return ScrollBarStyle(s), nil
	default:
		return "", serdeUnknownVariant(s, "`default`, `fluentOverlay`")
	}
}

// WindowConfig mirrors WindowConfig in config.rs (#[skip_serializing_none]).
type WindowConfig struct {
	Label                            string
	Create                           bool
	URL                              WebviewUrl
	UserAgent                        *string
	DragDropEnabled                  bool
	Center                           bool
	X                                *float64
	Y                                *float64
	Width                            float64
	Height                           float64
	MinWidth                         *float64
	MinHeight                        *float64
	MaxWidth                         *float64
	MaxHeight                        *float64
	PreventOverflow                  *PreventOverflowConfig
	Resizable                        bool
	Maximizable                      bool
	Minimizable                      bool
	Closable                         bool
	Title                            string
	Fullscreen                       bool
	Focus                            bool
	Focusable                        bool
	Transparent                      bool
	Maximized                        bool
	Visible                          bool
	Decorations                      bool
	AlwaysOnBottom                   bool
	AlwaysOnTop                      bool
	VisibleOnAllWorkspaces           bool
	ContentProtected                 bool
	SkipTaskbar                      bool
	WindowClassname                  *string
	NoRedirectionBitmap              bool
	Theme                            *Theme
	TitleBarStyle                    TitleBarStyle
	TrafficLightPosition             *LogicalPosition
	HiddenTitle                      bool
	AcceptFirstMouse                 bool
	TabbingIdentifier                *string
	AdditionalBrowserArgs            *string
	Shadow                           bool
	WindowEffects                    *WindowEffectsConfig
	Incognito                        bool
	Parent                           *string
	ProxyURL                         *string
	ZoomHotkeysEnabled               bool
	BrowserExtensionsEnabled         bool
	BrowserAcceleratorKeys           bool
	UseHTTPSScheme                   bool
	Devtools                         *bool
	BackgroundColor                  *Color
	BackgroundThrottling             *BackgroundThrottlingPolicy
	JavaScriptDisabled               bool
	AllowLinkPreview                 bool
	DisableInputAccessoryView        bool
	DataDirectory                    *string
	DataStoreIdentifier              *[16]uint8
	ProfileIdentifier                *[16]uint8
	ScrollBarStyle                   ScrollBarStyle
	LimitNavigationsToAppBoundDomain bool
	ActivityName                     *string
	CreatedByActivityName            *string
	RequestedBySceneIdentifier       *string
	GeneralAutofillEnabled           bool
	OnNewWindow                      OnNewWindow
}

// DefaultWindowConfig returns WindowConfig::default().
func DefaultWindowConfig() WindowConfig {
	return WindowConfig{
		Label:                  "main",
		Create:                 true,
		URL:                    DefaultWebviewUrl(),
		DragDropEnabled:        true,
		Width:                  800.0,
		Height:                 600.0,
		Resizable:              true,
		Maximizable:            true,
		Minimizable:            true,
		Closable:               true,
		Title:                  "Tauri App",
		Focus:                  true,
		Focusable:              true,
		Visible:                true,
		Decorations:            true,
		TitleBarStyle:          DefaultTitleBarStyle(),
		Shadow:                 true,
		BrowserAcceleratorKeys: true,
		AllowLinkPreview:       true,
		ScrollBarStyle:         ScrollBarStyleDefault,
		GeneralAutofillEnabled: true,
		OnNewWindow:            OnNewWindow{Action: NewWindowDeny},
	}
}

var windowKeys = map[string]string{
	"label":                                  "label",
	"create":                                 "create",
	"url":                                    "url",
	"userAgent":                              "userAgent",
	"user-agent":                             "userAgent",
	"dragDropEnabled":                        "dragDropEnabled",
	"drag-drop-enabled":                      "dragDropEnabled",
	"center":                                 "center",
	"x":                                      "x",
	"y":                                      "y",
	"width":                                  "width",
	"height":                                 "height",
	"minWidth":                               "minWidth",
	"min-width":                              "minWidth",
	"minHeight":                              "minHeight",
	"min-height":                             "minHeight",
	"maxWidth":                               "maxWidth",
	"max-width":                              "maxWidth",
	"maxHeight":                              "maxHeight",
	"max-height":                             "maxHeight",
	"preventOverflow":                        "preventOverflow",
	"prevent-overflow":                       "preventOverflow",
	"resizable":                              "resizable",
	"maximizable":                            "maximizable",
	"minimizable":                            "minimizable",
	"closable":                               "closable",
	"title":                                  "title",
	"fullscreen":                             "fullscreen",
	"focus":                                  "focus",
	"focusable":                              "focusable",
	"transparent":                            "transparent",
	"maximized":                              "maximized",
	"visible":                                "visible",
	"decorations":                            "decorations",
	"alwaysOnBottom":                         "alwaysOnBottom",
	"always-on-bottom":                       "alwaysOnBottom",
	"alwaysOnTop":                            "alwaysOnTop",
	"always-on-top":                          "alwaysOnTop",
	"visibleOnAllWorkspaces":                 "visibleOnAllWorkspaces",
	"visible-on-all-workspaces":              "visibleOnAllWorkspaces",
	"contentProtected":                       "contentProtected",
	"content-protected":                      "contentProtected",
	"skipTaskbar":                            "skipTaskbar",
	"skip-taskbar":                           "skipTaskbar",
	"windowClassname":                        "windowClassname",
	"noRedirectionBitmap":                    "noRedirectionBitmap",
	"no-redirection-bitmap":                  "noRedirectionBitmap",
	"theme":                                  "theme",
	"titleBarStyle":                          "titleBarStyle",
	"title-bar-style":                        "titleBarStyle",
	"trafficLightPosition":                   "trafficLightPosition",
	"traffic-light-position":                 "trafficLightPosition",
	"hiddenTitle":                            "hiddenTitle",
	"hidden-title":                           "hiddenTitle",
	"acceptFirstMouse":                       "acceptFirstMouse",
	"accept-first-mouse":                     "acceptFirstMouse",
	"tabbingIdentifier":                      "tabbingIdentifier",
	"tabbing-identifier":                     "tabbingIdentifier",
	"additionalBrowserArgs":                  "additionalBrowserArgs",
	"additional-browser-args":                "additionalBrowserArgs",
	"shadow":                                 "shadow",
	"windowEffects":                          "windowEffects",
	"window-effects":                         "windowEffects",
	"incognito":                              "incognito",
	"parent":                                 "parent",
	"proxyUrl":                               "proxyUrl",
	"proxy-url":                              "proxyUrl",
	"zoomHotkeysEnabled":                     "zoomHotkeysEnabled",
	"zoom-hotkeys-enabled":                   "zoomHotkeysEnabled",
	"browserAcceleratorKeys":                 "browserAcceleratorKeys",
	"browser-accelerator-keys":               "browserAcceleratorKeys",
	"browserExtensionsEnabled":               "browserExtensionsEnabled",
	"browser-extensions-enabled":             "browserExtensionsEnabled",
	"useHttpsScheme":                         "useHttpsScheme",
	"use-https-scheme":                       "useHttpsScheme",
	"devtools":                               "devtools",
	"backgroundColor":                        "backgroundColor",
	"background-color":                       "backgroundColor",
	"backgroundThrottling":                   "backgroundThrottling",
	"background-throttling":                  "backgroundThrottling",
	"javascriptDisabled":                     "javascriptDisabled",
	"javascript-disabled":                    "javascriptDisabled",
	"allowLinkPreview":                       "allowLinkPreview",
	"allow-link-preview":                     "allowLinkPreview",
	"disableInputAccessoryView":              "disableInputAccessoryView",
	"disable-input-accessory-view":           "disableInputAccessoryView",
	"disable_input_accessory_view":           "disableInputAccessoryView",
	"dataDirectory":                          "dataDirectory",
	"data-directory":                         "dataDirectory",
	"dataStoreIdentifier":                    "dataStoreIdentifier",
	"profileIdentifier":                      "profileIdentifier",
	"data-store-identifier":                  "dataStoreIdentifier",
	"profile-identifier":                     "profileIdentifier",
	"scrollBarStyle":                         "scrollBarStyle",
	"scroll-bar-style":                       "scrollBarStyle",
	"limitNavigationsToAppBoundDomains":      "limitNavigationsToAppBoundDomains",
	"limit-navigations-to-app-bound-domains": "limitNavigationsToAppBoundDomains",
	"activityName":                           "activityName",
	"activity-name":                          "activityName",
	"createdByActivityName":                  "createdByActivityName",
	"created-by-activity-name":               "createdByActivityName",
	"requestedBySceneIdentifier":             "requestedBySceneIdentifier",
	"requested-by-scene-identifier":          "requestedBySceneIdentifier",
	"onNewWindow":                            "onNewWindow",
	"on-new-window":                          "onNewWindow",
	"generalAutofillEnabled":                 "generalAutofillEnabled",
	"general-autofill-enabled":               "generalAutofillEnabled",
}

// DecodeWindowConfig parses a JSON object into a typed WindowConfig using
// serde-compatible field validation (including unknown-field rejection).
func DecodeWindowConfig(data []byte) (WindowConfig, error) {
	return currentWindowSchema.DecodeWindowConfig(data)
}

// DecodeWindowConfig validates the window using the locked tauri-utils format.
func (schema WindowSchema) DecodeWindowConfig(data []byte) (WindowConfig, error) {
	v, err := serdejson.Parse(data)
	if err != nil {
		return WindowConfig{}, err
	}
	switch x := v.(type) {
	case *serdejson.Object:
		return schema.decodeWindowConfig(x)
	case []any:
		return WindowConfig{}, fmt.Errorf("invalid length %d, expected struct WindowConfig with 63 elements", len(x))
	default:
		return WindowConfig{}, fmt.Errorf("invalid type: %s, expected struct WindowConfig", serdeTypeName(v))
	}
}

func (schema WindowSchema) decodeWindowConfig(v any) (WindowConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return WindowConfig{}, err
	}
	if schema.Minor < currentWindowSchema.Minor {
		for _, pair := range m.Pairs {
			if name, ok := windowKeys[pair.Key]; ok && !schema.HasField(name) {
				return WindowConfig{}, fmt.Errorf("unknown field `%s` in tauri-utils 2.%d", pair.Key, schema.Minor)
			}
		}
	}
	fm, err := serdeMatchFields(m, windowKeys, "`label`, `create`, `url`, `user-agent`, `userAgent`, `drag-drop-enabled`, `dragDropEnabled`, `center`, `x`, `y`, `width`, `height`, `min-width`, `minWidth`, `min-height`, `minHeight`, `max-width`, `maxWidth`, `max-height`, `maxHeight`, `prevent-overflow`, `preventOverflow`, `resizable`, `maximizable`, `minimizable`, `closable`, `title`, `fullscreen`, `focus`, `focusable`, `transparent`, `maximized`, `visible`, `decorations`, `always-on-bottom`, `alwaysOnBottom`, `always-on-top`, `alwaysOnTop`, `visible-on-all-workspaces`, `visibleOnAllWorkspaces`, `content-protected`, `contentProtected`, `skip-taskbar`, `skipTaskbar`, `windowClassname`, `no-redirection-bitmap`, `noRedirectionBitmap`, `theme`, `title-bar-style`, `titleBarStyle`, `traffic-light-position`, `trafficLightPosition`, `hidden-title`, `hiddenTitle`, `accept-first-mouse`, `acceptFirstMouse`, `tabbing-identifier`, `tabbingIdentifier`, `additional-browser-args`, `additionalBrowserArgs`, `shadow`, `window-effects`, `windowEffects`, `incognito`, `parent`, `proxy-url`, `proxyUrl`, `zoom-hotkeys-enabled`, `zoomHotkeysEnabled`, `browser-extensions-enabled`, `browserExtensionsEnabled`, `browser-accelerator-keys`, `browserAcceleratorKeys`, `use-https-scheme`, `useHttpsScheme`, `devtools`, `background-color`, `backgroundColor`, `background-throttling`, `backgroundThrottling`, `javascript-disabled`, `javascriptDisabled`, `allow-link-preview`, `allowLinkPreview`, `disable-input-accessory-view`, `disableInputAccessoryView`, `disable_input_accessory_view`, `data-directory`, `dataDirectory`, `data-store-identifier`, `dataStoreIdentifier`, `profile-identifier`, `profileIdentifier`, `scroll-bar-style`, `scrollBarStyle`, `limit-navigations-to-app-bound-domains`, `limitNavigationsToAppBoundDomains`, `activity-name`, `activityName`, `created-by-activity-name`, `createdByActivityName`, `requested-by-scene-identifier`, `requestedBySceneIdentifier`, `general-autofill-enabled`, `generalAutofillEnabled`, `on-new-window`, `onNewWindow`", true)
	if err != nil {
		return WindowConfig{}, err
	}
	out := DefaultWindowConfig()
	if val, ok := fm["label"]; ok {
		if out.Label, err = serdeExpectString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["create"]; ok {
		if out.Create, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["url"]; ok {
		if out.URL, err = decodeWebviewUrl(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["userAgent"]; ok {
		if out.UserAgent, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["dragDropEnabled"]; ok {
		if out.DragDropEnabled, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["center"]; ok {
		if out.Center, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["x"]; ok {
		if out.X, err = serdeExpectOptF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["y"]; ok {
		if out.Y, err = serdeExpectOptF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["width"]; ok {
		if out.Width, err = serdeExpectF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["height"]; ok {
		if out.Height, err = serdeExpectF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["minWidth"]; ok {
		if out.MinWidth, err = serdeExpectOptF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["minHeight"]; ok {
		if out.MinHeight, err = serdeExpectOptF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["maxWidth"]; ok {
		if out.MaxWidth, err = serdeExpectOptF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["maxHeight"]; ok {
		if out.MaxHeight, err = serdeExpectOptF64(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["preventOverflow"]; ok && val != nil {
		po, err := decodePreventOverflowConfig(val)
		if err != nil {
			return WindowConfig{}, err
		}
		out.PreventOverflow = &po
	}
	if val, ok := fm["resizable"]; ok {
		if out.Resizable, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["maximizable"]; ok {
		if out.Maximizable, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["minimizable"]; ok {
		if out.Minimizable, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["closable"]; ok {
		if out.Closable, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["title"]; ok {
		if out.Title, err = serdeExpectString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["fullscreen"]; ok {
		if out.Fullscreen, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["focus"]; ok {
		if out.Focus, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["focusable"]; ok {
		if out.Focusable, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["transparent"]; ok {
		if out.Transparent, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["maximized"]; ok {
		if out.Maximized, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["visible"]; ok {
		if out.Visible, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["decorations"]; ok {
		if out.Decorations, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["alwaysOnBottom"]; ok {
		if out.AlwaysOnBottom, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["alwaysOnTop"]; ok {
		if out.AlwaysOnTop, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["visibleOnAllWorkspaces"]; ok {
		if out.VisibleOnAllWorkspaces, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["contentProtected"]; ok {
		if out.ContentProtected, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["skipTaskbar"]; ok {
		if out.SkipTaskbar, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["windowClassname"]; ok {
		if out.WindowClassname, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["noRedirectionBitmap"]; ok {
		if out.NoRedirectionBitmap, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["theme"]; ok && val != nil {
		s, err := serdeExpectString(val)
		if err != nil {
			return WindowConfig{}, err
		}
		t := ParseTheme(s)
		out.Theme = &t
	}
	if val, ok := fm["titleBarStyle"]; ok {
		s, err := serdeExpectString(val)
		if err != nil {
			return WindowConfig{}, err
		}
		out.TitleBarStyle = ParseTitleBarStyle(s)
	}
	if val, ok := fm["trafficLightPosition"]; ok && val != nil {
		p, err := decodeLogicalPosition(val)
		if err != nil {
			return WindowConfig{}, err
		}
		out.TrafficLightPosition = &p
	}
	if val, ok := fm["hiddenTitle"]; ok {
		if out.HiddenTitle, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["acceptFirstMouse"]; ok {
		if out.AcceptFirstMouse, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["tabbingIdentifier"]; ok {
		if out.TabbingIdentifier, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["additionalBrowserArgs"]; ok {
		if out.AdditionalBrowserArgs, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["shadow"]; ok {
		if out.Shadow, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["windowEffects"]; ok && val != nil {
		we, err := schema.decodeWindowEffectsConfig(val)
		if err != nil {
			return WindowConfig{}, err
		}
		out.WindowEffects = &we
	}
	if val, ok := fm["incognito"]; ok {
		if out.Incognito, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["parent"]; ok {
		if out.Parent, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["proxyUrl"]; ok && val != nil {
		s, err := serdeExpectString(val)
		if err != nil {
			return WindowConfig{}, err
		}
		u, err := parseAbsoluteURL(s)
		if err != nil {
			return WindowConfig{}, err
		}
		out.ProxyURL = &u
	}
	if val, ok := fm["zoomHotkeysEnabled"]; ok {
		if out.ZoomHotkeysEnabled, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["browserAcceleratorKeys"]; ok {
		if out.BrowserAcceleratorKeys, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["browserExtensionsEnabled"]; ok {
		if out.BrowserExtensionsEnabled, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["useHttpsScheme"]; ok {
		if out.UseHTTPSScheme, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["devtools"]; ok {
		if out.Devtools, err = serdeExpectOptBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["backgroundColor"]; ok && val != nil {
		c, err := schema.Color.Decode(val)
		if err != nil {
			return WindowConfig{}, err
		}
		out.BackgroundColor = &c
	}
	if val, ok := fm["backgroundThrottling"]; ok && val != nil {
		bt, err := decodeBackgroundThrottlingPolicy(val)
		if err != nil {
			return WindowConfig{}, err
		}
		out.BackgroundThrottling = &bt
	}
	if val, ok := fm["javascriptDisabled"]; ok {
		if out.JavaScriptDisabled, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["allowLinkPreview"]; ok {
		if out.AllowLinkPreview, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["disableInputAccessoryView"]; ok {
		if out.DisableInputAccessoryView, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["dataDirectory"]; ok {
		if out.DataDirectory, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	for _, field := range []struct {
		name string
		dst  **[16]byte
	}{
		{"dataStoreIdentifier", &out.DataStoreIdentifier},
		{"profileIdentifier", &out.ProfileIdentifier},
	} {
		val := fm[field.name]
		if val == nil {
			continue
		}
		arr, err := serdeExpectArray(val)
		if err != nil {
			return WindowConfig{}, err
		}
		if len(arr) != 16 {
			return WindowConfig{}, fmt.Errorf("invalid length %d, expected an array of length 16", len(arr))
		}
		var id [16]uint8
		for i := 0; i < 16; i++ {
			b, err := serdeExpectU8(arr[i])
			if err != nil {
				return WindowConfig{}, err
			}
			id[i] = b
		}
		*field.dst = &id
	}
	if val, ok := fm["scrollBarStyle"]; ok {
		if out.ScrollBarStyle, err = decodeScrollBarStyle(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["limitNavigationsToAppBoundDomains"]; ok {
		if out.LimitNavigationsToAppBoundDomain, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["activityName"]; ok {
		if out.ActivityName, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["createdByActivityName"]; ok {
		if out.CreatedByActivityName, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["requestedBySceneIdentifier"]; ok {
		if out.RequestedBySceneIdentifier, err = serdeExpectOptString(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["onNewWindow"]; ok {
		if out.OnNewWindow, err = decodeOnNewWindow(val); err != nil {
			return WindowConfig{}, err
		}
	}
	if val, ok := fm["generalAutofillEnabled"]; ok {
		if out.GeneralAutofillEnabled, err = serdeExpectBool(val); err != nil {
			return WindowConfig{}, err
		}
	}
	return out, nil
}

func (c WindowConfig) writeJSON(j *jsonBuf) { c.writeForSchema(j, nil) }

// MarshalWindowConfig preserves the fields and defaults of a command's
// resolved tauri-utils release. Untargeted config files retain their
// existing compatibility defaults.
func (s WindowSchema) MarshalWindowConfig(c WindowConfig) ([]byte, error) {
	var j jsonBuf
	c.writeForSchema(&j, &s)
	return j.b.Bytes(), nil
}

func (c WindowConfig) writeForSchema(j *jsonBuf, s *WindowSchema) {
	has := func(field string) bool { return s == nil || s.HasField(field) }
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "label")
	j.writeString(c.Label)
	j.writeFieldPrefix(&first, "create")
	j.writeBool(c.Create)
	j.writeFieldPrefix(&first, "url")
	c.URL.writeJSON(j)
	j.writeOptString(&first, "userAgent", c.UserAgent, true)
	j.writeFieldPrefix(&first, "dragDropEnabled")
	j.writeBool(c.DragDropEnabled)
	j.writeFieldPrefix(&first, "center")
	j.writeBool(c.Center)
	j.writeOptF64(&first, "x", c.X, true)
	j.writeOptF64(&first, "y", c.Y, true)
	j.writeFieldPrefix(&first, "width")
	j.writeF64(c.Width)
	j.writeFieldPrefix(&first, "height")
	j.writeF64(c.Height)
	j.writeOptF64(&first, "minWidth", c.MinWidth, true)
	j.writeOptF64(&first, "minHeight", c.MinHeight, true)
	j.writeOptF64(&first, "maxWidth", c.MaxWidth, true)
	j.writeOptF64(&first, "maxHeight", c.MaxHeight, true)
	if c.PreventOverflow != nil && has("preventOverflow") {
		j.writeFieldPrefix(&first, "preventOverflow")
		c.PreventOverflow.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "resizable")
	j.writeBool(c.Resizable)
	j.writeFieldPrefix(&first, "maximizable")
	j.writeBool(c.Maximizable)
	j.writeFieldPrefix(&first, "minimizable")
	j.writeBool(c.Minimizable)
	j.writeFieldPrefix(&first, "closable")
	j.writeBool(c.Closable)
	j.writeFieldPrefix(&first, "title")
	j.writeString(c.Title)
	j.writeFieldPrefix(&first, "fullscreen")
	j.writeBool(c.Fullscreen)
	j.writeFieldPrefix(&first, "focus")
	j.writeBool(c.Focus)
	if has("focusable") {
		j.writeFieldPrefix(&first, "focusable")
		j.writeBool(c.Focusable)
	}
	j.writeFieldPrefix(&first, "transparent")
	j.writeBool(c.Transparent)
	j.writeFieldPrefix(&first, "maximized")
	j.writeBool(c.Maximized)
	j.writeFieldPrefix(&first, "visible")
	j.writeBool(c.Visible)
	j.writeFieldPrefix(&first, "decorations")
	j.writeBool(c.Decorations)
	j.writeFieldPrefix(&first, "alwaysOnBottom")
	j.writeBool(c.AlwaysOnBottom)
	j.writeFieldPrefix(&first, "alwaysOnTop")
	j.writeBool(c.AlwaysOnTop)
	j.writeFieldPrefix(&first, "visibleOnAllWorkspaces")
	j.writeBool(c.VisibleOnAllWorkspaces)
	j.writeFieldPrefix(&first, "contentProtected")
	j.writeBool(c.ContentProtected)
	j.writeFieldPrefix(&first, "skipTaskbar")
	j.writeBool(c.SkipTaskbar)
	if has("windowClassname") {
		j.writeOptString(&first, "windowClassname", c.WindowClassname, true)
	}
	if has("noRedirectionBitmap") {
		j.writeFieldPrefix(&first, "noRedirectionBitmap")
		j.writeBool(c.NoRedirectionBitmap)
	}
	if c.Theme != nil {
		j.writeFieldPrefix(&first, "theme")
		j.writeString(c.Theme.String())
	}
	j.writeFieldPrefix(&first, "titleBarStyle")
	j.writeString(c.TitleBarStyle.String())
	if c.TrafficLightPosition != nil && has("trafficLightPosition") {
		j.writeFieldPrefix(&first, "trafficLightPosition")
		c.TrafficLightPosition.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "hiddenTitle")
	j.writeBool(c.HiddenTitle)
	j.writeFieldPrefix(&first, "acceptFirstMouse")
	j.writeBool(c.AcceptFirstMouse)
	j.writeOptString(&first, "tabbingIdentifier", c.TabbingIdentifier, true)
	j.writeOptString(&first, "additionalBrowserArgs", c.AdditionalBrowserArgs, true)
	j.writeFieldPrefix(&first, "shadow")
	j.writeBool(c.Shadow)
	if c.WindowEffects != nil {
		j.writeFieldPrefix(&first, "windowEffects")
		c.WindowEffects.writeJSON(j, s == nil || s.Minor >= 10)
	}
	j.writeFieldPrefix(&first, "incognito")
	j.writeBool(c.Incognito)
	j.writeOptString(&first, "parent", c.Parent, true)
	j.writeOptString(&first, "proxyUrl", c.ProxyURL, true)
	j.writeFieldPrefix(&first, "zoomHotkeysEnabled")
	j.writeBool(c.ZoomHotkeysEnabled)
	j.writeFieldPrefix(&first, "browserExtensionsEnabled")
	j.writeBool(c.BrowserExtensionsEnabled)
	// Preserve the 2.12 serialization when the 2.13 option is at its default.
	if (s == nil && !c.BrowserAcceleratorKeys) || (s != nil && s.HasField("browserAcceleratorKeys")) {
		j.writeFieldPrefix(&first, "browserAcceleratorKeys")
		j.writeBool(c.BrowserAcceleratorKeys)
	}
	if has("useHttpsScheme") {
		j.writeFieldPrefix(&first, "useHttpsScheme")
		j.writeBool(c.UseHTTPSScheme)
	}
	if has("devtools") {
		j.writeOptBool(&first, "devtools", c.Devtools, true)
	}
	if c.BackgroundColor != nil && has("backgroundColor") {
		j.writeFieldPrefix(&first, "backgroundColor")
		c.BackgroundColor.writeJSON(j)
	}
	if c.BackgroundThrottling != nil && has("backgroundThrottling") {
		j.writeFieldPrefix(&first, "backgroundThrottling")
		j.writeString(string(*c.BackgroundThrottling))
	}
	if has("javascriptDisabled") {
		j.writeFieldPrefix(&first, "javascriptDisabled")
		j.writeBool(c.JavaScriptDisabled)
	}
	if has("allowLinkPreview") {
		j.writeFieldPrefix(&first, "allowLinkPreview")
		j.writeBool(c.AllowLinkPreview)
	}
	if has("disableInputAccessoryView") {
		j.writeFieldPrefix(&first, "disableInputAccessoryView")
		j.writeBool(c.DisableInputAccessoryView)
	}
	if has("dataDirectory") {
		j.writeOptString(&first, "dataDirectory", c.DataDirectory, true)
	}
	writeID := func(name string, id *[16]byte) {
		if id == nil {
			return
		}
		j.writeFieldPrefix(&first, name)
		j.writeByte('[')
		for i, b := range *id {
			if i > 0 {
				j.writeByte(',')
			}
			j.writeUint64(uint64(b))
		}
		j.writeByte(']')
	}
	if has("dataStoreIdentifier") {
		writeID("dataStoreIdentifier", c.DataStoreIdentifier)
	}
	if has("profileIdentifier") {
		writeID("profileIdentifier", c.ProfileIdentifier)
	}
	if has("scrollBarStyle") {
		j.writeFieldPrefix(&first, "scrollBarStyle")
		j.writeString(string(c.ScrollBarStyle))
	}
	if has("limitNavigationsToAppBoundDomains") {
		j.writeFieldPrefix(&first, "limitNavigationsToAppBoundDomains")
		j.writeBool(c.LimitNavigationsToAppBoundDomain)
	}
	if has("activityName") {
		j.writeOptString(&first, "activityName", c.ActivityName, true)
	}
	if has("createdByActivityName") {
		j.writeOptString(&first, "createdByActivityName", c.CreatedByActivityName, true)
	}
	if has("requestedBySceneIdentifier") {
		j.writeOptString(&first, "requestedBySceneIdentifier", c.RequestedBySceneIdentifier, true)
	}
	if has("generalAutofillEnabled") {
		j.writeFieldPrefix(&first, "generalAutofillEnabled")
		j.writeBool(c.GeneralAutofillEnabled)
	}
	if (s == nil && c.OnNewWindow.Action != "" && c.OnNewWindow.Action != NewWindowDeny) || (s != nil && s.HasField("onNewWindow")) {
		j.writeFieldPrefix(&first, "onNewWindow")
		c.OnNewWindow.writeJSON(j)
	}
	j.writeByte('}')
}

// MarshalJSON marshals WindowConfig deterministically matching serde_json::to_string.
func (c WindowConfig) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	c.writeJSON(&j)
	return j.b.Bytes(), nil
}
