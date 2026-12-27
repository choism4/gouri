package core

import "encoding/json"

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
	BrowserExtensionsEnabled  bool             `json:"browserExtensionsEnabled,omitempty"`
	Devtools                  *bool            `json:"devtools,omitempty"`
	JavaScriptDisabled        bool             `json:"javascriptDisabled,omitempty"`
	AllowLinkPreview          *bool            `json:"allowLinkPreview,omitempty"`
	DisableInputAccessoryView bool             `json:"disableInputAccessoryView,omitempty"`
	DataDirectory             *string          `json:"dataDirectory,omitempty"`
	// Keep the JSON byte array intact until the runtime validates all 16 bytes.
	DataStoreIdentifier               *json.RawMessage `json:"dataStoreIdentifier,omitempty"`
	ScrollBarStyle                    string           `json:"scrollBarStyle,omitempty"`
	LimitNavigationsToAppBoundDomains bool             `json:"limitNavigationsToAppBoundDomains,omitempty"`
	ActivityName                      *string          `json:"activityName,omitempty"`
	CreatedByActivityName             *string          `json:"createdByActivityName,omitempty"`
	RequestedBySceneIdentifier        *string          `json:"requestedBySceneIdentifier,omitempty"`
	GeneralAutofillEnabled            *bool            `json:"generalAutofillEnabled,omitempty"`
}

// Keep the exported Go string while distinguishing an explicit empty user
// agent from the absence of the setting in a Tauri project.
type windowWire WindowOptions

func (w WindowOptions) MarshalJSON() ([]byte, error) {
	if w.UserAgent != "" || !w.EmptyUserAgent {
		return json.Marshal(windowWire(w))
	}
	return json.Marshal(struct {
		windowWire
		UserAgent string `json:"userAgent"`
	}{windowWire: windowWire(w)})
}

func (w *WindowOptions) UnmarshalJSON(data []byte) error {
	v := struct {
		*windowWire
		UserAgent *string `json:"userAgent"`
	}{windowWire: (*windowWire)(w)}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	w.EmptyUserAgent = v.UserAgent != nil && *v.UserAgent == ""
	if v.UserAgent != nil {
		w.UserAgent = *v.UserAgent
	}
	return nil
}
