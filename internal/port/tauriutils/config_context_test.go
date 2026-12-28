package tauriutils

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"
)

func TestGeneratedContextSettings(t *testing.T) {
	c, err := UnmarshalConfigJSON(`{
		"$schema":"schema.json","identifier":"org.example.reader","productName":"Fallback","version":"1.2.0",
		"app":{"windows":[{"title":"Main"}],"security":{
			"assetProtocol":{"enable":true,"scope":["$HOME/books/**"]},
			"capabilities":["reader"],"csp":"default-src localhost"}},
		"build":{"frontendDist":"./web","beforeBuildCommand":"prepare","features":["extra"],
			"removeUnusedCommands":true,"additionalWatchFolders":["../docs"],"runner":"custom"},
		"bundle":{"icon":["res/icon.png"],"license":"MIT","externalBin":["bin/tool"],
			"windows":{"allowDowngrades":false,"webviewInstallMode":{"type":"offlineInstaller","silent":false}}},
		"plugins":{"custom":{"key":"original"}}
	}`)
	if err != nil {
		t.Fatal(err)
	}
	before := MarshalConfigJSON(c)
	source := []byte(`{"noProductName":true,"noVersion":true,"noWindows":true,
		"frontendDist":["../web/index.html","../web/a.js"],"icon":["icon.png"],
		"externalBin":[],"licenseFile":"../LICENSE","csp":{"default-src":["'self'"]}}`)
	check := func() []byte {
		t.Helper()
		got, err := MarshalContextConfig(c, "2.10.4", source, false)
		if err != nil || !json.Valid(got) {
			t.Fatalf("%s, %v", got, err)
		}
		for _, key := range []string{"$schema", "productName", "version", "features", "beforeBuildCommand", "./web", "./docs", "localhost", "bin/tool"} {
			if bytes.Contains(got, []byte(strconv.Quote(key))) {
				t.Errorf("unexpected %s: %s", key, got)
			}
		}
		for _, part := range []string{
			`{"identifier":"org.example.reader","app":{"windows":[]`,
			`"csp":{"default-src":["'self'"]}`,
			`"assetProtocol":{"scope":["$HOME/books/**"],"enable":false}`,
			`"capabilities":["reader"]`,
			`"frontendDist":["../web/index.html","../web/a.js"]`,
			`"runner":"custom"`, `"removeUnusedCommands":false,"additionalWatchFolders":[]`,
			`"icon":["icon.png"]`, `"externalBin":[]`, `"licenseFile":"../LICENSE"`,
			`"license":"MIT"`, `"allowDowngrades":true`, `"webviewInstallMode":{"type":"offlineInstaller","silent":false}`,
			`"plugins":{"custom":{"key":"original"}}`,
		} {
			if !bytes.Contains(got, []byte(part)) {
				t.Errorf("missing %s: %s", part, got)
			}
		}
		return got
	}
	a := check()
	a[0] = '!'
	if b := check(); b[0] != '{' || MarshalConfigJSON(c) != before {
		t.Fatal("snapshot shares storage or changed the running configuration")
	}
	for _, src := range []string{`{`, `{"frontendDist":true}`, `{"csp":true}`, `{"devCsp":true}`} {
		if _, err := MarshalContextConfig(c, "", []byte(src), false); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
}

func TestGeneratedContextReleases(t *testing.T) {
	c, err := UnmarshalConfigJSON(`{"identifier":"org.example.reader","app":{"windows":[{}],"trayIcon":{"iconPath":"icon.png"}},"build":{"runner":"custom"}}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		version, ios string
		minor        int
		left         bool
	}{
		{"2.0.3", "13.0", 0, false}, {"2.1.0", "13.0", 1, false}, {"2.1.1", "13.0", 1, true},
		{"2.3.0", "13.0", 3, true}, {"2.6.0", "13.0", 6, true}, {"2.7.0", "14.0", 7, true},
		{"2.8.0", "14.0", 8, true}, {"2.9.3", "14.0", 9, true}, {"2.10.4", "15.0", 10, true},
		{"2.11.1", "15.0", 11, true}, {"", "15.0", 10, true},
	} {
		got, err := MarshalContextConfig(c, tt.version, nil, false)
		if err != nil || !json.Valid(got) {
			t.Fatalf("%q: %s, %v", tt.version, got, err)
		}
		if !bytes.Contains(got, []byte(`"iOS":{"minimumSystemVersion":"`+tt.ios+`"}`)) {
			t.Errorf("%q: wrong iOS settings: %s", tt.version, got)
		}
		for name, want := range map[string]bool{
			"showMenuOnLeftClick": tt.left, "removeUnusedCommands": tt.minor >= 3,
			"runner": tt.minor >= 6, "additionalWatchFolders": tt.minor >= 7,
			"autoIncrementVersionCode": tt.minor >= 8, "minimumWebview2Version": tt.minor >= 9,
			"staticVCRuntime": tt.minor >= 10, "bundleVCRuntime": tt.minor >= 10,
			"pacman": tt.minor >= 11, "browserAcceleratorKeys": tt.minor >= 11,
			"onNewWindow": tt.minor >= 11, "iconIsTemplate": tt.minor >= 11,
			"showMenuOnRightClick": tt.minor >= 11,
		} {
			if bytes.Contains(got, []byte(strconv.Quote(name)+":")) != want {
				t.Errorf("%q: want %s present=%v", tt.version, name, want)
			}
		}
	}
}

func TestGeneratedContextPluginOrder(t *testing.T) {
	c := DefaultConfig()
	c.Plugins = PluginConfig{"books": map[string]any{"z": 1, "title": "current", "abc": "added"}}
	before := MarshalConfigJSON(c)
	src := []byte(`{"pluginOrder":{"children":{"books":{"keys":["title","gone","title","z"]}}}}`)
	got, err := MarshalContextConfig(c, "2.10.4", src, true)
	if err != nil || !bytes.Contains(got, []byte(`"books":{"title":"current","z":1,"abc":"added"}`)) {
		t.Fatalf("%s (%v)", got, err)
	}
	if MarshalConfigJSON(c) != before {
		t.Fatal("changed live plugin data")
	}
}
