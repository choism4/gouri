package tauricmd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestCurrentConfigRequiresCallingWindow(t *testing.T) {
	if cfg, err := CurrentConfig(t.Context()); cfg.Identifier != "" || err == nil {
		t.Fatalf("standalone command got %+v, %v", cfg, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if cfg, err := CurrentConfig(ctx); cfg.Identifier != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled command got %+v, %v", cfg, err)
	}
}

func TestConfigCommandInput(t *testing.T) {
	const input = `{"identifier":"org.example.reader","product-name":"Reader","version":"1.2.3",
		"app":{"windows":[{"title":"Open","width":512.5}],"security":{"assetProtocol":{"enable":true,"scope":["$HOME/*.pdf"]}}},
		"build":{"features":["test"],"frontendDist":"../web","runner":"cargo"},
		"bundle":{"windows":{"nsis":{}},"fileAssociations":[{"ext":["pdf"]}]},
		"plugins":{"reader":{"tab":true}}}`
	for _, v := range []string{"2.0.2", "2.10.4", "2.11.1"} {
		for _, precise := range []bool{false, true} {
			req := NewRequest(t.Context(), "config", []byte(`{"input":[`+input+`]}`))
			args := req.WithArbitraryPrecision(precise, "1.0.157").Args("config")
			var dst []Config
			if err := args.Decode("input", v, &dst); err != nil || len(dst) != 1 {
				t.Fatalf("%s precise=%v: %v", v, precise, err)
			}
			c := dst[0]
			if c.Identifier != "org.example.reader" || c.ProductName == nil || *c.ProductName != "Reader" || len(c.App.Windows) != 1 || c.App.Windows[0].Width != 512.5 || !c.App.Security.AssetProtocol.Enable {
				t.Fatalf("%s: decoded %+v", v, c)
			}
			c.App.Windows[0].Title = "Changed"
			data, err := ipc.MarshalTauriJSON(c)
			if err != nil || !json.Valid(data) {
				t.Fatalf("%s: %v, %s", v, err, data)
			}
			got := string(data)
			for _, part := range []string{`"title":"Changed"`, `"runner":"cargo"`, `"features":["test"]`, `"frontendDist":"../web"`, `"enable":true`, `"minimumWebview2Version":null`} {
				if !strings.Contains(got, part) {
					t.Errorf("%s: missing %s in %s", v, part, data)
				}
			}
			for key, want := range map[string]bool{"fipsCompliant": false, "rank": v != "2.0.2", "uninstallerIcon": v != "2.0.2", "installerTarget": v == "2.11.1", "onNewWindow": v == "2.11.1"} {
				if strings.Contains(got, `"`+key+`":`) != want {
					t.Errorf("%s: want %s present=%v", v, key, want)
				}
			}
		}
	}
}

func TestConfigArgumentDefaultRecord(t *testing.T) {
	for _, v := range []string{"2.0.2", "2.1.1", "2.4.0", "2.5.0", "2.10.4", "2.11.1"} {
		def := DefaultConfig(v)
		def.Identifier = "reader"
		out, err := def.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		args := scalarArgs(string(out))
		var got Config
		if err := args.Decode("input", v, &got); err != nil {
			t.Fatalf("%s: cannot read defaults: %v", v, err)
		}
		if got.Identifier != def.Identifier || got.Bundle.Ios.MinimumSystemVersion != def.Bundle.Ios.MinimumSystemVersion || got.Bundle.Windows.WebviewInstallMode != def.Bundle.Windows.WebviewInstallMode {
			t.Errorf("%s: inconsistent defaults: %s", v, out)
		}
		if v == "2.0.2" {
			continue
		}
		req := scalarArgs(`{"identifier":"reader","app":{"security":{"headers":{}}}}`)
		if err := req.Decode("input", v, &got); err != nil {
			t.Fatal(err)
		}
		data, err := got.MarshalJSON()
		want := v != "2.1.1" && v != "2.4.0"
		if err != nil || strings.Contains(string(data), `"Service-Worker-Allowed"`) != want {
			t.Errorf("%s: bad header list: %s (%v)", v, data, err)
		}
	}
}

func TestConfigArgumentVersionIsData(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, file := range []string{"1.2.3", "package.json"} {
		if err := os.WriteFile(file, []byte(`{"version":"4.5.6"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var c Config
	if err := json.Unmarshal([]byte(`{"identifier":"reader","version":"1.2.3"}`), &c); err != nil || c.Version == nil || *c.Version != "1.2.3" {
		t.Fatalf("literal version: %v / %v", c.Version, err)
	}
	if err := json.Unmarshal([]byte(`{"identifier":"other","version":"package.json"}`), &c); err == nil || !strings.Contains(err.Error(), "must be a semver string") || c.Identifier != "reader" {
		t.Fatalf("version path: %s / %v", c.Identifier, err)
	}
}

func TestConfigArgumentErrors(t *testing.T) {
	for _, tc := range []struct{ version, input, want string }{
		{"2.0.2", `{"identifier":"app","version":"x"}`, "`package > version`"},
		{"2.10.4", `{"identifier":"app","version":"x"}`, "`tauri.conf.json > version`"},
		{"2.0.2", `{"build":{"runner":{"cmd":"cargo"}}}`, "expected a string"},
		{"2.10.4", `{"build":{"runner":false},"identifier":2}`, "untagged enum RunnerConfig"},
		{"2.10.4", `{"app":{"security":{"csp":false}},"bad":true}`, "untagged enum Csp"},
		{"2.10.4", `{"bundle":{"targets":"pacman"}}`, "invalid bundle type pacman"},
		{"2.10.4", `{"bundle":{"windows":{"nsis":{"installerTarget":"x86-unicode"}}}}`, "unknown field `installerTarget`"},
		{"2.11.1", `{"bundle":{"windows":{"nsis":{"installerTarget":"other"}}}}`, "unknown variant `other`"},
		{"2.11.1", `{"app":{"windows":[{"title":3}]}}`, "expected a string"},
		{"2.11.1", `{"app":{"security":{"pattern":["brownfield"]}}}`, "invalid length 1, expected adjacently tagged enum PatternKind"},
		{"2.11.1", `[null,null,null,null]`, "invalid length 4, expected struct Config with 9 elements"},
		{"2.11.1", `{"identifier":"r","product-name":"a","productName":"b"}`, "duplicate field `productName`"},
	} {
		a := scalarArgs(tc.input)
		var c Config
		if err := a.Decode("input", tc.version, &c); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: %v, want %s", tc.version, tc.input, err, tc.want)
		}
	}
}

func TestConfigArgumentLockedVisitors(t *testing.T) {
	for _, tc := range []struct{ hint, message string }{
		{"2.9.2|UuidBefore120", "expected a UUID string"},
		{"2.9.2", "expected a formatted UUID string"},
		{"2.9.2|UuidBefore120", "expected a UUID string"},
	} {
		req := scalarArgs(`{"identifier":"reader","bundle":{"windows":{"wix":{"upgradeCode":4}}}}`)
		var c Config
		if err := req.Decode("input", tc.hint, &c); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: %v, want %s", tc.hint, err, tc.message)
		}
	}
	for _, v := range []string{"2.6.1", "2.7.0", "2.9.2", "2.10.0"} {
		for key, allowed := range map[string]bool{"additionalWatchFolders": v != "2.6.1", "additional-watch-directories": v != "2.6.1", "additional-watch-folders": v == "2.10.0"} {
			req := scalarArgs(`{"identifier":"reader","build":{"` + key + `":["web"]}}`)
			var c Config
			err := req.Decode("input", v, &c)
			if (err == nil) != allowed || allowed && (len(c.Build.AdditionalWatchFolders) != 1 || c.Build.AdditionalWatchFolders[0] != "web") {
				t.Errorf("%s %s: folders %v, error %v, allowed=%v", v, key, c.Build.AdditionalWatchFolders, err, allowed)
			}
		}
	}
}

func TestConfigCommandsAcrossReleases(t *testing.T) {
	for _, version := range []string{"2.0.2", "2.8.1", "2.10.4", "2.11.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			req := scalarArgs(`{"identifier":"test","app":{"windows":[{}]}}`)
			for range 18 {
				var cfg Config
				if err := req.Decode("input", version, &cfg); err != nil {
					t.Fatal(err)
				}
				if cfg.App.Windows[0].Title != "Tauri App" {
					t.Fatal("previous result retained")
				}
				cfg.App.Windows[0].Title = "changed"
				data, err := cfg.MarshalJSON()
				if err != nil || strings.Contains(string(data), `"onNewWindow":`) != (version == "2.11.0") {
					t.Fatalf("%s: wrong version on return: %s / %v", version, data, err)
				}
			}
		})
	}
}

func BenchmarkConfigArgument(b *testing.B) {
	a := scalarArgs(`{"identifier":"org.example.reader","app":{"windows":[{"width":640,"label":"reader"}]},"build":{"frontendDist":"../dist"}}`)
	b.ReportAllocs()
	for b.Loop() {
		var cfg Config
		if err := a.Decode("input", "2.10.4", &cfg); err != nil {
			b.Fatal(err)
		}
	}
}

func TestConfigSections(t *testing.T) {
	for _, v := range []string{"2.0.2", "2.8.2", "2.10.4", "2.11.1"} {
		c := DefaultConfig(v)
		c.Identifier = "reader"
		parts := []struct {
			key  string
			part json.Marshaler
			dst  json.Marshaler
		}{
			{"app", c.AppConfig(), new(AppConfig)},
			{"build", c.BuildConfig(), new(BuildConfig)},
			{"bundle", c.BundleConfig(), new(BundleConfig)},
			{"security", c.SecurityConfig(), new(SecurityConfig)},
			{"plugins", c.PluginConfig(), new(PluginConfig)},
		}
		full, err := c.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal(full, &values); err != nil {
			t.Fatal(err)
		}
		var app map[string]json.RawMessage
		if err := json.Unmarshal(values["app"], &app); err != nil {
			t.Fatal(err)
		}
		values["security"] = app["security"]
		for _, part := range parts {
			input, err := part.part.MarshalJSON()
			if err != nil || string(input) != string(values[part.key]) {
				t.Fatalf("%s/%s: extracted section %s, expected %s (%v)", v, part.key, input, values[part.key], err)
			}
			req := scalarArgs(string(input))
			if err := req.Decode("input", v, part.dst); err != nil {
				t.Fatalf("%s/%s: %v", v, part.key, err)
			}
			out, err := part.dst.MarshalJSON()
			if err != nil || string(out) != string(input) {
				t.Fatalf("%s/%s: %s != %s (%v)", v, part.key, out, input, err)
			}
		}
	}
}

func TestConfigSectionErrors(t *testing.T) {
	var b BundleConfig
	req := scalarArgs(`{"windows":{"wix":{"upgradeCode":2}}}`)
	for version, want := range map[string]string{"2.9.2": "expected a formatted UUID string", "2.9.2|UuidBefore120": "expected a UUID string"} {
		if err := req.Decode("input", version, &b); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", version, err, want)
		}
	}
	cfg := DefaultConfig("2.8.1").BuildConfig()
	cfg.Features = &[]string{"keep"}
	if err := json.Unmarshal([]byte(`{"features":false}`), &cfg); err == nil {
		t.Fatal("bad features accepted")
	}
	if cfg.Features == nil || (*cfg.Features)[0] != "keep" || cfg.schema.Minor != 8 {
		t.Fatal("failed decode changed the earlier result")
	}
}

func TestConfigPluginOrder(t *testing.T) {
	const input = `{"z":{"last":[{"x":3,"a":1}],"first":true},"a":1}`
	for _, tc := range []struct {
		preserve bool
		want     string
	}{
		{false, `{"a":1,"z":{"first":true,"last":[{"a":1,"x":3}]}}`},
		{true, `{"a":1,"z":{"last":[{"x":3,"a":1}],"first":true}}`},
	} {
		section := scalarArgs(input).WithPreserveOrder(tc.preserve)
		var p PluginConfig
		if err := section.Decode("input", "2.10.4", &p); err != nil {
			t.Fatal(err)
		}
		whole := scalarArgs(`{"identifier":"reader","plugins":` + input + "}").WithPreserveOrder(tc.preserve)
		var cfg Config
		if err := whole.Decode("input", "2.10.4", &cfg); err != nil {
			t.Fatal(err)
		}
		for _, src := range []PluginConfig{p, cfg.PluginConfig()} {
			out, err := src.MarshalJSON()
			if err != nil || string(out) != tc.want {
				t.Fatalf("preserve=%v: %s, want %s (%v)", tc.preserve, out, tc.want, err)
			}
			if _, ok := src["z"].(json.RawMessage); !ok {
				t.Fatalf("expected plugin data, got %T", src["z"])
			}
		}
		raw, err := cfg.MarshalJSON()
		if err != nil || !strings.Contains(string(raw), `"plugins":`+tc.want) {
			t.Fatalf("preserve=%v: %s (%v)", tc.preserve, raw, err)
		}
	}
}
