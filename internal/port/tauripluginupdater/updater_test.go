// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginupdater

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/choism4/gouri/internal/port/minisignverify"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/minisign"
)

// The keys and signatures are those of the tests of tauri-plugin-updater. The payload is `test`.
const (
	publicKey = "untrusted comment: minisign public key: A49EF4746FA6E6D7\nRWTX5qZvdPSepDGWg2bz8n6ArQnBMwgQK1geVosorcbLzcunD+KJ+cYe"
	signature = "untrusted comment: signature from tauri secret key\nRUTX5qZvdPSepPF2zsjvP/L/TQtBLRnWRvaq+4omK1UEugtQp/USrGiI1v762sDy3id3aor7bRC9ETyeot6lMHHrWoZ5hjUM1Qc=\n" +
		"trusted comment: timestamp:1791649051\tfile:payload\tversion:2.0.0\nDDq2CLOEl5cQmC2eJRHlnZPVViOZsu1CjpPKQoei4A/XBfkDqGO0B+QMrcrHgEQ5qV3mne75tdFWhJpqUXh9AA=="
	unversionedPublicKey = "untrusted comment: minisign public key E7620F1842B4E81F\nRWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3"
	unversionedSignature = "untrusted comment: signature from minisign secret key\nRUQf6LRCGA9i559r3g7V1qNyJDApGip8MfqcadIgT9CuhV3EMhHoN1mGTkUidF/z7SrlQgXdy8ofjb7bNJJylDOocrCo8KLzZwo=\n" +
		"trusted comment: timestamp:1633700835\tfile:test\tprehashed\nwLMDjy9FLAuxZ3q4NlEvkgtyhrr0gtTu6KC4KBJdITbbOeAi1zBIYo0v4iTgt8jJpIidRJnp94ABQkJAgAooBQ=="
)

func encode(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func ownTarget() string { return updaterOS(runtime.GOOS) + "-" + updaterArch(runtime.GOARCH) }

// page is a webview that calls the commands of the plugin.
type page struct {
	api     updaterAPI
	t       *testing.T
	builder func() (*UpdaterBuilder, error)
	table   *resources.ResourceTable
	events  []string
}

func (p *page) Label() string                            { return "main" }
func (p *page) IsRegistered() bool                       { return true }
func (p *page) Eval(string) error                        { return nil }
func (p *page) ChannelQueue() *ipc.ChannelDataIpcQueue   { return nil }
func (p *page) StateManager() any                        { return nil }
func (p *page) ResourcesTable() *resources.ResourceTable { return p.table }
func (p *page) ChannelInterceptor() ipc.ChannelInterceptorFn {
	return func(_ ipc.Webview, _ ipc.CallbackFn, _ int, body ipc.InvokeResponseBody) bool {
		p.events = append(p.events, string(body.JSON))
		return true
	}
}

// The commands ask the webview of the page for this.
var _ interface {
	ResourcesTable() *resources.ResourceTable
} = (*tauri.Webview)(nil)

func buildApp(t *testing.T, config map[string]any) (*tauri.App, error) {
	t.Helper()
	return buildAppVersion(t, config, "")
}

func buildAppVersion(t *testing.T, config map[string]any, version string) (*tauri.App, error) {
	t.Helper()
	builder, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(Init(nil))
	if err != nil {
		t.Fatal(err)
	}
	ctx := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "the app", Version: "1.0.0"}}
	if version != "" {
		ctx.TauriPluginVersions = map[string]string{"updater": version}
	}
	if config != nil {
		ctx.Config.Plugins = tauriutils.PluginConfig{"updater": config}
	}
	app, err := builder.Build(ctx)
	if err == nil {
		t.Cleanup(app.Close)
	}
	return app, err
}

func newPage(t *testing.T, config map[string]any) *page {
	t.Helper()
	return newPageVersion(t, config, "")
}

func newPageVersion(t *testing.T, config map[string]any, version string) *page {
	t.Helper()
	app, err := buildAppVersion(t, config, version)
	if err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "app")
	return &page{t: t, api: tauri.ManagedState[State](app.Handle()).Get().api, table: resources.NewTable(), builder: func() (*UpdaterBuilder, error) {
		b, err := NewUpdaterBuilder(app.Handle())
		if err != nil {
			return nil, err
		}
		b.executablePath = executable // the binary of a test may be behind a link, which tauri refuses
		return b, nil
	}}
}

func TestBuilder(t *testing.T) {
	s := newServer(t)
	builder := func(configure func(*UpdaterBuilder) error) *UpdaterBuilder {
		t.Helper()
		b, err := newPage(t, s.config("windows", map[string]any{"installerArgs": []any{"/A"}})).builder()
		if err != nil {
			t.Fatal(err)
		}
		if err := configure(b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	check := func(b *UpdaterBuilder) (*Update, error) {
		t.Helper()
		u, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		return u.Check(t.Context())
	}
	exited, transports := 0, 0
	executable := filepath.Join(t.TempDir(), "program")
	b := builder(func(b *UpdaterBuilder) error {
		b.InstallerArgs("/B")
		b.RestartAfterInstall(false)
		b.OnBeforeExit(func() { exited++ })
		b.ExecutablePath(executable)
		b.ConfigureClient(func(*http.Transport) { transports++ })
		b.NoProxy()
		b.Timeout(time.Minute)
		b.Target(ownTarget())
		return b.Endpoints(s.URL+"/missing", s.URL+"/release/{{target}}")
	})
	u, err := check(b)
	if err != nil || u == nil {
		t.Fatal(u, err)
	}
	u.context.onBeforeExit()
	if c := u.context; !slices.Equal(c.installerArgs, []string{"/A", "/B"}) || c.restartAfterInstall || exited != 1 || transports != 2 || !u.noProxy {
		t.Errorf("%+v, %d clients, %d exits", c, transports, exited)
	}
	if want := map[bool]string{true: executable, false: filepath.Dir(executable)}[runtime.GOOS == "linux"]; u.extractPath != want {
		t.Errorf("replaces %s, want %s", u.extractPath, want)
	}
	if last := s.requests[len(s.requests)-1].URL.Path; last != "/release/"+ownTarget() || Target() != ownTarget() {
		t.Errorf("%s, %s", last, Target())
	}
	raw, err := serdejson.Marshal(u.RawJSON)
	if err != nil {
		t.Fatal(err)
	}

	// The answer that was kept is an update as long as the application has not that version.
	restore := func(b *UpdaterBuilder, raw string) (*Update, error) {
		t.Helper()
		u, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		return u.RestoreUpdate([]byte(raw))
	}
	kept, err := restore(b, raw)
	if err != nil || kept == nil || kept.Version != "2.0.0" || !kept.context.config.RequireSignedVersion || b.context.config.RequireSignedVersion {
		t.Errorf("%+v, %v", kept, err)
	}
	b.currentVersion = "2.0.0"
	if kept, err := restore(b, raw); kept != nil || err != nil {
		t.Error("the version of the application", kept, err)
	}
	b.VersionComparator(func(current Version, r *RemoteRelease) bool { return current == r.Version })
	b.Pubkey("other")
	if kept, err := restore(b, raw); err != nil || kept == nil || kept.context.config.Pubkey != "other" {
		t.Error("a comparator", kept, err)
	}
	for raw, want := range map[string]string{"{": "EOF while parsing an object at line 1 column 1", "{}": "missing field `version`"} {
		if _, err := restore(b, raw); err == nil || err.Error() != want {
			t.Errorf("%s: %v", raw, err)
		}
	}

	for name, err := range map[string]error{
		"relative URL without a base": b.Endpoints("x"),
		"invalid HTTP header name":    b.Header("a b", ""),
		ErrInsecureTransportProtocol.Error(): func() error {
			b.context.config.DangerousInsecureTransportProtocol = false
			return b.Endpoints("http://a.example")
		}(),
	} {
		if err == nil || err.Error() != name {
			t.Errorf("%v, want %s", err, name)
		}
	}
	t.Setenv("GOURI_DEV", "1")
	if err := b.Endpoints("http://a.example"); err != nil {
		t.Errorf("in development: %v", err)
	}
}

// invoke gives the JSON of the answer, or of the error with "error " before it.
func (p *page) invoke(cmd, args string) string {
	p.t.Helper()
	got := make(chan ipc.InvokeResponse, 1)
	resolver := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { got <- r }, cmd, 1, 2)
	if !extendAPI(p.api, p.builder, ipc.Invoke{Message: ipc.NewInvokeMessage(p, cmd, ipc.NewInvokeBodyJSON(json.RawMessage(args)), nil), Resolver: resolver}) {
		return "no command"
	}
	r := <-got
	if r.IsErr {
		var text string
		if err := json.Unmarshal(r.Err.Value, &text); err != nil {
			p.t.Errorf("%s answers an error that is no string: %s", cmd, r.Err.Value)
		}
		return "error " + text
	}
	return string(r.Ok.JSON)
}

// server has the release at /release, with the payload at /package.
type server struct {
	*httptest.Server
	status   int
	release  string
	payload  string
	requests []*http.Request
}

func newServer(t *testing.T) *server {
	s := &server{status: 200, payload: "test"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests = append(s.requests, r)
		switch {
		case strings.HasPrefix(r.URL.Path, "/release"):
			w.WriteHeader(s.status)
			_, _ = w.Write([]byte(s.release))
		case r.URL.Path == "/package":
			_, _ = w.Write([]byte(s.payload))
		case r.URL.Path == "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	s.release = s.manifest("2.0.0", signature)
	return s
}

func (s *server) manifest(version, signature string) string {
	return fmt.Sprintf(`{"version":%q,"notes":"Release notes","pub_date":"2025-01-01T00:00:00Z","url":"unused:","platforms":{%q:{"url":"%s/package","signature":%q}}}`,
		version, ownTarget(), s.URL, encode(signature))
}

func (s *server) config(more ...any) map[string]any {
	c := map[string]any{"endpoints": []any{s.URL + "/release"}, "pubkey": encode(publicKey), "dangerousInsecureTransportProtocol": true}
	for i := 0; i < len(more); i += 2 {
		c[more[i].(string)] = more[i+1]
	}
	return c
}

func decode(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber() // for the rid
	if err := d.Decode(&m); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return m
}

func TestCheckAndDownload(t *testing.T) {
	s := newServer(t)
	p := newPage(t, s.config())
	answer := p.invoke("check", `{"headers":[["X-Test","a"]]}`)
	m := decode(t, answer)
	rid := m["rid"]
	delete(m, "rid")
	want := map[string]any{"currentVersion": "1.0.0", "version": "2.0.0", "date": "2025-01-01T00:00:00Z", "body": "Release notes", "rawJson": decode(t, s.release)}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("check = %s, want a rid and %v", answer, want)
	}
	r := s.requests[0]
	if r.Header.Get("Accept") != "application/json" || r.UserAgent() != "tauri-plugin-updater/2.14.1" || r.Header.Get("X-Test") != "a" || r.Header.Get("Accept-Encoding") != "" {
		t.Errorf("check sends %v", r.Header)
	}

	bytesRID := p.invoke("download", fmt.Sprintf(`{"rid":%v,"onEvent":"__CHANNEL__:3"}`, rid))
	if strings.HasPrefix(bytesRID, "error") {
		t.Fatal(bytesRID)
	}
	if got := fmt.Sprint(p.events); got != `[{"event":"Started","data":{"contentLength":4}} {"event":"Progress","data":{"chunkLength":4}} {"event":"Finished"}]` {
		t.Errorf("events %s", got)
	}
	r = s.requests[1]
	if r.Header.Get("Accept") != "application/octet-stream" || r.Header.Get("X-Test") != "a" {
		t.Errorf("download sends %v", r.Header)
	}
	if got := p.invoke("download", fmt.Sprintf(`{"rid":%v,"onEvent":"__CHANNEL__:3","headers":[["X-Two","b"],["X-Two","c"]]}`, rid)); strings.HasPrefix(got, "error") {
		t.Error(got)
	}
	r = s.requests[2]
	if fmt.Sprint(r.Header["X-Two"]) != "[b c]" || r.Header.Get("X-Test") != "" {
		t.Errorf("download with headers sends %v", r.Header)
	}

	// The payload is no installer of any system: install gets to it only with the right signature.
	if got := p.invoke("install", fmt.Sprintf(`{"updateRid":%v,"bytesRid":%s}`, rid, bytesRID)); !strings.HasPrefix(got, "error ") || strings.Contains(got, "signature") {
		t.Errorf("install = %s", got)
	}
	data := p.table.Add(downloadedBytes("tampered"))
	if got := p.invoke("install", fmt.Sprintf(`{"updateRid":%v,"bytesRid":%d}`, rid, data)); got != "error The signature verification failed" {
		t.Errorf("install of other bytes = %s", got)
	}
}

func TestUpdaterAcceptByVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		replace bool
	}{{"2.0.2", true}, {"2.6.1", true}, {"2.7.0", true}, {"2.7.1", false}, {"2.14.1", false}, {"", false}} {
		t.Run(tc.version, func(t *testing.T) {
			s := newServer(t)
			p := newPageVersion(t, s.config(), tc.version)
			response := decode(t, p.invoke("check", `{"headers":[["aCcEpT","text/plain"]]}`))
			rid := response["rid"]
			for _, extra := range []string{"", `,"headers":[["ACCEPT","application/custom"]]`} {
				if got := p.invoke("download", fmt.Sprintf(`{"rid":%v,"onEvent":"__CHANNEL__:3"%s}`, rid, extra)); strings.HasPrefix(got, "error") {
					t.Fatal(got)
				}
			}
			want := []string{"text/plain", "text/plain", "application/custom"}
			if tc.replace {
				want = []string{"application/json", "application/octet-stream", "application/octet-stream"}
			}
			if len(s.requests) != len(want) {
				t.Fatalf("got %d requests", len(s.requests))
			}
			for i, r := range s.requests {
				if got := r.Header.Values("Accept"); !slices.Equal(got, []string{want[i]}) {
					t.Errorf("request %d: Accept %q, want %q", i, got, want[i])
				}
			}
		})
	}
}

func TestCheckByVersion(t *testing.T) {
	for _, tc := range []struct {
		version                                     string
		available, raw, requestOption, configOption bool
	}{
		{"2.0.0", true, false, false, false},
		{"2.4.0", true, true, false, false},
		{"2.6.1", true, true, false, false},
		{"2.7.0", false, true, false, false},
		{"2.8.0", false, true, true, false},
		{"2.11.0", false, true, true, false},
		{"2.12.0", false, true, false, true},
		{"2.14.1", false, true, false, true},
	} {
		t.Run(tc.version, func(t *testing.T) {
			s := newServer(t)
			p := newPageVersion(t, s.config(), tc.version)
			info := decode(t, p.invoke("check", `{}`))
			_, raw := info["rawJson"]
			available, hasFlag := info["available"]
			if info["rid"] == nil || info["currentVersion"] != "1.0.0" || info["version"] != "2.0.0" || raw != tc.raw || hasFlag != tc.available || (hasFlag && available != true) {
				t.Errorf("available: %v", info)
			}
			date := "2025-01-01T00:00:00Z"
			if tc.available {
				date = "2025-01-01 0:00:00.0 +00:00:00"
			}
			if info["date"] != date {
				t.Errorf("date: got %v want %q", info["date"], date)
			}
			if got := s.requests[0].UserAgent(); got != "tauri-plugin-updater/"+tc.version {
				t.Errorf("agent %q", got)
			}
			s.release = s.manifest("0.9.0", signature)
			empty := decode(t, p.invoke("check", `{}`))
			if tc.available {
				value, raw := empty["rawJson"]
				if empty["available"] != false || empty["currentVersion"] != "" || empty["version"] != "" || empty["rid"] != nil || raw != tc.raw || value != nil {
					t.Errorf("empty: %v", empty)
				}
			} else if empty != nil {
				t.Errorf("expected null, got %v", empty)
			}
			req := decode(t, p.invoke("check", `{"allowDowngrades":true}`))
			if (req["version"] == "0.9.0") != tc.requestOption {
				t.Errorf("per-request option: %v", req)
			}
			if got := p.invoke("check", `{"allowDowngrades":"yes"}`); strings.Contains(got, "expected a boolean") != tc.requestOption {
				t.Errorf("option type: %s", got)
			}
			p = newPageVersion(t, s.config("allowDowngrades", true), tc.version)
			cfg := decode(t, p.invoke("check", `{}`))
			if (cfg["version"] == "0.9.0") != tc.configOption {
				t.Errorf("config option: %v", cfg)
			}
		})
	}
}

func TestCheckAnswers(t *testing.T) {
	s := newServer(t)
	none := "None of the fallback platforms `[\"" + ownTarget() + "\"]` were found in the response `platforms` object"
	if runtime.GOOS == "darwin" {
		none = "None of the fallback platforms `[\"" + ownTarget() + "-app\", \"" + ownTarget() + "\"]` were found in the response `platforms` object"
	}
	for _, tc := range []struct {
		name    string
		status  int
		release string
		args    string
		want    string
	}{
		{"no content", 204, "", `{}`, "null"},
		{"short header", 204, "", `{"headers":[["x"]]}`, "error invalid args `headers` for command `check`: invalid length 1, expected a tuple of size 2"},
		{"server error", 500, "failed", `{}`, "error Could not fetch a valid release JSON from the remote"},
		{"the same version", 200, s.manifest("1.0.0", signature), `{}`, "null"},
		{"an old version for others", 200, `{"version":"0.9.0","platforms":{}}`, `{}`, "null"},
		{"a version for others", 200, `{"version":"v2.0.0","platforms":{}}`, `{}`, "error " + none},
		{"a version not for the target", 200, s.manifest("2.0.0", signature), `{"target":"mine"}`, "error the platform `mine` was not found in the response `platforms` object"},
		{"no JSON", 200, "<html>", `{}`, "error error decoding response body for url (" + s.URL + "/release)"},
		{"no version", 200, `{}`, `{}`, "error missing field `version`"},
		{"a wrong version", 200, `{"version":"2.0"}`, `{}`, "error unexpected end of input while parsing minor version number"},
		{"a wrong date", 200, `{"version":"2.0.0","pub_date":"yesterday"}`, `{}`, "error invalid value for `pub_date`: the 'year' component could not be parsed"},
		{"a wrong address", 200, `{"version":"2.0.0","url":"x","signature":""}`, `{}`, `error relative URL without a base: "x"`},
		{"a list", 200, `["2.0.0"]`, `{}`, "error invalid length 1, expected struct InnerRemoteRelease with 6 elements"},
		{"a list of others", 200, `[1]`, `{}`, "error invalid type: integer `1`, expected a string"},
		{"two faults", 200, `{"version":1,"notes":2}`, `{}`, "error invalid type: integer `2`, expected a string"},
		{"two names", 200, `{"version":"2.0.0","name":"2.0.0"}`, `{}`, "error duplicate field `version`"},
		{"no address", 200, `{"version":"2.0.0","signature":""}`, `{}`, "error the `url` field was not set on the updater response"},
		{"no signature", 200, `{"version":"2.0.0","url":"https://example.invalid"}`, `{}`, "error the `signature` field was not set on the updater response"},
		{"no time", 200, "", `{"timeout":0}`, "error error sending request for url (" + s.URL + "/release)"},
		{"a wrong header", 200, "", `{"headers":[["a b","c"]]}`, "error invalid HTTP header name"},
		{"a wrong value", 200, "", `{"headers":[["a","\n"]]}`, "error failed to parse header value"},
		{"a wrong proxy", 200, "", `{"proxy":"x"}`, "error relative URL without a base"},
		{"a wrong argument", 200, "", `{"timeout":"x"}`, "error invalid args `timeout` for command `check`: invalid type: string \"x\", expected u64"},
	} {
		s.status, s.release = tc.status, tc.release
		if got := newPage(t, s.config()).invoke("check", tc.args); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}

	s.status, s.release = 200, `{"name":"v0.9.0","url":"https://example.invalid/a","signature":"s"}`
	if got := decode(t, newPage(t, s.config("allowDowngrades", true)).invoke("check", `{}`)); got["version"] != "0.9.0" || got["date"] != nil || got["body"] != nil {
		t.Errorf("a downgrade: %v", got)
	}
	s.release = s.manifest("1.0.0", signature)
	if got := newPage(t, s.config("allowDowngrades", true)).invoke("check", `{}`); got != "null" {
		t.Errorf("the same version with downgrades: %s", got)
	}
	if got := newPage(t, s.config("endpoints", []any{s.URL + "/loop"})).invoke("check", `{}`); got != "error error following redirect for url ("+s.URL+"/loop)" {
		t.Errorf("a loop: %s", got)
	}

	if got := newPage(t, s.config("endpoints", []any{"ftp://example.invalid/"})).invoke("check", `{}`); got != "error builder error for url (ftp://example.invalid/)" {
		t.Errorf("another scheme: %s", got)
	}

	// A later endpoint is asked after one that fails, and its release counts.
	s.release = s.manifest("2.0.0", signature)
	s.requests = nil
	endpoint := s.URL + "/release/{{target}}/{{arch}}/{{bundle_type}}/{{current_version}}?v={{current_version}}&t={{target}}"
	p := newPage(t, s.config("endpoints", []any{"http://127.0.0.1:1/", s.URL + "/missing", endpoint, s.URL + "/never"}))
	if got := decode(t, p.invoke("check", `{}`)); got["version"] != "2.0.0" {
		t.Errorf("three endpoints: %v", got)
	}
	bundle := installerName(bundleType())
	if bundle == "" {
		bundle = "unknown"
	}
	want := fmt.Sprintf("/release/%s/%s/%s/1.0.0?v=1.0.0&t=%[1]s", updaterOS(runtime.GOOS), updaterArch(runtime.GOARCH), bundle)
	if len(s.requests) != 2 || s.requests[1].URL.String() != want {
		t.Errorf("the last request is %v, want %s", s.requests[len(s.requests)-1].URL, want)
	}
}

func TestDownloadRefuses(t *testing.T) {
	s := newServer(t)
	other, _, _, err := minisign.GenerateKeyPair("")
	if err != nil {
		t.Fatal(err)
	}
	mismatch := "error The update was signed for version 2.0.0 but the update endpoint announced version 3.0.0. The endpoint response may have been tampered with to force installing a different release."
	unsigned := "error The update signature does not specify the version it was signed for, which `requireSignedVersion` requires. Re-sign and re-publish this release, or disable `requireSignedVersion`."
	for _, tc := range []struct {
		name, version, signature, payload, want string
		config                                  []any
	}{
		{"other bytes", "2.0.0", signature, "tampered", "error The signature verification failed", nil},
		{"another comment", "2.0.0", strings.Replace(signature, "file:payload", "file:other", 1), "test", "error The signature verification failed", nil},
		{"no signature", "2.0.0", "", "test", "error Invalid encoding in minisign data", nil},
		{"another key", "2.0.0", signature, "test", "error The signature was created with a different key than the one provided", []any{"pubkey", other.TauriString()}},
		{"no key", "2.0.0", signature, "test", "error Invalid encoding in minisign data", []any{"pubkey", ""}},
		{"another version", "3.0.0", signature, "test", mismatch, nil},
		{"no version", "2.0.0", unversionedSignature, "test", unsigned, []any{"pubkey", encode(unversionedPublicKey), "requireSignedVersion", true}},
	} {
		s.release, s.payload = s.manifest(tc.version, tc.signature), tc.payload
		p := newPage(t, s.config(tc.config...))
		rid := decode(t, p.invoke("check", `{}`))["rid"]
		for _, cmd := range []string{"download", "download_and_install"} {
			p.events = nil
			if got := p.invoke(cmd, fmt.Sprintf(`{"rid":%v,"onEvent":"__CHANNEL__:3"}`, rid)); got != tc.want {
				t.Errorf("%s: %s = %s, want %s", tc.name, cmd, got, tc.want)
			}
			if len(p.events) != 3 {
				t.Errorf("%s: %s sends %v", tc.name, cmd, p.events)
			}
		}
	}

	// A signature that is no base64, and one that names no version where none is asked for.
	s.release = strings.Replace(s.manifest("2.0.0", signature), encode(signature), "invalid signature", 1)
	s.payload = "test"
	p := newPage(t, s.config())
	args := fmt.Sprintf(`{"rid":%v,"onEvent":"__CHANNEL__:3"}`, decode(t, p.invoke("check", `{}`))["rid"])
	if got := p.invoke("download", args); got != "error Invalid symbol 32, offset 7." {
		t.Errorf("a signature that is no base64: %s", got)
	}
	s.release = s.manifest("2.0.0", unversionedSignature)
	p = newPage(t, s.config("pubkey", encode(unversionedPublicKey)))
	args = fmt.Sprintf(`{"rid":%v,"onEvent":"__CHANNEL__:3"}`, decode(t, p.invoke("check", `{}`))["rid"])
	if got := p.invoke("download", args); strings.HasPrefix(got, "error") {
		t.Errorf("a signature without a version: %s", got)
	}

	for args, want := range map[string]string{
		`{"rid":7,"onEvent":"__CHANNEL__:3"}`: "error The resource id 7 is invalid.",
		`{"onEvent":"__CHANNEL__:3"}`:         "error invalid args `rid` for command `download`: command download missing required key rid",
		`{"rid":7,"onEvent":"x"}`:             "error invalid channel value `x`, expected a string in the `__CHANNEL__:ID` format",
	} {
		if got := p.invoke("download", args); got != want {
			t.Errorf("download %s = %s, want %s", args, got, want)
		}
	}
	s.release = strings.Replace(s.manifest("2.0.0", signature), "/package", "/missing", 1)
	p = newPage(t, s.config())
	args = fmt.Sprintf(`{"rid":%v,"onEvent":"__CHANNEL__:3"}`, decode(t, p.invoke("check", `{}`))["rid"])
	if got := p.invoke("download", args); got != "error `Download request failed with status: 404 Not Found`" || len(p.events) != 0 {
		t.Errorf("a missing package: %s, events %v", got, p.events)
	}
	if got := p.invoke("restart", `{}`); got != "no command" {
		t.Errorf("another command: %s", got)
	}
}

func TestConfig(t *testing.T) {
	var c Config
	if err := c.UnmarshalJSON([]byte(`{"pubkey":"k","endpoints":["https://a.example/{{target}}"],"require-signed-version":true,"allowDowngrades":true,` +
		`"windows":{"installer-args":["/D"],"installMode":"basicUi"},"other":1}`)); err != nil {
		t.Fatal(err)
	}
	if c.Pubkey != "k" || !c.RequireSignedVersion || !c.AllowDowngrades || c.Endpoints[0].String() != "https://a.example/%7B%7Btarget%7D%7D" ||
		!reflect.DeepEqual(c.Windows, &WindowsConfig{[]string{"/D"}, BasicUi}) {
		t.Errorf("config %+v", c)
	}
	for text, want := range map[string]string{
		`null`: "invalid type: null, expected struct Config",
		`{}`:   "missing field `pubkey`",
		`{"pubkey":"k","endpoints":["http://a.example"]}`:                                             ErrInsecureTransportProtocol.Error(),
		`{"pubkey":"k","endpoints":["http://a.example"],"dangerousInsecureTransportProtocol":"true"}`: `invalid type: string "true", expected a boolean`,
		`{"pubkey":"k","windows":{"installMode":"silent"}}`:                                           "unknown variant `silent`, expected one of `basicUi`, `quiet`, `passive`",
	} {
		if err := new(Config).UnmarshalJSON([]byte(text)); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", text, err, want)
		}
	}
	if _, err := buildApp(t, nil); err == nil || !strings.Contains(err.Error(), "Error deserializing 'plugins.updater' within your Tauri configuration: invalid type: null") {
		t.Errorf("an application without a configuration: %v", err)
	}
	if got := newPage(t, map[string]any{"pubkey": "k"}).invoke("check", `{}`); got != "error Updater does not have any endpoints set." {
		t.Errorf("no endpoints: %s", got)
	}
}

func TestVersion(t *testing.T) {
	order := []string{"0.0.0", "0.9.0", "1.0.0-1", "1.0.0-2", "1.0.0-10", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0",
		"1.0.0+0", "1.0.0+00", "1.0.0+1", "1.0.0+a", "1.0.0+a.0", "1.0.1", "1.2.0", "1.10.0", "18446744073709551615.0.0"}
	for i, a := range order {
		v, err := ParseVersion(a)
		if err != nil || v.String() != a {
			t.Fatalf("%s = %s, %v", a, v, err)
		}
		for j, b := range order {
			w, _ := ParseVersion(b)
			if got := v.Compare(w); got < 0 != (i < j) || got > 0 != (i > j) {
				t.Errorf("%s against %s is %d", a, b, got)
			}
		}
	}
	for text, want := range map[string]string{
		"":                         "empty string, expected a semver version",
		"1":                        "unexpected end of input while parsing major version number",
		"1.":                       "unexpected end of input while parsing minor version number",
		"1.q.r":                    "unexpected character 'q' while parsing minor version number",
		"1.2,3":                    "unexpected character ',' after minor version number",
		"1.2.3'":                   `unexpected character '\'' after patch version number`,
		"01.2.3":                   "invalid leading zero in major version number",
		"1.2.18446744073709551616": "value of patch version number exceeds u64::MAX",
		"1.2.3-":                   "empty identifier segment in pre-release identifier",
		"1.2.3-a..b":               "empty identifier segment in pre-release identifier",
		"1.2.3-a.01":               "invalid leading zero in pre-release identifier",
		"1.2.3+a_b":                "unexpected character '_' after build metadata",
	} {
		if _, err := ParseVersion(text); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", text, err, want)
		}
	}
}

func TestDate(t *testing.T) {
	for text, want := range map[string]string{
		"2025-01-01T00:00:00Z":                "2025-01-01T00:00:00Z",
		"2025-01-01 10:11:12.120z":            "2025-01-01T10:11:12.12Z",
		"2024-02-29T23:59:59.1234567891-0":    "error the 'offset hour' component could not be parsed",
		"2024-02-29T23:59:59.123456789+09:30": "2024-02-29T23:59:59.123456789+09:30",
		"2025-01-01T00:00:00+00:00":           "2025-01-01T00:00:00Z",
		"2016-12-31T23:59:60Z":                "2016-12-31T23:59:59.999999999Z",
		"2016-12-30T23:59:60Z":                "error second was not in range",
		"2025-02-29T00:00:00Z":                "error day was not in range",
		"2025-13-01T00:00:00Z":                "error month was not in range",
		"2025-01-01T24:00:00Z":                "error hour was not in range",
		"2025-01-01T00:00:00+09:60":           "error offset minute was not in range",
		"2025-01-01":                          "error the 'separator' component could not be parsed",
		"2025-01-01T00:00:00.Z":               "error the 'subsecond' component could not be parsed",
		"2025/01/01":                          "error a character literal was not valid",
		"2025-01-01T00:00:00Z ":               "error unexpected trailing characters; the end of input was expected",
	} {
		date, err := parseRFC3339(text)
		got := date.Format(time.RFC3339Nano)
		if err != nil {
			got = "error " + err.Error()
		}
		if got != want {
			t.Errorf("%q = %s, want %s", text, got, want)
		}
	}
}

// TestSignedVersion has the tests of verify_signed_version upstream.
func TestSignedVersion(t *testing.T) {
	const current = "timestamp:1700000000\tfile:app_1.2.3_x64.msi.zip\tversion:1.2.3"
	const legacy = "timestamp:1600000000\tfile:app_1.0.0_x64.msi.zip"
	if v, ok := signedVersion("timestamp:1\tfile:app-version:2.zip"); ok {
		t.Errorf("a file name has the version %s", v)
	}
	mismatch := func(announced string) error { return SignedVersionMismatchError{"1.2.3", announced} }
	for _, tc := range []struct {
		comment, announced string
		required           bool
		want               error
	}{
		{current, "1.2.3", true, nil},
		{current, "1.2.3", false, nil},
		{current, "v1.2.3", true, nil},
		{current, "9.9.9", false, mismatch("9.9.9")},
		{current, "9.9.9", true, mismatch("9.9.9")},
		{current, "1.2.4", true, mismatch("1.2.4")},
		{legacy, "9.9.9", false, nil},
		{legacy, "9.9.9", true, ErrMissingSignedVersion},
		{"version:2024-01-01", "2024-01-01", true, nil},
		{"version:2024-01-01", "2024-01-02", true, SignedVersionMismatchError{"2024-01-01", "2024-01-02"}},
	} {
		if err := verifySignedVersion(tc.comment, tc.announced, tc.required); err != tc.want {
			t.Errorf("%q against %s: %v, want %v", tc.comment, tc.announced, err, tc.want)
		}
	}
}

func TestVerifyBeforeInstall(t *testing.T) {
	u := &Update{Version: "2.0.0", Signature: encode(signature), context: updaterContext{config: Config{Pubkey: encode(publicKey)}}}
	if err := u.Verify([]byte("test")); err != nil {
		t.Fatal(err)
	}
	if err := u.Install([]byte("tampered")); !errors.Is(err, minisignverify.ErrInvalidSignature) {
		t.Errorf("install: %v", err)
	}
	u.Signature = ""
	if err := u.Install([]byte("test")); !errors.Is(err, minisignverify.ErrInvalidEncoding) {
		t.Errorf("install without a signature: %v", err)
	}
	for text, want := range map[string]string{"a": "Invalid input length: 1", "ab": "Invalid padding", "YQ=": "Invalid padding", "YQ\n==": "Invalid symbol 10, offset 2.", "=": "Invalid symbol 61, offset 0."} {
		if _, err := base64ToString(text); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", text, err, want)
		}
	}
	if _, err := base64ToString("/w=="); err != SignatureUtf8Error("/w==") {
		t.Errorf("no UTF-8: %v", err)
	}
}

func TestInvalidCertificates(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	t.Cleanup(s.Close)
	for option, want := range map[string]bool{"": false, "dangerousAcceptInvalidHostnames": false, "dangerousAcceptInvalidCerts": true} {
		p := newPage(t, map[string]any{"pubkey": "", "endpoints": []any{s.URL}, option: true})
		if got := p.invoke("check", `{}`); (got == "null") != want {
			t.Errorf("%q: %s", option, got)
		}
	}
}

func TestRedirectsKeepSecretsAtTheirOrigin(t *testing.T) {
	var asked []string
	note := func(at string, r *http.Request) {
		had := []string{at + r.URL.Path}
		for _, name := range []string{"Authorization", "Cookie", "Cookie2", "Proxy-Authorization", "WWW-Authenticate", "X-Own"} {
			if r.Header.Get(name) != "" {
				had = append(had, name)
			}
		}
		asked = append(asked, strings.Join(had, " "))
	}
	var home *httptest.Server
	away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note("away", r)
		if to := map[string]string{"/1": "/2", "/2": home.URL + "/end"}[r.URL.Path]; to != "" {
			http.Redirect(w, r, to, http.StatusFound)
		}
	}))
	t.Cleanup(away.Close)
	home = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note("home", r)
		if to := map[string]string{"/": "/again", "/again": away.URL + "/1"}[r.URL.Path]; to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		w.WriteHeader(204)
	}))
	t.Cleanup(home.Close)
	p := newPage(t, map[string]any{"pubkey": "", "endpoints": []any{home.URL + "/"}, "dangerousAcceptInvalidCerts": true})
	p.invoke("check", `{"headers":[["Authorization","secret"],["Cookie","a=b"],["Cookie2","c"],["Proxy-Authorization","d"],["WWW-Authenticate","e"],["X-Own","own"]]}`)
	const all = " Authorization Cookie Cookie2 Proxy-Authorization WWW-Authenticate X-Own"
	want := []string{"home/" + all, "home/again" + all, "away/1 X-Own", "away/2 X-Own", "home/end X-Own"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
}

func TestLoginInTheAddress(t *testing.T) {
	var logins []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		logins = append(logins, r.URL.Path+" "+user+" "+password)
		if r.URL.Path == "/" {
			http.Redirect(w, r, "http://"+r.Host+"/again", http.StatusFound)
			return
		}
		w.WriteHeader(204)
	}))
	address := strings.Replace(s.URL, "http://", "http://me:hush%21@", 1)
	config := map[string]any{"pubkey": "", "endpoints": []any{address + "/"}, "dangerousInsecureTransportProtocol": true}
	newPage(t, config).invoke("check", `{}`)
	if want := []string{"/ me hush!", "/again me hush!"}; !slices.Equal(logins, want) {
		t.Errorf("logins %q, want %q", logins, want)
	}
	s.Close()
	if answer := newPage(t, config).invoke("check", `{}`); !strings.Contains(answer, "error sending request") || strings.Contains(answer, "hush") {
		t.Errorf("the page reads %s", answer)
	}
}

func TestExtractPathFromExecutable(t *testing.T) {
	for _, tc := range [][3]string{
		{"darwin", "/Applications/Test App.app/Contents/MacOS/test", "/Applications/Test App.app"},
		{"darwin", "/usr/local/bin/test", "/usr/local/bin"},
		{"windows", `C:\Program Files\My App\app.exe`, `C:\Program Files\My App`},
	} {
		if got, err := extractPathFromExecutable(tc[1], tc[0]); err != nil || got != tc[2] {
			t.Errorf("%s = %s, %v", tc[1], got, err)
		}
	}
	if _, err := extractPathFromExecutable("/", "darwin"); err != ErrFailedToDetermineExtractPath {
		t.Errorf("a root: %v", err)
	}
}

// TestWindowsParameters has the arguments of the tests upstream.
func TestWindowsParameters(t *testing.T) {
	for arg, want := range map[string]string{
		"something": "something", "--flag": "--flag", "--empty=": "--empty=", "--arg=value": "--arg=value",
		"some space": `""some space""`, "--arg value": `""--arg value""`, "--arg=unwrapped space": `--arg=""unwrapped space""`,
		`--arg="wrapped"`: `--arg=""""""wrapped""""""`, `--arg="wrapped space"`: `--arg=""""""wrapped space""""""`,
		`--arg=midword"wrapped space"`: `--arg=""midword""""wrapped space""""""`, "": `""""`,
	} {
		if got := escapeMsiPropertyArg(arg); got != want {
			t.Errorf("msi %q = %s, want %s", arg, got, want)
		}
	}
	for arg, want := range map[string]string{
		"something": "something", "--empty=": "--empty=", "some space": `"some space"`, "--arg=unwrapped space": `"--arg=unwrapped space"`,
		`--arg="wrapped"`: `--arg=\"wrapped\"`, `--arg="wrapped space"`: `"--arg=\"wrapped space\""`, "": `""`, "a/b": `"a/b"`, `C:\a b\`: `"C:\a b\\"`, `C:\a\`: `C:\a\`, `\"`: `\\\"`,
	} {
		if got := escapeNsisCurrentExeArg(arg); got != want {
			t.Errorf("nsis %q = %s, want %s", arg, got, want)
		}
	}
	for _, tc := range []struct {
		windows *WindowsConfig
		restart bool
		msi     string
		want    string
	}{
		{nil, true, "", `/P /UPDATE /R /ARGS --a "b c"`},
		{&WindowsConfig{nil, Quiet}, false, "", "/S /UPDATE"},
		{&WindowsConfig{[]string{"/D=x"}, BasicUi}, true, "", `/UPDATE /ARGS --a "b c" /D=x`},
		{nil, true, `C:\a b.msi`, `/i "C:\a b.msi" /passive /promptrestart AUTOLAUNCHAPP=True LAUNCHAPPARGS="--a ""b c"""`},
		{&WindowsConfig{[]string{"X=1"}, BasicUi}, false, `C:\a.msi`, `/i "C:\a.msi" /qb+ /promptrestart X=1`},
		{&WindowsConfig{nil, Quiet}, false, `C:\a.msi`, `/i "C:\a.msi" /quiet /promptrestart`},
	} {
		c := updaterContext{config: Config{Windows: tc.windows}, currentExeArgs: []string{"app.exe", "--a", "b c"}, restartAfterInstall: tc.restart}
		if tc.windows != nil {
			c.installerArgs = tc.windows.InstallerArgs
		}
		if got := c.windowsParameters(tc.msi); got != tc.want {
			t.Errorf("%s\nwant %s", got, tc.want)
		}
	}
}

func bundle(t *testing.T, path, version string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "version"), []byte(version), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func versionOf(path string) string {
	data, err := os.ReadFile(filepath.Join(path, "version"))
	if err != nil {
		return "none"
	}
	return string(data)
}

func TestReplaceBundle(t *testing.T) {
	dir := t.TempDir()
	target, staged, backup := bundle(t, filepath.Join(dir, "App.app"), "old"), bundle(t, filepath.Join(dir, "staged"), "new"), filepath.Join(dir, "backup")
	if err := replaceBundle(target, staged, backup); err != nil || versionOf(target) != "new" || versionOf(backup) != "old" || exists(staged) {
		t.Errorf("%v, now %s, backup %s", err, versionOf(target), versionOf(backup))
	}
	second := filepath.Join(dir, "second")
	if err := replaceBundle(target, filepath.Join(dir, "missing"), second); !errors.Is(err, os.ErrNotExist) || versionOf(target) != "new" || exists(second) {
		t.Errorf("a move that fails: %v, now %s", err, versionOf(target))
	}
}

func TestKeepBackup(t *testing.T) {
	const name = "App (previous version).app"
	for _, tc := range []struct {
		title                    string
		inPlace, taken, fallback bool
		want                     string
	}{
		{"next to the app", false, false, false, name},
		{"in the fallback", false, true, true, filepath.Join("fallback", name)},
		{"where it is", false, true, false, filepath.Join("backups", "current_app")},
		{"nothing to keep", true, false, true, ""},
	} {
		dir := t.TempDir()
		backup := bundle(t, filepath.Join(dir, "backups", "current_app"), "old")
		if tc.inPlace {
			bundle(t, filepath.Join(dir, "App.app"), "old")
		}
		if tc.taken {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("other"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		fallback := filepath.Join(dir, "missing")
		if tc.fallback {
			fallback = filepath.Join(dir, "fallback")
			if err := os.Mkdir(fallback, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		kept, ok := keepBackupIfNotRestored(filepath.Join(dir, "App.app"), backup, fallback)
		if ok != (tc.want != "") || ok && (kept != filepath.Join(dir, tc.want) || versionOf(kept) != "old") {
			t.Errorf("%s: %s, %v", tc.title, kept, ok)
		}
	}
}

// TestJSONValue has the order that serde_json gives the keys.
func TestJSONValue(t *testing.T) {
	v, err := serdejson.Parse([]byte(`{"b":[{"d":1,"c":1.50}],"a":1,"a":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if text, err := serdejson.Marshal(jsonValue(v)); err != nil || text != `{"a":2,"b":[{"c":1.5,"d":1}]}` {
		t.Errorf("%s, %v", text, err)
	}
}

func TestTimeout(t *testing.T) {
	if d := milliseconds(1<<64 - 1); *d < 1<<62 {
		t.Errorf("a long timeout is %v", *d)
	}
	// Keep the real HTTP transport and timeout, but make sure that the
	// headers arrive before the clock advances. On a busy runner even
	// establishing a loopback connection can take the full 50 ms.
	synctest.Test(t, func(t *testing.T) {
		u := &Update{headers: http.Header{}, timeout: milliseconds(50), noProxy: true}
		if err := decodeURL("http://localhost/update", &u.DownloadURL); err != nil {
			t.Fatal(err)
		}
		u.context.configureClient = func(tr *http.Transport) {
			tr.DialContext = func(context.Context, string, string) (net.Conn, error) {
				client, server := net.Pipe()
				go func() {
					defer server.Close()
					r, err := http.ReadRequest(bufio.NewReader(server))
					if err != nil {
						t.Error(err)
						return
					}
					r.Body.Close()
					// Send only the first byte. The client must give up
					// while reading the body and close the connection.
					if _, err = io.WriteString(server, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nx"); err != nil {
						t.Error(err)
						return
					}
					_, _ = io.Copy(io.Discard, server)
				}()
				return client, nil
			}
		}
		start := time.Now()
		read := 0
		_, err := u.Download(context.Background(), func(n int, _ *uint64) { read += n }, func() { t.Error("finished") })
		if err == nil || err.Error() != "error decoding response body" || read != 1 || time.Since(start) != 50*time.Millisecond {
			t.Errorf("a server that stops: %v after %v, %d bytes", err, time.Since(start), read)
		}
	})
}

// TestBundleTypeChoosesTheEntry has a manifest of gouri build, whose plain entry is the first of its installers.
func TestBundleTypeChoosesTheEntry(t *testing.T) {
	u := Updater{arch: updaterArch(runtime.GOARCH)}
	key := ownTarget()
	all := map[string]ReleaseManifestPlatform{key: {Signature: "plain"}}
	for _, name := range []string{"deb", "rpm", "appimage", "msi", "nsis"} {
		all[key+"-"+name] = ReleaseManifestPlatform{Signature: name}
	}
	t.Setenv("APPIMAGE", "/tmp/another.AppImage") // inherited from another program
	for bundle, want := range map[tauriutils.BundleType]string{
		tauriutils.BundleTypeDeb: "deb", tauriutils.BundleTypeRpm: "rpm", tauriutils.BundleTypeAppImage: "appimage",
		tauriutils.BundleTypeMsi: "msi", tauriutils.BundleTypeNsis: "nsis", "": "plain",
	} {
		setBundleType(t, bundle)
		if got, err := u.getURLs(&RemoteRelease{Platforms: all}, installerName(bundleType())); err != nil || got.Signature != want {
			t.Errorf("%q takes %v, %v", bundle, got, err)
		}
	}
}

func setBundleType(t *testing.T, bundle tauriutils.BundleType) {
	old := bundleType
	bundleType = func() tauriutils.BundleType { return bundle }
	t.Cleanup(func() { bundleType = old })
}
