package core

import (
	"encoding/json"
	"math"
)

// WindowBehavior carries Tauri's additional window and webview options through
// the same config path for startup windows and windows created later. Pointer
// fields distinguish omitted values from explicit zeroes, false and empty text.
type WindowBehavior struct {
	X         *float64 `json:"x,omitempty"`
	Y         *float64 `json:"y,omitempty"`
	MaxWidth  *float64 `json:"maxWidth,omitempty"`
	MaxHeight *float64 `json:"maxHeight,omitempty"`
	// PreventOverflow accepts a boolean or an object with physical pixel margins.
	PreventOverflow           *json.RawMessage `json:"preventOverflow,omitempty"`
	Closable                  *bool            `json:"closable,omitempty"`
	Focus                     *bool            `json:"focus,omitempty"`
	Focusable                 *bool            `json:"focusable,omitempty"`
	Maximized                 bool             `json:"maximized,omitempty"`
	AlwaysOnBottom            bool             `json:"alwaysOnBottom,omitempty"`
	VisibleOnAllWorkspaces    bool             `json:"visibleOnAllWorkspaces,omitempty"`
	ContentProtected          bool             `json:"contentProtected,omitempty"`
	WindowClassname           *string          `json:"windowClassname,omitempty"`
	NoRedirectionBitmap       bool             `json:"noRedirectionBitmap,omitempty"`
	TabbingIdentifier         *string          `json:"tabbingIdentifier,omitempty"`
	AdditionalBrowserArgs     *string          `json:"additionalBrowserArgs,omitempty"`
	Incognito                 bool             `json:"incognito,omitempty"`
	Parent                    *string          `json:"parent,omitempty"`
	ProxyURL                  *string          `json:"proxyUrl,omitempty"`
	ZoomHotkeysEnabled        bool             `json:"zoomHotkeysEnabled,omitempty"`
	BrowserAcceleratorKeys    *bool            `json:"browserAcceleratorKeys,omitempty"`
	BrowserExtensionsEnabled  bool             `json:"browserExtensionsEnabled,omitempty"`
	Devtools                  *bool            `json:"devtools,omitempty"`
	JavaScriptDisabled        bool             `json:"javascriptDisabled,omitempty"`
	AllowLinkPreview          *bool            `json:"allowLinkPreview,omitempty"`
	DisableInputAccessoryView bool             `json:"disableInputAccessoryView,omitempty"`
	DataDirectory             *string          `json:"dataDirectory,omitempty"`
	// Keep the JSON byte array intact until the runtime validates all 16 bytes.
	DataStoreIdentifier               *json.RawMessage `json:"dataStoreIdentifier,omitempty"`
	ProfileIdentifier                 *json.RawMessage `json:"profileIdentifier,omitempty"`
	ScrollBarStyle                    string           `json:"scrollBarStyle,omitempty"`
	LimitNavigationsToAppBoundDomains bool             `json:"limitNavigationsToAppBoundDomains,omitempty"`
	ActivityName                      *string          `json:"activityName,omitempty"`
	CreatedByActivityName             *string          `json:"createdByActivityName,omitempty"`
	RequestedBySceneIdentifier        *string          `json:"requestedBySceneIdentifier,omitempty"`
	OnNewWindow                       *json.RawMessage `json:"onNewWindow,omitempty"`
	GeneralAutofillEnabled            *bool            `json:"generalAutofillEnabled,omitempty"`
}

// WindowDimensions are the logical dimensions historically exposed as
// integer fields of WindowOptions. A nil dimension is unspecified.
type WindowDimensions struct {
	Width     *float64 `json:"width,omitempty"`
	Height    *float64 `json:"height,omitempty"`
	MinWidth  *float64 `json:"minWidth,omitempty"`
	MinHeight *float64 `json:"minHeight,omitempty"`
}

func (d *WindowDimensions) dropZeroes() {
	for _, p := range []**float64{&d.Width, &d.Height, &d.MinWidth, &d.MinHeight} {
		if *p != nil && **p == 0 {
			*p = nil
		}
	}
}

// SetLogicalSize preserves the original numbers for the native runtime.
// Integer callers continue to see the nearest whole logical pixel.
func (w *WindowOptions) SetLogicalSize(d WindowDimensions) {
	split := func(value *float64) (int, *float64) {
		if value == nil {
			return 0, nil
		}
		n := int(math.Round(*value))
		if n != 0 && float64(n) == *value {
			return n, nil
		}
		return n, value
	}
	w.Width, w.ExactSize.Width = split(d.Width)
	w.Height, w.ExactSize.Height = split(d.Height)
	w.MinWidth, w.ExactSize.MinWidth = split(d.MinWidth)
	w.MinHeight, w.ExactSize.MinHeight = split(d.MinHeight)
}

// LogicalSize applies any edits made through the public integer fields.
func (w WindowOptions) LogicalSize() WindowDimensions {
	value := func(n int, original *float64) *float64 {
		if original != nil && int(math.Round(*original)) == n {
			precise := *original
			return &precise
		}
		if n == 0 {
			return nil
		}
		v := float64(n)
		return &v
	}
	return WindowDimensions{
		Width: value(w.Width, w.ExactSize.Width), Height: value(w.Height, w.ExactSize.Height),
		MinWidth: value(w.MinWidth, w.ExactSize.MinWidth), MinHeight: value(w.MinHeight, w.ExactSize.MinHeight),
	}
}

// The wire representation shares the four logical fields with the Tauri
// config reader. They shadow the integer fields one level deeper.
type windowWire WindowOptions
type windowBase struct{ *windowWire }
type windowJSON struct {
	windowBase
	WindowDimensions
	UserAgent *string `json:"userAgent,omitempty"`
}

func (w WindowOptions) MarshalJSON() ([]byte, error) {
	if w.ExactSize == (WindowDimensions{}) && !w.EmptyUserAgent {
		return json.Marshal(windowWire(w))
	}
	v := windowJSON{
		windowBase:       windowBase{(*windowWire)(&w)},
		WindowDimensions: w.LogicalSize(),
	}
	if w.UserAgent != "" || w.EmptyUserAgent {
		v.UserAgent = &w.UserAgent
	}
	return json.Marshal(v)
}

func (w *WindowOptions) UnmarshalJSON(data []byte) error {
	v := windowJSON{windowBase: windowBase{(*windowWire)(w)}, WindowDimensions: w.LogicalSize()}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	w.SetLogicalSize(v.WindowDimensions)
	w.EmptyUserAgent = v.UserAgent != nil && *v.UserAgent == ""
	if v.UserAgent != nil {
		w.UserAgent = *v.UserAgent
	}
	return nil
}
