package windows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
)

func TestCOMVtableLayoutsAndOffsets(t *testing.T) {
	ptrSize := unsafe.Sizeof(uintptr(0))
	slotOffset := func(slot uintptr) uintptr { return slot * ptrSize }

	// Verify base IUnknown vtable (3 slots).
	if got := unsafe.Sizeof(IUnknownVtbl{}); got != slotOffset(3) {
		t.Fatalf("sizeof(IUnknownVtbl) = %d, want %d", got, slotOffset(3))
	}
	if got := unsafe.Offsetof(IUnknownVtbl{}.QueryInterface); got != slotOffset(0) {
		t.Fatalf("IUnknownVtbl.QueryInterface offset = %d, want %d", got, slotOffset(0))
	}
	if got := unsafe.Offsetof(IUnknownVtbl{}.AddRef); got != slotOffset(1) {
		t.Fatalf("IUnknownVtbl.AddRef offset = %d, want %d", got, slotOffset(1))
	}
	if got := unsafe.Offsetof(IUnknownVtbl{}.Release); got != slotOffset(2) {
		t.Fatalf("IUnknownVtbl.Release offset = %d, want %d", got, slotOffset(2))
	}

	// Verify COMHandlerVtbl (4 slots).
	if got := unsafe.Offsetof(COMHandlerVtbl{}.Invoke); got != slotOffset(3) {
		t.Fatalf("COMHandlerVtbl.Invoke offset = %d, want %d", got, slotOffset(3))
	}

	// Verify ICoreWebView2EnvironmentVtbl exact WebView2.h slots.
	envChecks := []struct {
		name string
		off  uintptr
		slot uintptr
	}{
		{"CreateCoreWebView2Controller", unsafe.Offsetof(ICoreWebView2EnvironmentVtbl{}.CreateCoreWebView2Controller), 3},
		{"CreateWebResourceResponse", unsafe.Offsetof(ICoreWebView2EnvironmentVtbl{}.CreateWebResourceResponse), 4},
		{"GetBrowserVersionInfo", unsafe.Offsetof(ICoreWebView2EnvironmentVtbl{}.GetBrowserVersionInfo), 5},
		{"AddNewBrowserVersionAvailable", unsafe.Offsetof(ICoreWebView2EnvironmentVtbl{}.AddNewBrowserVersionAvailable), 6},
		{"RemoveNewBrowserVersionAvailable", unsafe.Offsetof(ICoreWebView2EnvironmentVtbl{}.RemoveNewBrowserVersionAvailable), 7},
	}
	for _, c := range envChecks {
		if c.off != slotOffset(c.slot) {
			t.Errorf("ICoreWebView2EnvironmentVtbl.%s offset = %d, want slot %d (%d)", c.name, c.off, c.slot, slotOffset(c.slot))
		}
	}

	// Verify ICoreWebView2EnvironmentOptions & Options4 & CustomSchemeRegistration.
	if got := unsafe.Offsetof(ICoreWebView2EnvironmentOptionsVtbl{}.GetAdditionalBrowserArguments); got != slotOffset(3) {
		t.Errorf("EnvOptions.GetAdditionalBrowserArguments offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2EnvironmentOptionsVtbl{}.GetTargetCompatibleBrowserVersion); got != slotOffset(7) {
		t.Errorf("EnvOptions.GetTargetCompatibleBrowserVersion offset = %d, want slot 7", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2EnvironmentOptionsVtbl{}.PutAllowSingleSignOnUsingOSPrimaryAccount); got != slotOffset(10) {
		t.Errorf("EnvOptions.PutAllowSSO offset = %d, want slot 10", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2EnvironmentOptions4Vtbl{}.GetCustomSchemeRegistrations); got != slotOffset(3) {
		t.Errorf("EnvOptions4.GetCustomSchemeRegistrations offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2EnvironmentOptions4Vtbl{}.SetCustomSchemeRegistrations); got != slotOffset(4) {
		t.Errorf("EnvOptions4.SetCustomSchemeRegistrations offset = %d, want slot 4", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2CustomSchemeRegistrationVtbl{}.GetSchemeName); got != slotOffset(3) {
		t.Errorf("CustomSchemeRegistration.GetSchemeName offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2CustomSchemeRegistrationVtbl{}.GetTreatAsSecure); got != slotOffset(4) {
		t.Errorf("CustomSchemeRegistration.GetTreatAsSecure offset = %d, want slot 4", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2CustomSchemeRegistrationVtbl{}.GetAllowedOrigins); got != slotOffset(6) {
		t.Errorf("CustomSchemeRegistration.GetAllowedOrigins offset = %d, want slot 6", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2CustomSchemeRegistrationVtbl{}.GetHasAuthorityComponent); got != slotOffset(8) {
		t.Errorf("CustomSchemeRegistration.GetHasAuthorityComponent offset = %d, want slot 8", got)
	}

	// Verify ICoreWebView2ControllerVtbl exact WebView2.h slots.
	ctrlChecks := []struct {
		name string
		off  uintptr
		slot uintptr
	}{
		{"GetIsVisible", unsafe.Offsetof(ICoreWebView2ControllerVtbl{}.GetIsVisible), 3},
		{"PutIsVisible", unsafe.Offsetof(ICoreWebView2ControllerVtbl{}.PutIsVisible), 4},
		{"GetBounds", unsafe.Offsetof(ICoreWebView2ControllerVtbl{}.GetBounds), 5},
		{"PutBounds", unsafe.Offsetof(ICoreWebView2ControllerVtbl{}.PutBounds), 6},
		{"NotifyParentWindowPositionChanged", unsafe.Offsetof(ICoreWebView2ControllerVtbl{}.NotifyParentWindowPositionChanged), 23},
		{"Close", unsafe.Offsetof(ICoreWebView2ControllerVtbl{}.Close), 24},
		{"GetCoreWebView2", unsafe.Offsetof(ICoreWebView2ControllerVtbl{}.GetCoreWebView2), 25},
	}
	for _, c := range ctrlChecks {
		if c.off != slotOffset(c.slot) {
			t.Errorf("ICoreWebView2ControllerVtbl.%s offset = %d, want slot %d (%d)", c.name, c.off, c.slot, slotOffset(c.slot))
		}
	}

	// Verify ICoreWebView2Vtbl exact WebView2.h slots (all critical navigation/IPC/scheme methods).
	wvChecks := []struct {
		name string
		off  uintptr
		slot uintptr
	}{
		{"GetSettings", unsafe.Offsetof(ICoreWebView2Vtbl{}.GetSettings), 3},
		{"GetSource", unsafe.Offsetof(ICoreWebView2Vtbl{}.GetSource), 4},
		{"Navigate", unsafe.Offsetof(ICoreWebView2Vtbl{}.Navigate), 5},
		{"NavigateToString", unsafe.Offsetof(ICoreWebView2Vtbl{}.NavigateToString), 6},
		{"AddScriptToExecuteOnDocumentCreated", unsafe.Offsetof(ICoreWebView2Vtbl{}.AddScriptToExecuteOnDocumentCreated), 27},
		{"ExecuteScript", unsafe.Offsetof(ICoreWebView2Vtbl{}.ExecuteScript), 29},
		{"PostWebMessageAsJson", unsafe.Offsetof(ICoreWebView2Vtbl{}.PostWebMessageAsJson), 32},
		{"PostWebMessageAsString", unsafe.Offsetof(ICoreWebView2Vtbl{}.PostWebMessageAsString), 33},
		{"AddWebMessageReceived", unsafe.Offsetof(ICoreWebView2Vtbl{}.AddWebMessageReceived), 34},
		{"RemoveWebMessageReceived", unsafe.Offsetof(ICoreWebView2Vtbl{}.RemoveWebMessageReceived), 35},
		{"AddWebResourceRequested", unsafe.Offsetof(ICoreWebView2Vtbl{}.AddWebResourceRequested), 55},
		{"RemoveWebResourceRequested", unsafe.Offsetof(ICoreWebView2Vtbl{}.RemoveWebResourceRequested), 56},
		{"AddWebResourceRequestedFilter", unsafe.Offsetof(ICoreWebView2Vtbl{}.AddWebResourceRequestedFilter), 57},
		{"RemoveWebResourceRequestedFilter", unsafe.Offsetof(ICoreWebView2Vtbl{}.RemoveWebResourceRequestedFilter), 58},
		{"AddWindowCloseRequested", unsafe.Offsetof(ICoreWebView2Vtbl{}.AddWindowCloseRequested), 59},
		{"RemoveWindowCloseRequested", unsafe.Offsetof(ICoreWebView2Vtbl{}.RemoveWindowCloseRequested), 60},
	}
	for _, c := range wvChecks {
		if c.off != slotOffset(c.slot) {
			t.Errorf("ICoreWebView2Vtbl.%s offset = %d, want slot %d (%d)", c.name, c.off, c.slot, slotOffset(c.slot))
		}
	}

	// Verify EventArgs, Request, Response, Headers, Iterator, Deferral, IStream slots.
	if got := unsafe.Offsetof(ICoreWebView2WebMessageReceivedEventArgsVtbl{}.GetWebMessageAsJson); got != slotOffset(4) {
		t.Errorf("WebMessageReceivedEventArgs.GetWebMessageAsJson offset = %d, want slot 4", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebMessageReceivedEventArgsVtbl{}.TryGetWebMessageAsString); got != slotOffset(5) {
		t.Errorf("WebMessageReceivedEventArgs.TryGetWebMessageAsString offset = %d, want slot 5", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestedEventArgsVtbl{}.GetRequest); got != slotOffset(3) {
		t.Errorf("WebResourceRequestedEventArgs.GetRequest offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestedEventArgsVtbl{}.GetResponse); got != slotOffset(4) {
		t.Errorf("WebResourceRequestedEventArgs.GetResponse offset = %d, want slot 4", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestedEventArgsVtbl{}.PutResponse); got != slotOffset(5) {
		t.Errorf("WebResourceRequestedEventArgs.PutResponse offset = %d, want slot 5", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestedEventArgsVtbl{}.GetDeferral); got != slotOffset(6) {
		t.Errorf("WebResourceRequestedEventArgs.GetDeferral offset = %d, want slot 6", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestedEventArgsVtbl{}.GetResourceContext); got != slotOffset(7) {
		t.Errorf("WebResourceRequestedEventArgs.GetResourceContext offset = %d, want slot 7", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestVtbl{}.GetUri); got != slotOffset(3) {
		t.Errorf("WebResourceRequest.GetUri offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestVtbl{}.GetMethod); got != slotOffset(5) {
		t.Errorf("WebResourceRequest.GetMethod offset = %d, want slot 5", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestVtbl{}.GetContent); got != slotOffset(7) {
		t.Errorf("WebResourceRequest.GetContent offset = %d, want slot 7", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2WebResourceRequestVtbl{}.GetHeaders); got != slotOffset(9) {
		t.Errorf("WebResourceRequest.GetHeaders offset = %d, want slot 9", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2HttpRequestHeadersVtbl{}.GetIterator); got != slotOffset(8) {
		t.Errorf("HttpRequestHeaders.GetIterator offset = %d, want slot 8", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2HttpHeadersCollectionIteratorVtbl{}.GetCurrentHeader); got != slotOffset(3) {
		t.Errorf("HttpHeadersIterator.GetCurrentHeader offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2HttpHeadersCollectionIteratorVtbl{}.GetHasCurrentHeader); got != slotOffset(4) {
		t.Errorf("HttpHeadersIterator.GetHasCurrentHeader offset = %d, want slot 4", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2HttpHeadersCollectionIteratorVtbl{}.MoveNext); got != slotOffset(5) {
		t.Errorf("HttpHeadersIterator.MoveNext offset = %d, want slot 5", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2DeferralVtbl{}.Complete); got != slotOffset(3) {
		t.Errorf("Deferral.Complete offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2NavigationCompletedEventArgsVtbl{}.GetIsSuccess); got != slotOffset(3) {
		t.Errorf("NavigationCompletedEventArgs.GetIsSuccess offset = %d, want slot 3", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2NavigationCompletedEventArgsVtbl{}.GetWebErrorStatus); got != slotOffset(4) {
		t.Errorf("NavigationCompletedEventArgs.GetWebErrorStatus offset = %d, want slot 4", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2NavigationCompletedEventArgsVtbl{}.GetNavigationId); got != slotOffset(5) {
		t.Errorf("NavigationCompletedEventArgs.GetNavigationId offset = %d, want slot 5", got)
	}
	if got := unsafe.Offsetof(IStreamVtbl{}.Read); got != slotOffset(3) {
		t.Errorf("IStream.Read offset = %d, want slot 3", got)
	}
}

func TestWin32StructSizesAndGUIDs(t *testing.T) {
	if got := unsafe.Sizeof(GUID{}); got != 16 {
		t.Fatalf("sizeof(GUID) = %d, want 16", got)
	}
	if got := unsafe.Sizeof(RECT{}); got != 16 {
		t.Fatalf("sizeof(RECT) = %d, want 16", got)
	}
	if got := unsafe.Sizeof(POINT{}); got != 8 {
		t.Fatalf("sizeof(POINT) = %d, want 8", got)
	}
	if got := unsafe.Sizeof(MINMAXINFO{}); got != 40 {
		t.Fatalf("sizeof(MINMAXINFO) = %d, want 40", got)
	}
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(MSG{}); got != 48 {
			t.Fatalf("sizeof(MSG) on 64-bit = %d, want 48", got)
		}
		if got := unsafe.Sizeof(WNDCLASSEXW{}); got != 80 {
			t.Fatalf("sizeof(WNDCLASSEXW) on 64-bit = %d, want 80", got)
		}
		if got := unsafe.Sizeof(OPENFILENAMEW{}); got != 152 {
			t.Fatalf("sizeof(OPENFILENAMEW) on 64-bit = %d, want 152", got)
		}
	}

	guidChecks := []struct {
		got  GUID
		want string
	}{
		{IIDUnknown, "{00000000-0000-0000-C000-000000000046}"},
		{IIDCoreWebView2Environment, "{B96D755E-0319-4E92-A296-23436F46A1FC}"},
		{IIDCoreWebView2EnvironmentOptions, "{2FDE08A8-1E9A-4766-8C05-95A9CEB9D1C5}"},
		{IIDCoreWebView2EnvironmentOptions4, "{AC52D13F-0D38-475A-9DCA-876580D6793E}"},
		{IIDCoreWebView2CustomSchemeRegistration, "{D60AC92C-37A6-4B26-A39E-95CFE59047BB}"},
		{IIDCoreWebView2Controller, "{4D00C0D1-9434-4EB6-8078-8697A560334F}"},
		{IIDCoreWebView2, "{76ECEACB-0462-4D94-AC83-423A6793775E}"},
		{IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler, "{4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}"},
		{IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler, "{6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}"},
		{IIDCoreWebView2WebMessageReceivedEventHandler, "{57213F19-00E6-49FA-8E07-898EA01ECBD2}"},
		{IIDCoreWebView2WebResourceRequestedEventHandler, "{AB00B74C-15F1-4646-80E8-E76341D25D71}"},
		{IIDCoreWebView2NavigationCompletedEventHandler, "{D33A35BF-1C49-4F98-93AB-006E0533FE1C}"},
	}
	for _, tc := range guidChecks {
		if tc.got.String() != tc.want {
			t.Errorf("GUID.String() = %q, want %q", tc.got.String(), tc.want)
		}
		if !tc.got.Equal(MustParseGUID(tc.want)) {
			t.Errorf("GUID.Equal failed for %s", tc.want)
		}
	}
}

func TestInitScriptsAndBridgeParity(t *testing.T) {
	scripts := BuildInitScripts("inspector", []string{"window.__EXTRA__ = 1;"})
	if len(scripts) != 3 {
		t.Fatalf("BuildInitScripts len = %d, want 3", len(scripts))
	}
	if scripts[0] != `window.__GOURI_WINDOW_LABEL__ = "inspector";` {
		t.Fatalf("scripts[0] = %q", scripts[0])
	}
	if scripts[2] != "window.__EXTRA__ = 1;" {
		t.Fatalf("scripts[2] = %q", scripts[2])
	}

	// Verify essential WebView2 + Tauri/Gouri shim pieces exist in bootstrap script.
	boot := scripts[1]
	for _, token := range []string{
		"window.chrome.webview.postMessage",
		"window.ipc",
		"window.webkit.messageHandlers.gouri",
		"window.__GOURI_INTERNALS__",
		"global.__TAURI_INTERNALS__ = internals",
		"transformCallback",
		"convertFileSrc",
		"args === undefined ? null : args",
		"return data === undefined ? null : data;",
	} {
		if !strings.Contains(boot, token) {
			t.Errorf("bootstrap script missing %q", token)
		}
	}

	// Verify U+2028/U+2029 escaping in label script.
	weirdLabel := BuildWindowLabelScript("win\u2028\u2029x")
	if strings.Contains(weirdLabel, "\u2028") || strings.Contains(weirdLabel, "\u2029") {
		t.Fatalf("label script failed to escape line/paragraph separators: %q", weirdLabel)
	}
}

func TestIPCResolveEmitAndNaNInfinityJSONSafety(t *testing.T) {
	// 1. Nil slice normalized to [] and NaN/Inf floats safely converted to null.
	type metricsPayload struct {
		Items []string `json:"items"`
		Score float64  `json:"score"`
		Peak  float64  `json:"peak"`
		Floor float64  `json:"floor"`
		Note  string   `json:"note"`
	}
	js, err := BuildResolveJS(core.NewInvokeResponse("req_1", metricsPayload{
		Items: nil,
		Score: math.NaN(),
		Peak:  math.Inf(1),
		Floor: math.Inf(-1),
		Note:  "line\u2028sep\u2029end",
	}))
	if err != nil {
		t.Fatalf("BuildResolveJS failed on NaN/Inf payload: %v", err)
	}
	if strings.Contains(js, "\u2028") || strings.Contains(js, "\u2029") {
		t.Fatalf("BuildResolveJS did not escape U+2028/U+2029: %q", js)
	}
	prefix := "window.__GOURI_INTERNALS__.resolve("
	suffix := ");"
	if !strings.HasPrefix(js, prefix) || !strings.HasSuffix(js, suffix) {
		t.Fatalf("unexpected BuildResolveJS wrapper: %q", js)
	}
	rawJSON := js[len(prefix) : len(js)-len(suffix)]
	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		t.Fatalf("resolved JSON invalid: %v\nraw: %s", err, rawJSON)
	}
	dataObj, ok := parsed["data"].(map[string]any)
	if !ok {
		t.Fatalf("expected data object, got %T (%v)", parsed["data"], parsed["data"])
	}
	items, ok := dataObj["items"].([]any)
	if !ok || len(items) != 0 {
		t.Fatalf("expected nil slice normalized to empty array [], got %#v", dataObj["items"])
	}
	if dataObj["score"] != nil || dataObj["peak"] != nil || dataObj["floor"] != nil {
		t.Fatalf("expected NaN/+Inf/-Inf serialized as null, got score=%v peak=%v floor=%v", dataObj["score"], dataObj["peak"], dataObj["floor"])
	}

	// 2. BuildEmitJS with nil payload -> detail: null, and map containing NaN -> null.
	emitNil, err := BuildEmitJS("ping", nil)
	if err != nil {
		t.Fatalf("BuildEmitJS(nil) error: %v", err)
	}
	if emitNil != `window.dispatchEvent(new CustomEvent("gouri://ping", { detail: null }));` {
		t.Fatalf("BuildEmitJS(nil) = %q", emitNil)
	}

	emitNaN, err := BuildEmitJS("metrics", map[string]any{"v": math.NaN(), "list": ([]int)(nil)})
	if err != nil {
		t.Fatalf("BuildEmitJS(NaN) error: %v", err)
	}
	if !strings.Contains(emitNaN, `"v":null`) || !strings.Contains(emitNaN, `"list":[]`) {
		t.Fatalf("BuildEmitJS(NaN) = %q", emitNaN)
	}
}

func TestNormalizeWebMessagePayload(t *testing.T) {
	// Raw JSON string from TryGetWebMessageAsString.
	got, ok := NormalizeWebMessagePayload(`{"id":"1","cmd":"ping"}`, false)
	if !ok || string(got) != `{"id":"1","cmd":"ping"}` {
		t.Fatalf("raw string message = (%q, %v)", string(got), ok)
	}

	// Double-encoded JSON string from GetWebMessageAsJson when JS called postMessage(JSON.stringify(...)).
	got, ok = NormalizeWebMessagePayload(`"{\"id\":\"2\",\"cmd\":\"ping\"}"`, true)
	if !ok || string(got) != `{"id":"2","cmd":"ping"}` {
		t.Fatalf("double-encoded JSON string = (%q, %v)", string(got), ok)
	}

	// Raw JS object serialized directly by WebView2's GetWebMessageAsJson.
	got, ok = NormalizeWebMessagePayload(`{"id":"3","cmd":"ping","args":{"msg":"hi"}}`, true)
	if !ok || !strings.Contains(string(got), `"cmd":"ping"`) {
		t.Fatalf("object JSON message = (%q, %v)", string(got), ok)
	}

	// Invalid / non-object payloads must be rejected safely.
	for _, bad := range []string{"", "   ", "null", "42", `"plain text"`, "[1,2,3]", "{invalid"} {
		if p, valid := NormalizeWebMessagePayload(bad, true); valid || p != nil {
			t.Errorf("NormalizeWebMessagePayload(%q, true) = (%q, %v), want (nil, false)", bad, string(p), valid)
		}
	}
}

func TestExtractIPCWindowLabelAndBindStruct(t *testing.T) {
	if got := ExtractIPCWindowLabel([]byte(`{"windowLabel":"hub"}`), "inspector"); got != "hub" {
		t.Fatalf("explicit windowLabel = %q, want hub", got)
	}
	if got := ExtractIPCWindowLabel([]byte(`{"cmd":"ping"}`), "inspector"); got != "inspector" {
		t.Fatalf("fallback windowLabel = %q, want inspector", got)
	}
	if got := ExtractIPCWindowLabel([]byte(`bad`), ""); got != core.DefaultWindowLabel {
		t.Fatalf("default windowLabel = %q, want %q", got, core.DefaultWindowLabel)
	}

	type testAPI struct{}
	var _ = testAPI{}
	handlers := make(map[string]core.InvokeHandler)
	bind := func(cmd string, h core.InvokeHandler) { handlers[cmd] = h }

	if err := BindStructMethods(nil, bind); err == nil {
		t.Fatal("expected error for nil receiver")
	}
	if err := BindStructMethods((*sampleWinAPI)(nil), bind); err == nil {
		t.Fatal("expected error for typed-nil pointer receiver")
	}
	if err := BindStructMethods(&sampleWinAPI{}, bind); err != nil {
		t.Fatalf("BindStructMethods error: %v", err)
	}
	res, err := handlers["ping"](context.Background(), nil)
	if err != nil || res != "pong" {
		t.Fatalf("ping = (%v, %v), want (pong, nil)", res, err)
	}
	res, err = handlers["greet"](context.Background(), json.RawMessage(`{"name":"Win"}`))
	if err != nil || res != "hello Win" {
		t.Fatalf("greet = (%v, %v), want (hello Win, nil)", res, err)
	}
	if _, err := handlers["fail"](context.Background(), nil); err == nil {
		t.Fatal("expected error from fail()")
	}
}

type sampleWinAPI struct{}

func (s *sampleWinAPI) Ping() string { return "pong" }
func (s *sampleWinAPI) Greet(_ context.Context, args struct {
	Name string `json:"name"`
}) (string, error) {
	return "hello " + args.Name, nil
}
func (s *sampleWinAPI) Fail() error { return errors.New("boom") }

type mockWinSchemeTask struct {
	url         string
	method      string
	headers     map[string]string
	body        []byte
	windowLabel string

	statusCode  int
	respHeaders map[string]string
	respBody    []byte
	responded   bool
}

func (m *mockWinSchemeTask) URL() string                { return m.url }
func (m *mockWinSchemeTask) Method() string             { return m.method }
func (m *mockWinSchemeTask) Headers() map[string]string { return m.headers }
func (m *mockWinSchemeTask) Body() []byte               { return m.body }
func (m *mockWinSchemeTask) WindowLabel() string        { return m.windowLabel }
func (m *mockWinSchemeTask) Fail(error)                 {}
func (m *mockWinSchemeTask) Respond(status int, headers map[string]string, body []byte) error {
	m.responded = true
	m.statusCode = status
	m.respHeaders = headers
	m.respBody = append([]byte(nil), body...)
	return nil
}

func TestAssetResponseRangeHeadMIMEAndHeaderFormatting(t *testing.T) {
	media := []byte("0123456789abcdef0123456789abcdef")
	fsys := fstest.MapFS{
		"index.html": {Data: []byte("<html>ok</html>")},
		"clip.mp4":   {Data: media},
		"empty.mp4":  {Data: []byte{}},
	}
	h := &AssetProviderSchemeHandler{Provider: &fsAssetProvider{fsys: fsys}}

	// 200 OK full asset + CORS + Accept-Ranges.
	t200 := &mockWinSchemeTask{url: "gouri://localhost/clip.mp4", method: http.MethodGet}
	h.StartURLSchemeTask(t200)
	if !t200.responded || t200.statusCode != http.StatusOK || !bytes.Equal(t200.respBody, media) {
		t.Fatalf("200 response mismatch: %+v", t200)
	}
	if t200.respHeaders["Accept-Ranges"] != "bytes" ||
		t200.respHeaders["Content-Length"] != "32" ||
		t200.respHeaders["Content-Type"] != "video/mp4" ||
		t200.respHeaders["Access-Control-Allow-Origin"] != "*" {
		t.Fatalf("unexpected 200 headers: %+v", t200.respHeaders)
	}

	// 206 single, open-ended, suffix ranges.
	rangeCases := []struct {
		name      string
		rangeHdr  string
		wantRange string
		wantBody  []byte
	}{
		{"single", "bytes=0-7", "bytes 0-7/32", media[0:8]},
		{"open-ended", "bytes=20-", "bytes 20-31/32", media[20:]},
		{"suffix", "bytes=-6", "bytes 26-31/32", media[26:]},
	}
	for _, tc := range rangeCases {
		task := &mockWinSchemeTask{
			url:     "gouri://localhost/clip.mp4",
			method:  http.MethodGet,
			headers: map[string]string{"Range": tc.rangeHdr},
		}
		h.StartURLSchemeTask(task)
		if task.statusCode != http.StatusPartialContent ||
			task.respHeaders["Content-Range"] != tc.wantRange ||
			!bytes.Equal(task.respBody, tc.wantBody) {
			t.Fatalf("%s 206 mismatch: status=%d headers=%v body=%q", tc.name, task.statusCode, task.respHeaders, string(task.respBody))
		}
	}

	// 416 out-of-bounds and empty-file ranges.
	t416 := &mockWinSchemeTask{
		url:     "gouri://localhost/clip.mp4",
		method:  http.MethodGet,
		headers: map[string]string{"Range": "bytes=99-120"},
	}
	h.StartURLSchemeTask(t416)
	if t416.statusCode != http.StatusRequestedRangeNotSatisfiable || t416.respHeaders["Content-Range"] != "bytes */32" {
		t.Fatalf("416 mismatch: %+v", t416)
	}

	tEmpty := &mockWinSchemeTask{
		url:     "gouri://localhost/empty.mp4",
		method:  http.MethodGet,
		headers: map[string]string{"Range": "bytes=0-0"},
	}
	h.StartURLSchemeTask(tEmpty)
	if tEmpty.statusCode != http.StatusRequestedRangeNotSatisfiable || tEmpty.respHeaders["Content-Range"] != "bytes */0" {
		t.Fatalf("empty 416 mismatch: %+v", tEmpty)
	}

	// HEAD 200 and HEAD 206 return headers with empty body.
	tHead := &mockWinSchemeTask{url: "gouri://localhost/clip.mp4", method: http.MethodHead}
	h.StartURLSchemeTask(tHead)
	if tHead.statusCode != http.StatusOK || tHead.respHeaders["Content-Length"] != "32" || len(tHead.respBody) != 0 {
		t.Fatalf("HEAD 200 mismatch: %+v", tHead)
	}

	tHeadRange := &mockWinSchemeTask{
		url:     "gouri://localhost/clip.mp4",
		method:  http.MethodHead,
		headers: map[string]string{"Range": "bytes=4-11"},
	}
	h.StartURLSchemeTask(tHeadRange)
	if tHeadRange.statusCode != http.StatusPartialContent ||
		tHeadRange.respHeaders["Content-Length"] != "8" ||
		tHeadRange.respHeaders["Content-Range"] != "bytes 4-11/32" ||
		len(tHeadRange.respBody) != 0 {
		t.Fatalf("HEAD 206 mismatch: %+v", tHeadRange)
	}

	// 404 Not Found.
	t404 := &mockWinSchemeTask{url: "gouri://localhost/missing.bin", method: http.MethodGet}
	h.StartURLSchemeTask(t404)
	if t404.statusCode != http.StatusNotFound {
		t.Fatalf("404 status = %d, want 404", t404.statusCode)
	}

	// FormatWebView2Headers deterministic CRLF formatting & CR/LF injection sanitization.
	formatted := FormatWebView2Headers(map[string]string{
		"Content-Type":  "video/mp4",
		"Accept-Ranges": "bytes\r\nX-Injected: bad",
	})
	wantFormatted := "Accept-Ranges: bytesX-Injected: bad\r\nContent-Type: video/mp4"
	if formatted != wantFormatted {
		t.Fatalf("FormatWebView2Headers = %q, want %q", formatted, wantFormatted)
	}

	// Standard media/web MIME coverage.
	for ext, want := range map[string]string{
		".html":  "text/html; charset=utf-8",
		".js":    "text/javascript; charset=utf-8",
		".css":   "text/css; charset=utf-8",
		".wasm":  "application/wasm",
		".mp4":   "video/mp4",
		".webm":  "video/webm",
		".woff2": "font/woff2",
		".svg":   "image/svg+xml",
	} {
		if got := DetectSchemeMIME("asset"+ext, ""); got != want {
			t.Errorf("DetectSchemeMIME(%q) = %q, want %q", ext, got, want)
		}
	}
}

func TestResolveInitialURLAndLoaderDiscovery(t *testing.T) {
	cfg := core.Config{
		ProductName: "TestApp",
		Identifier:  "com.example.test",
		Build:       core.BuildConfig{DevURL: "http://localhost:5173"},
	}

	if got := ResolveInitialURL(core.WindowOptions{}, cfg, true, false, false, true, "", ""); got != defaultGouriEntryURL {
		t.Fatalf("production URL = %q, want %q", got, defaultGouriEntryURL)
	}
	if got := ResolveInitialURL(core.WindowOptions{}, cfg, true, true, true, true, "", "1"); got != defaultGouriEntryURL {
		t.Fatalf("smoke-test must ignore DevURL, got %q", got)
	}
	if got := ResolveInitialURL(core.WindowOptions{}, cfg, true, false, false, true, "", "1"); got != "http://localhost:5173" {
		t.Fatalf("GOURI_DEV=1 URL = %q", got)
	}
	if got := ResolveInitialURL(core.WindowOptions{URL: "/sub"}, cfg, true, false, true, true, "", ""); got != "http://localhost:5173/sub" {
		t.Fatalf("relative dev URL = %q", got)
	}
	if got := ResolveInitialURL(core.WindowOptions{URL: "?win=2"}, cfg, true, false, false, true, "", ""); got != "gouri://localhost/?win=2" {
		t.Fatalf("relative prod query URL = %q", got)
	}
	// index.html is the base URL itself.
	if got := ResolveInitialURL(core.WindowOptions{URL: "index.html"}, cfg, true, false, false, true, "", ""); got != defaultGouriEntryURL {
		t.Fatalf("index.html = %q", got)
	}
	if got := ResolveInitialURL(core.WindowOptions{URL: "index.html"}, cfg, true, false, true, true, "", ""); got != "http://localhost:5173" {
		t.Fatalf("index.html in dev = %q", got)
	}

	// Verify WebView2Loader.dll search priority order.
	envMap := map[string]string{
		"SystemRoot":        "/win",
		"ProgramFiles(x86)": "/pf86",
		"ProgramFiles":      "/pf64",
		"LOCALAPPDATA":      "/localappdata",
	}
	lookup := func(k string) string { return envMap[k] }
	cands := BuildWebView2LoaderCandidates("/custom/WebView2Loader.dll", "/app/bin/demo.exe", "/work", lookup)
	if len(cands) < 5 {
		t.Fatalf("expected >=5 loader candidates, got %v", cands)
	}
	if cands[0] != "/custom/WebView2Loader.dll" {
		t.Fatalf("cands[0] = %q, want explicit env loader first", cands[0])
	}
	if cands[1] != filepath.Join("/app/bin", "WebView2Loader.dll") {
		t.Fatalf("cands[1] = %q, want exe-adjacent loader second", cands[1])
	}
	if cands[len(cands)-1] != "WebView2Loader.dll" {
		t.Fatalf("last candidate = %q, want bare WebView2Loader.dll fallback", cands[len(cands)-1])
	}

	roots := BuildEmbeddedWebViewRoots(lookup)
	if len(roots) != 3 {
		t.Fatalf("BuildEmbeddedWebViewRoots len = %d, want 3 (%v)", len(roots), roots)
	}
}

func TestDialogFilterEncodingAndMultiSelectParsing(t *testing.T) {
	// Default filter falls back to All Files (*.*).
	defaultUnits := BuildDialogFilterUTF16(nil)
	if len(defaultUnits) < 2 || defaultUnits[len(defaultUnits)-1] != 0 || defaultUnits[len(defaultUnits)-2] != 0 {
		t.Fatalf("expected double-NUL terminated default filter, got %v", defaultUnits)
	}

	// Custom filters preserve display name + semicolon-separated wildcard extensions.
	units := BuildDialogFilterUTF16([]DialogFilter{
		{Name: "Images", Extensions: []string{"png", ".jpg", "*.webp"}},
		{Name: "Text", Extensions: []string{"txt"}},
	})
	if units[len(units)-1] != 0 || units[len(units)-2] != 0 {
		t.Fatalf("expected double-NUL terminator on custom filters")
	}
	decoded := string(utf16.Decode(units))
	wantDecoded := "Images (*.png;*.jpg;*.webp)\x00*.png;*.jpg;*.webp\x00Text (*.txt)\x00*.txt\x00\x00"
	if decoded != wantDecoded {
		t.Fatalf("BuildDialogFilterUTF16 = %q, want %q", decoded, wantDecoded)
	}

	// Single-file result.
	singleBuf := append(utf16.Encode([]rune(`D:\work\clip.mp4`)), 0, 0)
	gotSingle := ParseOpenFileNameResult(singleBuf, true)
	if len(gotSingle) != 1 || gotSingle[0] != `D:\work\clip.mp4` {
		t.Fatalf("single-select = %v", gotSingle)
	}

	// Multi-select result: dir\0file1\0file2\0\0.
	multiRaw := "D:\\work\x00a.png\x00b.png\x00\x00"
	multiBuf := utf16.Encode([]rune(multiRaw))
	gotMulti := ParseOpenFileNameResult(multiBuf, true)
	if len(gotMulti) != 2 || gotMulti[0] != `D:\work\a.png` || gotMulti[1] != `D:\work\b.png` {
		t.Fatalf("multi-select = %v", gotMulti)
	}

	// MessageBox kind flags.
	if MessageBoxFlagsForKind("warning") != MB_ICONWARNING {
		t.Fatal("expected MB_ICONWARNING")
	}
	if MessageBoxFlagsForKind("error") != MB_ICONERROR {
		t.Fatal("expected MB_ICONERROR")
	}
	if MessageBoxFlagsForKind("info") != MB_ICONINFO {
		t.Fatal("expected MB_ICONINFO")
	}
}

func TestCreateEnvironmentArgPackingAndRuntimeVersion(t *testing.T) {
	const (
		browserPtr uintptr = 0x1001
		userData   uintptr = 0x2002
		envOpts    uintptr = 0x3003
		handler    uintptr = 0x4004
	)

	// 1. Public WebView2Loader.dll!CreateCoreWebView2EnvironmentWithOptions (4 args).
	loaderArgs := PackCreateEnvironmentArgs(false, browserPtr, userData, envOpts, handler)
	if len(loaderArgs) != 4 {
		t.Fatalf("loader arg count = %d, want 4", len(loaderArgs))
	}
	wantLoader := []uintptr{browserPtr, userData, envOpts, handler}
	for i := range wantLoader {
		if loaderArgs[i] != wantLoader[i] {
			t.Errorf("loaderArgs[%d] = 0x%x, want 0x%x", i, loaderArgs[i], wantLoader[i])
		}
	}

	// 2. Internal EmbeddedBrowserWebView.dll!CreateWebViewEnvironmentWithOptionsInternal (5 args).
	internalArgs := PackCreateEnvironmentArgs(true, browserPtr, userData, envOpts, handler)
	if len(internalArgs) != 5 {
		t.Fatalf("internal arg count = %d, want 5", len(internalArgs))
	}
	wantInternal := []uintptr{
		WebView2InternalCheckRunningInstance,
		WebView2RuntimeTypeInstalled,
		userData,
		envOpts,
		handler,
	}
	for i := range wantInternal {
		if internalArgs[i] != wantInternal[i] {
			t.Errorf("internalArgs[%d] = 0x%x, want 0x%x", i, internalArgs[i], wantInternal[i])
		}
	}
	if internalArgs[0] != 1 || internalArgs[1] != 0 {
		t.Fatalf("internalArgs prefix = (%d, %d), want (1, 0)", internalArgs[0], internalArgs[1])
	}

	// 3. Extract installed Evergreen runtime version from EmbeddedBrowserWebView.dll path.
	versionCases := []struct {
		path string
		want string
	}{
		{
			path: `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\158.0.4370.61\EBWebView\x64\EmbeddedBrowserWebView.dll`,
			want: "158.0.4370.61",
		},
		{
			path: `D:/WebView2Runtime/Application/131.0.2903.86/EBWebView/arm64/EmbeddedBrowserWebView.dll`,
			want: "131.0.2903.86",
		},
		{
			path: `C:\app\WebView2Loader.dll`,
			want: DefaultTargetCompatibleBrowserVersion,
		},
		{
			path: "",
			want: DefaultTargetCompatibleBrowserVersion,
		},
	}
	for _, tc := range versionCases {
		if got := ExtractWebView2RuntimeVersion(tc.path); got != tc.want {
			t.Errorf("ExtractWebView2RuntimeVersion(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}

	// 4. Allowed origins for custom scheme must use valid scheme://host patterns, never bare "*".
	origins := DefaultAllowedOriginsForScheme("gouri")
	if len(origins) == 0 {
		t.Fatal("expected non-empty allowed origins")
	}
	for _, o := range origins {
		if o == "*" || !strings.Contains(o, "://") {
			t.Errorf("invalid custom scheme allowed origin %q (must include scheme://)", o)
		}
	}
	if origins[0] != "gouri://*" {
		t.Errorf("first allowed origin = %q, want %q", origins[0], "gouri://*")
	}

	// 5. CreateWindowExW params must use standard overlapped window (exStyle=0)
	// and non-negative coordinates in both smoke-test and normal modes.
	for _, smoke := range []bool{false, true} {
		exStyle, x, y := ComputeCreateWindowParams(smoke, 816, 639, 1920, 1080)
		if exStyle != 0 {
			t.Errorf("ComputeCreateWindowParams(smoke=%v) exStyle = 0x%x, want 0", smoke, exStyle)
		}
		if x < 0 || y < 0 {
			t.Errorf("ComputeCreateWindowParams(smoke=%v) pos = (%d, %d), want non-negative coordinates", smoke, x, y)
		}
	}
}

func TestWebView2ColorPackingAndHexConversion(t *testing.T) {
	c := COREWEBVIEW2_COLOR{A: 0x80, R: 0x11, G: 0x22, B: 0x33}
	want := uintptr(0x33221180)
	if got := c.Pack(); got != want {
		t.Fatalf("COREWEBVIEW2_COLOR.Pack() = 0x%08x, want 0x%08x", got, want)
	}

	transparent := COREWEBVIEW2_COLOR{A: 0, R: 0, G: 0, B: 0}
	if transparent.Pack() != 0 {
		t.Fatalf("transparent color pack = 0x%x, want 0", transparent.Pack())
	}

	cases := []struct {
		hex  string
		want COREWEBVIEW2_COLOR
		ok   bool
	}{
		{"#141416", COREWEBVIEW2_COLOR{A: 0xff, R: 0x14, G: 0x14, B: 0x16}, true},
		{"#14141680", COREWEBVIEW2_COLOR{A: 0x80, R: 0x14, G: 0x14, B: 0x16}, true},
		{"#abc", COREWEBVIEW2_COLOR{A: 0xff, R: 0xaa, G: 0xbb, B: 0xcc}, true},
		{"#abcd", COREWEBVIEW2_COLOR{A: 0xdd, R: 0xaa, G: 0xbb, B: 0xcc}, true},
		{"invalid", COREWEBVIEW2_COLOR{}, false},
	}
	for _, tc := range cases {
		got, ok := WebView2ColorFromHex(tc.hex)
		if ok != tc.ok {
			t.Errorf("WebView2ColorFromHex(%q) ok = %v, want %v", tc.hex, ok, tc.ok)
			continue
		}
		if ok && got != tc.want {
			t.Errorf("WebView2ColorFromHex(%q) = %+v, want %+v", tc.hex, got, tc.want)
		}
	}
}

func TestController2AndDirectCompositionVTableLayout(t *testing.T) {
	ptrSize := unsafe.Sizeof(uintptr(0))

	// ICoreWebView2Controller2 slots: GetDefaultBackgroundColor = 26, PutDefaultBackgroundColor = 27.
	if got := unsafe.Offsetof(ICoreWebView2Controller2Vtbl{}.GetDefaultBackgroundColor) / ptrSize; got != 26 {
		t.Fatalf("Controller2.GetDefaultBackgroundColor slot = %d, want 26", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2Controller2Vtbl{}.PutDefaultBackgroundColor) / ptrSize; got != 27 {
		t.Fatalf("Controller2.PutDefaultBackgroundColor slot = %d, want 27", got)
	}

	// ICoreWebView2Environment3 slot: CreateCoreWebView2CompositionController = 9.
	if got := unsafe.Offsetof(ICoreWebView2Environment3Vtbl{}.CreateCoreWebView2CompositionController) / ptrSize; got != 9 {
		t.Fatalf("Environment3.CreateCoreWebView2CompositionController slot = %d, want 9", got)
	}

	// ICoreWebView2CompositionController slots: 3..10.
	compChecks := []struct {
		name string
		off  uintptr
		slot uintptr
	}{
		{"GetRootVisualTarget", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.GetRootVisualTarget), 3},
		{"PutRootVisualTarget", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.PutRootVisualTarget), 4},
		{"SendMouseInput", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.SendMouseInput), 5},
		{"SendPointerInput", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.SendPointerInput), 6},
		{"GetCursor", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.GetCursor), 7},
		{"GetSystemCursorId", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.GetSystemCursorId), 8},
		{"AddCursorChanged", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.AddCursorChanged), 9},
		{"RemoveCursorChanged", unsafe.Offsetof(ICoreWebView2CompositionControllerVtbl{}.RemoveCursorChanged), 10},
	}
	for _, c := range compChecks {
		if got := c.off / ptrSize; got != c.slot {
			t.Fatalf("CompositionController.%s slot = %d, want %d", c.name, got, c.slot)
		}
	}

	// IDCompositionDevice slots: Commit = 3, CreateTargetForHwnd = 6, CreateVisual = 7.
	if got := unsafe.Offsetof(IDCompositionDeviceVtbl{}.Commit) / ptrSize; got != 3 {
		t.Fatalf("IDCompositionDevice.Commit slot = %d, want 3", got)
	}
	if got := unsafe.Offsetof(IDCompositionDeviceVtbl{}.CreateTargetForHwnd) / ptrSize; got != 6 {
		t.Fatalf("IDCompositionDevice.CreateTargetForHwnd slot = %d, want 6", got)
	}
	if got := unsafe.Offsetof(IDCompositionDeviceVtbl{}.CreateVisual) / ptrSize; got != 7 {
		t.Fatalf("IDCompositionDevice.CreateVisual slot = %d, want 7", got)
	}

	// IDCompositionTarget slot: SetRoot = 3.
	if got := unsafe.Offsetof(IDCompositionTargetVtbl{}.SetRoot) / ptrSize; got != 3 {
		t.Fatalf("IDCompositionTarget.SetRoot slot = %d, want 3", got)
	}

	// IDCompositionVisual slots: SetContent = 15, AddVisual = 16, RemoveVisual = 17, RemoveAllVisuals = 18.
	if got := unsafe.Offsetof(IDCompositionVisualVtbl{}.SetContent) / ptrSize; got != 15 {
		t.Fatalf("IDCompositionVisual.SetContent slot = %d, want 15", got)
	}
	if got := unsafe.Offsetof(IDCompositionVisualVtbl{}.AddVisual) / ptrSize; got != 16 {
		t.Fatalf("IDCompositionVisual.AddVisual slot = %d, want 16", got)
	}
	if got := unsafe.Offsetof(IDCompositionVisualVtbl{}.RemoveVisual) / ptrSize; got != 17 {
		t.Fatalf("IDCompositionVisual.RemoveVisual slot = %d, want 17", got)
	}
	if got := unsafe.Offsetof(IDCompositionVisualVtbl{}.RemoveAllVisuals) / ptrSize; got != 18 {
		t.Fatalf("IDCompositionVisual.RemoveAllVisuals slot = %d, want 18", got)
	}

	// Ensure all new IIDs are non-zero and mutually distinct.
	iids := []GUID{
		IIDCoreWebView2Controller2,
		IIDCoreWebView2Environment3,
		IIDCoreWebView2CompositionController,
		IIDCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler,
		IIDCoreWebView2CursorChangedEventHandler,
		IIDDCompositionDevice,
		IIDDCompositionTarget,
		IIDDCompositionVisual,
	}
	seen := make(map[GUID]bool, len(iids))
	for i, g := range iids {
		if g == (GUID{}) {
			t.Fatalf("IID[%d] is zero", i)
		}
		if seen[g] {
			t.Fatalf("IID[%d] duplicates another IID: %+v", i, g)
		}
		seen[g] = true
	}
}

func TestWinSchemeTaskWindowLabel(t *testing.T) {
	task := &mockWinSchemeTask{windowLabel: "secondary"}
	if got := task.WindowLabel(); got != "secondary" {
		t.Fatalf("WindowLabel() = %q, want %q", got, "secondary")
	}
}

func TestDefaultAllowedOriginsCrossScheme(t *testing.T) {
	contains := func(list []string, target string) bool {
		for _, item := range list {
			if item == target {
				return true
			}
		}
		return false
	}

	// Non-gouri custom scheme must automatically permit gouri://* cross-origin fetch().
	assetOrigins := DefaultAllowedOriginsForScheme("asset")
	for _, want := range []string{"asset://*", "gouri://*", "http://*", "https://*"} {
		if !contains(assetOrigins, want) {
			t.Errorf("DefaultAllowedOriginsForScheme(asset) = %v, missing %q", assetOrigins, want)
		}
	}
	if assetOrigins[0] != "asset://*" {
		t.Errorf("first origin for asset = %q, want %q", assetOrigins[0], "asset://*")
	}

	// Multiple registered custom schemes must cross-allow each other without duplicates.
	customOrigins := DefaultAllowedOriginsForScheme("custom", "gouri", "asset", "datax", "http", "CUSTOM", "")
	wantAll := []string{"custom://*", "gouri://*", "http://*", "https://*", "asset://*", "datax://*"}
	if len(customOrigins) != len(wantAll) {
		t.Fatalf("DefaultAllowedOriginsForScheme(custom, ...) = %v, want %v", customOrigins, wantAll)
	}
	for i, want := range wantAll {
		if customOrigins[i] != want {
			t.Errorf("customOrigins[%d] = %q, want %q", i, customOrigins[i], want)
		}
	}

	// Empty scheme defaults to gouri.
	defOrigins := DefaultAllowedOriginsForScheme("")
	if len(defOrigins) < 3 || defOrigins[0] != "gouri://*" {
		t.Fatalf("DefaultAllowedOriginsForScheme('') = %v, want gouri://* first", defOrigins)
	}
}

func TestCompositionMouseInputTranslationAndPacking(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(TRACKMOUSEEVENT{}); got != 24 {
			t.Fatalf("sizeof(TRACKMOUSEEVENT) on 64-bit = %d, want 24", got)
		}
	}

	// Positive and negative POINT packing must not sign-extend X into Y.
	pPos := POINT{X: 320, Y: 240}
	if packed := pPos.Pack64(); uint32(packed) != 320 || uint32(packed>>32) != 240 {
		t.Fatalf("POINT{320,240}.Pack64() = 0x%016x", packed)
	}
	pNeg := POINT{X: -12, Y: -34}
	packedNeg := pNeg.Pack64()
	if gotX, gotY := int32(uint32(packedNeg)), int32(uint32(packedNeg>>32)); gotX != -12 || gotY != -34 {
		t.Fatalf("POINT{-12,-34}.Pack64() unpacked to (%d, %d), want (-12, -34)", gotX, gotY)
	}

	// WM_MOUSEMOVE with negative drag coordinates and Shift+Ctrl+LButton virtual keys.
	vkeys := uintptr(COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_LEFT_BUTTON |
		COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_SHIFT |
		COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL)
	ev, ok := TranslateWin32MouseMessage(WM_MOUSEMOVE, vkeys, MakePointsLParam(-15, 220))
	if !ok || ev.Kind != COREWEBVIEW2_MOUSE_EVENT_KIND_MOVE || !ev.IsMouseMove ||
		ev.VirtualKeys != uint32(vkeys) || ev.Point != (POINT{X: -15, Y: 220}) || ev.IsScreenCoords {
		t.Fatalf("WM_MOUSEMOVE translated to (%+v, %v)", ev, ok)
	}

	// Button down / up / double-click mappings.
	buttonCases := []struct {
		msg      uintptr
		wantKind uint32
		down     bool
		up       bool
	}{
		{WM_LBUTTONDOWN, COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOWN, true, false},
		{WM_LBUTTONUP, COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_UP, false, true},
		{WM_LBUTTONDBLCLK, COREWEBVIEW2_MOUSE_EVENT_KIND_LEFT_BUTTON_DOUBLE_CLICK, false, false},
		{WM_RBUTTONDOWN, COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOWN, true, false},
		{WM_RBUTTONUP, COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_UP, false, true},
		{WM_RBUTTONDBLCLK, COREWEBVIEW2_MOUSE_EVENT_KIND_RIGHT_BUTTON_DOUBLE_CLICK, false, false},
		{WM_MBUTTONDOWN, COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOWN, true, false},
		{WM_MBUTTONUP, COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_UP, false, true},
		{WM_MBUTTONDBLCLK, COREWEBVIEW2_MOUSE_EVENT_KIND_MIDDLE_BUTTON_DOUBLE_CLICK, false, false},
	}
	for _, tc := range buttonCases {
		got, ok := TranslateWin32MouseMessage(tc.msg, uintptr(COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_LEFT_BUTTON), MakePointsLParam(100, 50))
		if !ok || got.Kind != tc.wantKind || got.IsButtonDown != tc.down || got.IsButtonUp != tc.up ||
			got.Point != (POINT{X: 100, Y: 50}) || got.RetVal != 0 {
			t.Errorf("msg 0x%x => (%+v, %v), want kind=0x%x down=%v up=%v", tc.msg, got, ok, tc.wantKind, tc.down, tc.up)
		}
	}

	// XBUTTON messages populate mouseData with XBUTTON1/XBUTTON2 and return TRUE (1).
	xWParam := uintptr(2<<16) | uintptr(COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_X_BUTTON2)
	xEv, ok := TranslateWin32MouseMessage(WM_XBUTTONDOWN, xWParam, MakePointsLParam(42, 84))
	if !ok || xEv.Kind != COREWEBVIEW2_MOUSE_EVENT_KIND_X_BUTTON_DOWN || xEv.MouseData != 2 || !xEv.IsButtonDown || xEv.RetVal != 1 {
		t.Fatalf("WM_XBUTTONDOWN => (%+v, %v)", xEv, ok)
	}

	// WM_MOUSEWHEEL preserves signed negative delta (-120) and flags screen coordinates.
	negDelta := int16(-120)
	wheelWParam := (uintptr(uint16(negDelta)) << 16) | uintptr(COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL)
	wEv, ok := TranslateWin32MouseMessage(WM_MOUSEWHEEL, wheelWParam, MakePointsLParam(500, 300))
	if !ok || wEv.Kind != COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL || !wEv.IsScreenCoords ||
		int32(wEv.MouseData) != -120 || wEv.VirtualKeys != COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL ||
		wEv.Point != (POINT{X: 500, Y: 300}) {
		t.Fatalf("WM_MOUSEWHEEL(-120) => (%+v, %v)", wEv, ok)
	}

	// WM_MOUSEHWHEEL preserves positive delta (+120) and flags screen coordinates.
	hWheelWParam := uintptr(uint16(120)) << 16
	hwEv, ok := TranslateWin32MouseMessage(WM_MOUSEHWHEEL, hWheelWParam, MakePointsLParam(64, 96))
	if !ok || hwEv.Kind != COREWEBVIEW2_MOUSE_EVENT_KIND_HORIZONTAL_WHEEL || !hwEv.IsScreenCoords || int32(hwEv.MouseData) != 120 {
		t.Fatalf("WM_MOUSEHWHEEL(+120) => (%+v, %v)", hwEv, ok)
	}

	// WM_MOUSELEAVE produces LEAVE with zero keys/point.
	lEv, ok := TranslateWin32MouseMessage(WM_MOUSELEAVE, 0, 0)
	if !ok || lEv.Kind != COREWEBVIEW2_MOUSE_EVENT_KIND_LEAVE || !lEv.IsMouseLeave || lEv.Point != (POINT{}) {
		t.Fatalf("WM_MOUSELEAVE => (%+v, %v)", lEv, ok)
	}

	// Non-mouse messages are ignored.
	if _, ok := TranslateWin32MouseMessage(WM_SIZE, 0, 0); ok {
		t.Fatal("WM_SIZE unexpectedly matched mouse translator")
	}
	if _, ok := TranslateWin32MouseMessage(WM_SETCURSOR, 0, HTCLIENT); ok {
		t.Fatal("WM_SETCURSOR unexpectedly matched mouse translator")
	}
}

func TestResolveCustomSchemeVirtualHostRouting(t *testing.T) {
	registered := map[string]bool{
		"gouri":  true,
		"asset":  true,
		"custom": true,
	}
	has := func(s string) bool { return registered[s] }

	cases := []struct {
		rawURL     string
		wantScheme string
		wantOK     bool
	}{
		{"gouri://localhost/index.html", "gouri", true},
		{"asset://localhost/%2Ftmp%2Ffile.bin", "asset", true},
		{"custom://localhost/items/1?k=v", "custom", true},
		{"http://gouri.localhost/index.html", "gouri", true},
		{"https://gouri.localhost/app.js", "gouri", true},
		{"http://asset.localhost/%2Ftmp%2Ffile.bin", "asset", true},
		{"https://asset.localhost/%2Ftmp%2Ffile.bin", "asset", true},
		{"HTTP://CUSTOM.LOCALHOST/api/v1?x=1", "custom", true},
		// Explicit port must not hijack dev servers.
		{"http://custom.localhost:5173/index.html", "", false},
		// Unregistered virtual-host scheme must not be intercepted.
		{"http://unknown.localhost/index.html", "", false},
		// Multi-label subdomains must not match.
		{"http://sub.custom.localhost/index.html", "", false},
		// Standard localhost and remote hosts must not match.
		{"http://localhost/index.html", "", false},
		{"http://localhost:5173/", "", false},
		{"https://example.com/custom.localhost", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := ResolveCustomScheme(tc.rawURL, has)
		if ok != tc.wantOK || got != tc.wantScheme {
			t.Errorf("ResolveCustomScheme(%q) = (%q, %v), want (%q, %v)", tc.rawURL, got, ok, tc.wantScheme, tc.wantOK)
		}
	}
	if got, ok := ResolveCustomScheme("http://custom.localhost/x", nil); ok || got != "" {
		t.Fatalf("ResolveCustomScheme with nil lookup = (%q, %v), want ('', false)", got, ok)
	}
}

func TestIsHarmlessControllerAbort(t *testing.T) {
	if !IsHarmlessControllerAbort(HRESULT_E_ABORT, false) {
		t.Fatal("E_ABORT must be treated as harmless even before windowClosed flag is observed")
	}
	if !IsHarmlessControllerAbort(HRESULT_E_ABORT, true) {
		t.Fatal("E_ABORT on closed window must be treated as harmless")
	}
	if !IsHarmlessControllerAbort(HRESULT_E_FAIL, true) {
		t.Fatal("any failure after windowClosed=true must be treated as harmless")
	}
	if IsHarmlessControllerAbort(HRESULT_E_FAIL, false) {
		t.Fatal("E_FAIL on open window must not be treated as harmless")
	}
	if IsHarmlessControllerAbort(HRESULT_E_INVALIDARG, false) {
		t.Fatal("E_INVALIDARG on open window must not be treated as harmless")
	}
}
