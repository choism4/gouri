// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntime

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// recording is what testdata/recorder wrote with the published crates.
var recording = func() (r struct {
	Defaults            map[string]any
	Setters             [][2]any
	Configs             [][2]any
	Labels              [][3]any
	AlphanumericCount   int
	Errors              map[string]string
	SendError           string
	LabelPanic          string
	PermissionKinds     [][2]any
	PermissionResponses [][2]any
	Order               map[string][]int
	WindowIDOrder       []bool
	Decode              map[string][][3]any
	EncodeLogical       [][4]string
	EncodePhysical      [][5]any
}) {
	data, err := os.ReadFile("testdata/recording.json")
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if err != nil {
		panic(err)
	}
	return r
}()

// asJSON makes v comparable with a part of the recording.
func asJSON(v any) any {
	var out any
	if err := json.Unmarshal(must(json.Marshal(v)), &out); err != nil {
		panic(err)
	}
	return out
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	got = asJSON(got)
	g, gok := got.(map[string]any)
	w, wok := want.(map[string]any)
	if gok && wok && len(g) == len(w) {
		for k := range w {
			same(t, what+"."+k, g[k], w[k])
		}
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %v, tauri-runtime has %v", what, got, want)
	}
}

// configPart writes types of tauriutils as their Serialize does: they can only be written as a part
// of a whole configuration.
func configPart(set func(*tauriutils.WindowConfig), key string) any {
	window := tauriutils.DefaultWindowConfig()
	set(&window)
	config := tauriutils.DefaultConfig()
	config.App.Windows = []tauriutils.WindowConfig{window}
	var out struct {
		App struct{ Windows []map[string]any }
	}
	if err := json.Unmarshal([]byte(tauriutils.MarshalConfigJSON(config)), &out); err != nil {
		panic(err)
	}
	return out.App.Windows[0][key]
}

func attributesJSON(a WebviewAttributes) map[string]any {
	scripts := []any{}
	for _, s := range a.InitializationScripts {
		scripts = append(scripts, []any{s.Script, s.ForMainFrameOnly})
	}
	var proxy, position, identifier any
	if a.ProxyURL != nil {
		proxy = a.ProxyURL.AsStr()
	}
	if a.TrafficLightPosition != nil {
		position = json.RawMessage(must(appendPosition(nil, a.TrafficLightPosition)))
	}
	if a.DataStoreIdentifier != nil {
		identifier = a.DataStoreIdentifier
	}
	return map[string]any{
		"url":                      configPart(func(c *tauriutils.WindowConfig) { c.URL = a.URL }, "url"),
		"userAgent":                a.UserAgent,
		"initializationScripts":    scripts,
		"dataDirectory":            a.DataDirectory,
		"dragDropHandlerEnabled":   a.DragDropHandlerEnabled,
		"clipboard":                a.Clipboard,
		"acceptFirstMouse":         a.AcceptFirstMouse,
		"additionalBrowserArgs":    a.AdditionalBrowserArgs,
		"windowEffects":            configPart(func(c *tauriutils.WindowConfig) { c.WindowEffects = a.WindowEffects }, "windowEffects"),
		"incognito":                a.Incognito,
		"transparent":              a.Transparent,
		"focus":                    a.Focus,
		"bounds":                   a.Bounds,
		"autoResize":               a.AutoResize,
		"proxyUrl":                 proxy,
		"zoomHotkeysEnabled":       a.ZoomHotkeysEnabled,
		"browserExtensionsEnabled": a.BrowserExtensionsEnabled,
		"extensionsPath":           a.ExtensionsPath,
		"dataStoreIdentifier":      identifier,
		"useHttpsScheme":           a.UseHTTPSScheme,
		"devtools":                 a.Devtools,
		"backgroundColor":          configPart(func(c *tauriutils.WindowConfig) { c.BackgroundColor = a.BackgroundColor }, "backgroundColor"),
		"trafficLightPosition":     position,
		"backgroundThrottling":     a.BackgroundThrottling,
		"javascriptDisabled":       a.JavaScriptDisabled,
		"allowLinkPreview":         a.AllowLinkPreview,
		"scrollBarStyle":           a.ScrollBarStyle,
		"generalAutofillEnabled":   a.GeneralAutofillEnabled,
		"webviewConfiguration":     a.WebviewConfiguration.Get() != nil,
	}
}

// onMacOS answers as the system of the recording.
func onMacOS(t *testing.T) {
	old := goos
	goos = "darwin"
	t.Cleanup(func() { goos = old })
}

func TestDefaultsMatchTauri(t *testing.T) {
	onMacOS(t)
	text := func(v any) string { return string(must(json.Marshal(v))) }
	p := pendingWebview("main")
	attributes := NewWebviewAttributes(tauriutils.DefaultWebviewUrl())
	same(t, "defaults", map[string]any{
		"WebviewAttributes": attributesJSON(attributes),
		"PendingWebview": map[string]any{
			"label":              p.Label,
			"attributes":         attributesJSON(p.WebviewAttributes),
			"uriSchemeProtocols": len(p.UriSchemeProtocols),
			"url":                p.URL,
			"handlers": []bool{
				p.IpcHandler != nil, p.NavigationHandler != nil, p.NewWindowHandler != nil,
				p.DocumentTitleChangedHandler != nil, p.WebResourceRequestHandler != nil,
				p.OnPageLoadHandler != nil, p.DownloadHandler != nil, p.PermissionRequestHandler != nil,
				p.OnWebContentProcessTerminateHandler != nil,
			},
		},
		"ScrollBarStyle":        ScrollBarStyle(0),
		"DeviceEventFilter":     DefaultDeviceEventFilter(),
		"CursorIcon":            CursorIcon(0),
		"PermissionResponse":    DefaultPermissionResponse(),
		"WindowSizeConstraints": text(WindowSizeConstraints{}),
		"Rect":                  text(DefaultRect()),
		"PhysicalRect":          text(DefaultPhysicalRect()),
		"LogicalRect":           text(DefaultLogicalRect()),
	}, any(recording.Defaults))

	// What the recording cannot have, because it does not exist on macOS, is none.
	if a := attributes; a.Environment.Get() != nil || a.RelatedView.Get() != nil || a.InputAccessoryViewBuilder != nil ||
		a.LimitNavigationsToAppBoundDomains || p.OnWebviewCreated != nil {
		t.Errorf("%+v", a)
	}
}

func TestSettersMatchTauri(t *testing.T) {
	onMacOS(t)
	yes, radius, state := false, 1.5, tauriutils.WindowEffectStateInactive
	throttle := tauriutils.BackgroundThrottlingThrottle
	setters := []func(WebviewAttributes) WebviewAttributes{
		func(a WebviewAttributes) WebviewAttributes { return a.WithUserAgent("agent") },
		func(a WebviewAttributes) WebviewAttributes { return a.WithInitializationScript("one") },
		func(a WebviewAttributes) WebviewAttributes { return a.WithInitializationScriptOnAllFrames("two") },
		func(a WebviewAttributes) WebviewAttributes { return a.WithInitializationScript("three") },
		func(a WebviewAttributes) WebviewAttributes { return a.WithDataDirectory("data") },
		WebviewAttributes.DisableDragDropHandler,
		WebviewAttributes.EnableClipboardAccess,
		func(a WebviewAttributes) WebviewAttributes { return a.WithAcceptFirstMouse(true) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithAdditionalBrowserArgs("--flag") },
		func(a WebviewAttributes) WebviewAttributes {
			return a.WithWindowEffects(tauriutils.WindowEffectsConfig{
				Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectBlur}, State: &state, Radius: &radius,
				Color: &tauriutils.Color{R: 1, G: 2, B: 3, A: 255},
			})
		},
		func(a WebviewAttributes) WebviewAttributes { return a.WithIncognito(true) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithTransparent(true) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithFocused(false) },
		WebviewAttributes.WithAutoResize,
		func(a WebviewAttributes) WebviewAttributes {
			return a.WithProxyURL(must(url.Parse("http://localhost:1")))
		},
		func(a WebviewAttributes) WebviewAttributes { return a.WithZoomHotkeysEnabled(true) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithBrowserExtensionsEnabled(true) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithUseHTTPSScheme(true) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithDevtools(&yes) },
		func(a WebviewAttributes) WebviewAttributes {
			return a.WithBackgroundColor(tauriutils.Color{R: 1, G: 2, B: 3, A: 4})
		},
		func(a WebviewAttributes) WebviewAttributes {
			return a.WithTrafficLightPosition(dpi.PhysicalPosition{X: 5, Y: -6})
		},
		func(a WebviewAttributes) WebviewAttributes { return a.WithAllowLinkPreview(false) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithLimitNavigationsToAppBoundDomains(true) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithBackgroundThrottling(&throttle) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithScrollBarStyle(ScrollBarStyleDefault) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithGeneralAutofillEnabled(false) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithDevtools(nil) },
		func(a WebviewAttributes) WebviewAttributes { return a.WithBackgroundThrottling(nil) },
	}
	if len(setters) != len(recording.Setters) {
		t.Fatalf("%d setters, tauri-runtime has %d", len(setters), len(recording.Setters))
	}
	a := NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlApp, Value: "index.html"})
	for i, set := range setters {
		a = set(a)
		same(t, recording.Setters[i][0].(string), attributesJSON(a), recording.Setters[i][1])
	}
}

func TestFromConfigMatchesTauri(t *testing.T) {
	onMacOS(t)
	for _, r := range recording.Configs {
		input := r[0].(string)
		config, err := tauriutils.UnmarshalConfigJSON(`{"identifier":"a","app":{"windows":[` + input + `]}}`)
		if err != nil {
			t.Errorf("%s: %v", input, err)
			continue
		}
		a, err := WebviewAttributesFromConfig(&config.App.Windows[0])
		if err != nil {
			t.Errorf("%s: %v", input, err)
			continue
		}
		same(t, input, attributesJSON(a), r[1])
	}
}

func TestLabelsMatchTauri(t *testing.T) {
	for _, r := range recording.Labels {
		label := r[0].(string)
		var text any
		if _, err := NewPendingWebview(WebviewAttributes{}, label); err != nil {
			text = err.Error()
		}
		if got := IsLabelValid(label); got != r[1] || text != r[2] || (AssertLabelIsValid(label) == nil) != got {
			t.Errorf("%q: %v, %v, tauri-runtime has %v, %v", label, got, text, r[1], r[2])
		}
	}
	// The table is that of the recorder; the count holds the search in it to the same characters.
	count := 0
	for r := rune(0); r <= 0x10FFFF; r++ {
		if isRustAlphanumeric(r) {
			count++
		}
	}
	if count != recording.AlphanumericCount {
		t.Errorf("%d characters are alphanumeric, Rust has %d", count, recording.AlphanumericCount)
	}
	if err := AssertLabelIsValid("a b"); err.(InvalidArgumentError).What != recording.LabelPanic {
		t.Errorf("%v, tauri-runtime panics with %s", err, recording.LabelPanic)
	}
}

func TestErrorsMatchTauri(t *testing.T) {
	_, status := http.StatusCodeFromUint16(1)
	_, method := http.ParseMethod("a b")
	cause := []error{
		CreateWebviewError{errTest}, InvalidIconError{errTest}, JSONError{errTest},
		InvalidHeaderNameError{http.ErrInvalidHeaderName}, InvalidHeaderValueError{http.ErrInvalidHeaderValue},
		InvalidStatusCodeError{status}, InvalidMethodError{method},
	}
	for _, err := range cause {
		if inner := errors.Unwrap(err); inner == nil || !errors.Is(err, inner) {
			t.Errorf("%T has no cause", err)
		}
	}
	errs := map[string]Error{
		"CreateWebview":              CreateWebviewError{errTest},
		"CreateWindow":               CreateWindowError{},
		"InvalidWindowLabel":         InvalidWindowLabelError{},
		"FailedToSendMessage":        FailedToSendMessageError{},
		"FailedToReceiveMessage":     FailedToReceiveMessageError{},
		"Json":                       JSONError{errors.New("expected value at line 1 column 1")},
		"InvalidIcon":                InvalidIconError{errTest},
		"FailedToGetMonitor":         FailedToGetMonitorError{},
		"FailedToGetCursorPosition":  FailedToGetCursorPositionError{},
		"InvalidHeaderName":          InvalidHeaderNameError{http.ErrInvalidHeaderName},
		"InvalidHeaderValue":         InvalidHeaderValueError{http.ErrInvalidHeaderValue},
		"InvalidStatusCode":          InvalidStatusCodeError{status},
		"InvalidMethod":              InvalidMethodError{method},
		"EventLoopClosed":            EventLoopClosedError{},
		"InvalidProxyUrl":            InvalidProxyURLError{},
		"WindowNotFound":             WindowNotFoundError{},
		"FailedToRemoveDataStore":    FailedToRemoveDataStoreError{},
		"WebviewRuntimeNotInstalled": WebviewRuntimeNotInstalledError{},
	}
	if len(errs) != len(recording.Errors) {
		t.Errorf("%d errors, tauri-runtime has %d", len(errs), len(recording.Errors))
	}
	for name, err := range errs {
		err.runtimeError()
		if err.Error() != recording.Errors[name] {
			t.Errorf("%s: %q, tauri-runtime has %q", name, err, recording.Errors[name])
		}
	}
	if got := (SendError{}).Error(); got != recording.SendError {
		t.Errorf("%q, std has %q", got, recording.SendError)
	}
	// Those that upstream does not have, and an error without its cause.
	for err, want := range map[Error]string{
		WrongThreadError{}:              "the runtime belongs to another thread",
		AlreadyUsedError{"runtime"}:     "the runtime has been used already",
		InvalidArgumentError{"nothing"}: "invalid argument: nothing",
		UnsupportedError{}:              "unsupported operation",
		CreateWebviewError{}:            "failed to create webview: ",
	} {
		err.runtimeError()
		if err.Error() != want {
			t.Errorf("%q, want %q", err, want)
		}
	}
}

func TestEnumsMatchTauri(t *testing.T) {
	if len(recording.PermissionKinds) != len(permissionKindNames) || PermissionKindOther != 15 {
		t.Errorf("%d permissions", len(recording.PermissionKinds))
	}
	for i, r := range recording.PermissionKinds {
		if r[0] != float64(i) || PermissionKind(i).String() != r[1] {
			t.Errorf("%d: %v, tauri-runtime has %v", i, PermissionKind(i), r)
		}
	}
	for i, r := range recording.PermissionResponses {
		if r[0] != float64(i) || PermissionResponse(i).String() != r[1] {
			t.Errorf("%d: %v, tauri-runtime has %v", i, PermissionResponse(i), r)
		}
	}
	if a, b := PermissionKind(16).String(), PermissionResponse(-1).String(); a != "PermissionKind(16)" || b != "PermissionResponse(-1)" {
		t.Errorf("%s, %s", a, b)
	}
	if !reflect.DeepEqual(recording.Order, map[string][]int{
		"PageLoadEvent":            {int(PageLoadEventStarted), int(PageLoadEventFinished)},
		"ActivationPolicy":         {int(ActivationPolicyRegular), int(ActivationPolicyAccessory), int(ActivationPolicyProhibited)},
		"ExitRequestedEventAction": {int(ExitRequestedEventActionPrevent)},
	}) {
		t.Errorf("%v", recording.Order)
	}
	ids := []WindowID{WindowIDFrom(0), WindowIDFrom(1), WindowIDFrom(math.MaxUint32)}
	if got := []bool{ids[0] < ids[1], ids[1] < ids[2], ids[1] == WindowIDFrom(1)}; !reflect.DeepEqual(got, recording.WindowIDOrder) {
		t.Errorf("%v", got)
	}
}

func decodeCases[T any](t *testing.T, name string, show func(T) any) {
	if len(recording.Decode[name]) == 0 {
		t.Errorf("no cases for %s", name)
	}
	for _, r := range recording.Decode[name] {
		var v T
		err := json.Unmarshal([]byte(r[0].(string)), &v)
		if (err == nil) != r[1].(bool) {
			t.Errorf("%s %s: %v, tauri-runtime accepts it: %v", name, r[0], err, r[1])
		} else if err == nil {
			same(t, name+" "+r[0].(string), show(v), r[2])
		}
	}
}

func TestDecodeMatchesTauri(t *testing.T) {
	decodeCases(t, "CursorIcon", func(v CursorIcon) any { return v })
	decodeCases(t, "ProgressBarStatus", func(v ProgressBarStatus) any { return v })
	decodeCases(t, "ProgressBarState", func(v ProgressBarState) any { return []any{v.Status, v.Progress, v.DesktopFilename} })
	decodeCases(t, "UserAttentionType", func(v UserAttentionType) any { return v })
	decodeCases(t, "DeviceEventFilter", func(v DeviceEventFilter) any { return v })
	decodeCases(t, "ResizeDirection", func(v ResizeDirection) any { return v })
	decodeCases(t, "WindowSizeConstraints", func(v WindowSizeConstraints) any { return string(must(json.Marshal(v))) })
	if ResizeDirectionWest != 7 || ProgressBarStatusError != 4 || CursorIconRowResize != 34 || DeviceEventFilterNever != 2 {
		t.Error("the constants do not end with the last variant")
	}
}

func TestEncodeMatchesTauri(t *testing.T) {
	check := func(v json.Marshaler, want any) {
		t.Helper()
		if got, err := v.MarshalJSON(); err != nil || string(got) != want {
			t.Errorf("%s, %v, tauri-runtime has %s", got, err, want)
		}
	}
	for _, r := range recording.EncodeLogical {
		f := math.Float64frombits(must(strconv.ParseUint(r[0], 10, 64)))
		position, size := dpi.LogicalPosition{X: f, Y: -f}, dpi.LogicalSize{Width: f, Height: 1}
		check(Rect{position, size}, r[1])
		check(WindowSizeConstraints{MinWidth: dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: f}}}, r[2])
		check(LogicalRect{position, size}, r[3])
	}
	for _, r := range recording.EncodePhysical {
		p, s := int32(r[0].(float64)), uint32(r[1].(float64))
		position, size := dpi.PhysicalPosition{X: p, Y: 1}, dpi.PhysicalSize{Width: s, Height: 2}
		check(Rect{position, size}, r[2])
		check(WindowSizeConstraints{MaxHeight: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: p}}}, r[3])
		check(PhysicalRect{position, size}, r[4])
	}
	for _, r := range []Rect{{}, {Position: dpi.LogicalPosition{}}} {
		if _, err := r.MarshalJSON(); err == nil {
			t.Errorf("%+v is no region", r)
		}
	}
}

// The recorded cases are JSON themselves, so they cannot hold bytes that are not UTF-8.
func TestDecodeRefusesInvalidUTF8(t *testing.T) {
	for _, text := range []string{
		"{\"type\":\"Critical\",\"extra\":\"\xff\"}",
		"{\"type\":\"Critical\",\"\xff\":0}",
		"{\"type\":\"Critical\xff\"}",
	} {
		var u UserAttentionType
		if err := u.UnmarshalJSON([]byte(text)); err != errUnicode {
			t.Errorf("%q: %v", text, err)
		}
	}
}
