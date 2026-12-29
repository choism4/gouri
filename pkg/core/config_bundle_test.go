package core_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestParseConfigBundleResourcesAndMacOSInfoPlist(t *testing.T) {
	t.Run("array resources and inline infoPlist map", func(t *testing.T) {
		raw := []byte(`{
			"productName": "DemoApp",
			"identifier": "com.example.demo",
			"version": "1.2.3",
			"bundle": {
				"resources": ["assets/model.bin", "templates/*"],
				"macOS": {
					"infoPlist": {
						"NSHumanReadableCopyright": "Copyright 2026 Example",
						"NSCameraUsageDescription": "Camera needed for capture",
						"CFBundleURLTypes": [
							{
								"CFBundleURLName": "com.example.demo",
								"CFBundleURLSchemes": ["demoapp"]
							}
						],
						"CustomInt": 42
					}
				}
			}
		}`)
		cfg, err := core.ParseConfig(raw)
		if err != nil {
			t.Fatalf("ParseConfig() error: %v", err)
		}
		if len(cfg.Bundle.Resources) != 2 {
			t.Fatalf("len(Resources) = %d, want 2", len(cfg.Bundle.Resources))
		}
		if cfg.Bundle.Resources[0].Source != "assets/model.bin" || cfg.Bundle.Resources[0].Dest != "" {
			t.Fatalf("unexpected Resources[0]: %+v", cfg.Bundle.Resources[0])
		}
		if cfg.Bundle.MacOS == nil || cfg.Bundle.MacOS.InfoPlist == nil {
			t.Fatal("expected MacOS.InfoPlist to be populated")
		}
		if cfg.Bundle.MacOS.InfoPlist.Path != "" {
			t.Fatalf("expected empty Path for inline map, got %q", cfg.Bundle.MacOS.InfoPlist.Path)
		}
		if cfg.Bundle.MacOS.InfoPlist.Values["NSHumanReadableCopyright"] != "Copyright 2026 Example" {
			t.Fatalf("unexpected copyright: %#v", cfg.Bundle.MacOS.InfoPlist.Values["NSHumanReadableCopyright"])
		}
		if num, ok := cfg.Bundle.MacOS.InfoPlist.Values["CustomInt"].(json.Number); !ok || num.String() != "42" {
			t.Fatalf("expected json.Number(42), got %#v", cfg.Bundle.MacOS.InfoPlist.Values["CustomInt"])
		}
	})

	t.Run("map resources and path infoPlist", func(t *testing.T) {
		raw := []byte(`{
			"productName": "DemoApp",
			"identifier": "com.example.demo",
			"bundle": {
				"resources": {
					"bin/helper": "tools/helper",
					"assets/a.txt": "data/a.txt"
				},
				"macOS": {
					"infoPlist": "custom/Info.plist"
				}
			}
		}`)
		cfg, err := core.ParseConfig(raw)
		if err != nil {
			t.Fatalf("ParseConfig() error: %v", err)
		}
		if len(cfg.Bundle.Resources) != 2 {
			t.Fatalf("len(Resources) = %d, want 2", len(cfg.Bundle.Resources))
		}
		// Sorted deterministically by source key
		if cfg.Bundle.Resources[0].Source != "assets/a.txt" || cfg.Bundle.Resources[0].Dest != "data/a.txt" {
			t.Fatalf("unexpected Resources[0]: %+v", cfg.Bundle.Resources[0])
		}
		if cfg.Bundle.Resources[1].Source != "bin/helper" || cfg.Bundle.Resources[1].Dest != "tools/helper" {
			t.Fatalf("unexpected Resources[1]: %+v", cfg.Bundle.Resources[1])
		}
		if cfg.Bundle.MacOS == nil || cfg.Bundle.MacOS.InfoPlist == nil || cfg.Bundle.MacOS.InfoPlist.Path != "custom/Info.plist" {
			t.Fatalf("unexpected InfoPlist: %+v", cfg.Bundle.MacOS)
		}

		// Round-trip JSON marshal/unmarshal
		encoded, err := json.Marshal(cfg)
		if err != nil {
			t.Fatalf("json.Marshal() error: %v", err)
		}
		rt, err := core.ParseConfig(encoded)
		if err != nil {
			t.Fatalf("round-trip ParseConfig() error: %v", err)
		}
		if len(rt.Bundle.Resources) != 2 || rt.Bundle.MacOS.InfoPlist.Path != "custom/Info.plist" {
			t.Fatalf("round-trip mismatch: %+v", rt.Bundle)
		}
	})

	t.Run("invalid types rejected", func(t *testing.T) {
		if _, err := core.ParseConfig([]byte(`{"productName":"A","identifier":"a.b","bundle":{"resources":123}}`)); err == nil {
			t.Fatal("expected error for numeric bundle.resources")
		}
		if _, err := core.ParseConfig([]byte(`{"productName":"A","identifier":"a.b","bundle":{"macOS":{"infoPlist":123}}}`)); err == nil {
			t.Fatal("expected error for numeric bundle.macOS.infoPlist")
		}
	})

	t.Run("macOS frameworks signing and plugins updater config", func(t *testing.T) {
		raw := []byte(`{
			"productName": "ReleaseApp",
			"identifier": "com.example.release",
			"version": "2.0.0",
			"bundle": {
				"macOS": {
					"frameworks": ["frameworks/libcore.dylib", "frameworks/Engine.framework"],
					"signingIdentity": "Developer ID Application: Example Inc (TEAM123)",
					"entitlements": "Entitlements.plist",
					"hardenedRuntime": true
				}
			},
			"plugins": {
				"updater": {
					"pubkey": "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk=",
					"endpoints": ["https://releases.example.com/latest.json"]
				}
			}
		}`)
		cfg, err := core.ParseConfig(raw)
		if err != nil {
			t.Fatalf("ParseConfig() error: %v", err)
		}
		if cfg.Bundle.MacOS == nil {
			t.Fatal("expected Bundle.MacOS to be set")
		}
		if len(cfg.Bundle.MacOS.Frameworks) != 2 || cfg.Bundle.MacOS.Frameworks[0] != "frameworks/libcore.dylib" {
			t.Fatalf("unexpected MacOS.Frameworks: %v", cfg.Bundle.MacOS.Frameworks)
		}
		if cfg.Bundle.MacOS.SigningIdentity != "Developer ID Application: Example Inc (TEAM123)" || cfg.Bundle.MacOS.Entitlements != "Entitlements.plist" || !cfg.Bundle.MacOS.HardenedRuntime {
			t.Fatalf("unexpected MacOS signing config: %+v", cfg.Bundle.MacOS)
		}
		if cfg.Plugins == nil || cfg.Plugins.Updater == nil {
			t.Fatal("expected Plugins.Updater to be populated")
		}
		if cfg.Plugins.Updater.PubKey == "" || len(cfg.Plugins.Updater.Endpoints) != 1 {
			t.Fatalf("unexpected Plugins.Updater: %+v", cfg.Plugins.Updater)
		}
	})
}

func TestBundleTargetsParseAndResolve(t *testing.T) {
	base := `{"productName":"P","version":"1.0.0","identifier":"com.example.p","bundle":{"targets":`
	for raw, want := range map[string]map[string]string{
		`"all"`:                {"linux": "deb,rpm,appimage,pacman", "windows": "nsis,msi", "darwin": "app,dmg"},
		`"deb"`:                {"linux": "deb", "windows": "", "darwin": ""},
		`["NSIS","msi","deb"]`: {"linux": "deb", "windows": "nsis,msi"},
		`["appimage","all"]`:   {"linux": "deb,rpm,appimage,pacman"},
	} {
		cfg, err := core.ParseConfig([]byte(base + raw + `}}`))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		for goos, w := range want {
			if got := strings.Join(cfg.Bundle.Targets.Resolve(goos), ","); got != w {
				t.Errorf("%s on %s = %q, want %q", raw, goos, got, w)
			}
		}
	}
	for _, bad := range []string{`"updater"`, `["deb","pkg"]`, `42`} {
		if _, err := core.ParseConfig([]byte(base + bad + `}}`)); err == nil {
			t.Errorf("bundle.targets %s accepted", bad)
		}
	}
}
