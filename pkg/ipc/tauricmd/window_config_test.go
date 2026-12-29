package tauricmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestWindowConfigCommandVersions(t *testing.T) {
	for _, tc := range []struct {
		version         string
		present, absent []string
	}{
		{"2.0.2", []string{"visibleOnAllWorkspaces"}, []string{"focusable", "useHttpsScheme", "allowLinkPreview", "generalAutofillEnabled", "onNewWindow"}},
		{"2.4.0", []string{"useHttpsScheme", "javascriptDisabled", "allowLinkPreview"}, []string{"focusable", "scrollBarStyle", "onNewWindow"}},
		{"2.9.2", []string{"focusable", "scrollBarStyle", "generalAutofillEnabled"}, []string{"noRedirectionBitmap", "browserAcceleratorKeys", "onNewWindow"}},
		{"2.10.3", []string{"noRedirectionBitmap", "limitNavigationsToAppBoundDomains"}, []string{"profileIdentifier", "browserAcceleratorKeys", "onNewWindow"}},
		{"2.11.1", []string{"noRedirectionBitmap", "browserAcceleratorKeys", "onNewWindow"}, []string{"profileIdentifier"}},
	} {
		args := scalarArgs(`[{"title":"Inbox","windowEffects":{"effects":["mica"]},"url":"https://EXAMPLE.ORG:443","min-height":20}]`)
		var got []WindowConfig
		if err := args.Decode("input", tc.version, &got); err != nil || len(got) != 1 {
			t.Fatalf("%s: %v", tc.version, err)
		}
		c := got[0]
		if c.Title != "Inbox" || c.Label != "main" || c.Width != 800 || c.Height != 600 || c.MinHeight == nil || *c.MinHeight != 20 {
			t.Fatalf("%s: %+v", tc.version, c)
		}
		c.Title = "Changed"
		data, err := ipc.MarshalTauriJSON(c)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range tc.present {
			if _, ok := fields[key]; !ok {
				t.Errorf("%s missing %s", tc.version, key)
			}
		}
		for _, key := range tc.absent {
			if _, ok := fields[key]; ok {
				t.Errorf("%s unexpected %s", tc.version, key)
			}
		}
		if string(fields["title"]) != `"Changed"` || string(fields["url"]) != `"https://example.org/"` {
			t.Errorf("%s: %s", tc.version, data)
		}
		interactive := strings.Contains(string(fields["windowEffects"]), `"interactive":false`)
		if interactive != (tc.version == "2.10.3" || tc.version == "2.11.1") {
			t.Errorf("%s: %s", tc.version, fields["windowEffects"])
		}
		if tc.version == "2.11.1" && (string(fields["browserAcceleratorKeys"]) != "true" || string(fields["onNewWindow"]) != `{"action":"deny"}`) {
			t.Errorf("new defaults: %s", data)
		}
	}
}

func TestWindowConfigCommandErrors(t *testing.T) {
	for _, tc := range []struct{ version, input, want string }{
		{"2.0.2", `{"backgroundColor":"fff"}`, "unknown field `backgroundColor`"},
		{"2.9.0", `{"windowEffects":{"effects":[],"interactive":true}}`, "unknown field `interactive`"},
		{"2.10.3", `{"browserAcceleratorKeys":false}`, "unknown field `browserAcceleratorKeys`"},
		{"2.11.1", `{"title":1}`, "expected a string"},
		{"2.11.1", `{"min-height":1,"minHeight":2}`, "duplicate field `minHeight`"},
	} {
		args := scalarArgs(tc.input)
		var got WindowConfig
		err := args.Decode("input", tc.version, &got)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: got %v, want %s", tc.version, tc.input, err, tc.want)
		}
	}
}

func TestWindowConfigBufferedColors(t *testing.T) {
	req := NewRequest(t.Context(), "options", []byte(`{"input":{"backgroundColor":[1,2,3],"windowEffects":{"effects":["mica"],"color":[255,1,2,4]}}}`))
	for _, precise := range []bool{false, true} {
		args := req.WithArbitraryPrecision(precise, "1.0.157").Args("options")
		var out WindowConfig
		if err := args.Decode("input", "2.10.3", &out); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(out)
		if err != nil || !strings.Contains(string(raw), `"backgroundColor":[1,2,3,255]`) || !strings.Contains(string(raw), `"color":[255,1,2,4]`) {
			t.Errorf("precise=%v: %s %v", precise, raw, err)
		}
	}
}
