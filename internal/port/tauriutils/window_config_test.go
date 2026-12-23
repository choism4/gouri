// Tests written for the Go translation; upstream has none for these rules.

package tauriutils

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestWindowConfigDefaults(t *testing.T) {
	var c WindowConfig
	if err := json.Unmarshal([]byte(`{}`), &c); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, DefaultWindowConfig()) || c.Label != "main" || c.Title != "Tauri App" || c.Width != 800 || c.Height != 600 {
		t.Fatalf("got %+v", c)
	}
}

// Every field is set by its name and by its alias, but not by both.
func TestWindowConfigNames(t *testing.T) {
	values := map[string]string{
		"string": `"x"`, "bool": "", "float64": "7",
		"minWidth": "7", "minHeight": "7", "maxWidth": "7", "maxHeight": "7", "x": "7", "y": "7",
		"preventOverflow": `{"width":1,"height":2}`, "theme": `"DARK"`, "titleBarStyle": `"overlay"`,
		"trafficLightPosition": `{"x":1,"y":2.5}`, "windowEffects": `{"effects":["mica","hudWindow"],"state":"active","radius":2,"color":"#fff"}`,
		"proxyUrl": `"http://localhost:1"`, "devtools": "true", "backgroundColor": `[1,2,3]`,
		"backgroundThrottling": `"suspend"`, "dataStoreIdentifier": `[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]`,
		"scrollBarStyle": `"fluentOverlay"`,
	}
	names := strings.Fields(`label create url userAgent=user-agent dragDropEnabled=drag-drop-enabled center x y width height
		minWidth=min-width minHeight=min-height maxWidth=max-width maxHeight=max-height preventOverflow=prevent-overflow
		resizable maximizable minimizable closable title fullscreen focus focusable transparent maximized visible decorations
		alwaysOnBottom=always-on-bottom alwaysOnTop=always-on-top visibleOnAllWorkspaces=visible-on-all-workspaces
		contentProtected=content-protected skipTaskbar=skip-taskbar windowClassname noRedirectionBitmap=no-redirection-bitmap
		theme titleBarStyle=title-bar-style trafficLightPosition=traffic-light-position hiddenTitle=hidden-title
		acceptFirstMouse=accept-first-mouse tabbingIdentifier=tabbing-identifier additionalBrowserArgs=additional-browser-args
		shadow windowEffects=window-effects incognito parent proxyUrl=proxy-url zoomHotkeysEnabled=zoom-hotkeys-enabled
		browserExtensionsEnabled=browser-extensions-enabled useHttpsScheme=use-https-scheme devtools
		backgroundColor=background-color backgroundThrottling=background-throttling javascriptDisabled=javascript-disabled
		allowLinkPreview=allow-link-preview disableInputAccessoryView=disable-input-accessory-view
		disableInputAccessoryView=disable_input_accessory_view dataDirectory=data-directory
		dataStoreIdentifier=data-store-identifier scrollBarStyle=scroll-bar-style
		limitNavigationsToAppBoundDomains=limit-navigations-to-app-bound-domains activityName=activity-name
		createdByActivityName=created-by-activity-name requestedBySceneIdentifier=requested-by-scene-identifier
		generalAutofillEnabled=general-autofill-enabled`)
	defaults := reflect.ValueOf(DefaultWindowConfig())
	touched := map[int]bool{}
	for _, entry := range names {
		name, alias, _ := strings.Cut(entry, "=")
		at := -1
		for i := range defaults.NumField() {
			if strings.EqualFold(defaults.Type().Field(i).Name, name) {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("no Go field for %s", name)
		}
		touched[at] = true
		value := values[name]
		if value == "" {
			kind := defaults.Field(at).Type()
			if kind.Kind() == reflect.Pointer {
				kind = kind.Elem()
			}
			if value = values[kind.String()]; kind.Kind() == reflect.Bool {
				value = "true"
				if defaults.Field(at).Bool() {
					value = "false"
				}
			}
		}
		spelled := []string{name}
		if alias != "" {
			spelled = append(spelled, alias)
		}
		for _, key := range spelled {
			var c WindowConfig
			if err := json.Unmarshal([]byte(`{"`+key+`":`+value+`}`), &c); err != nil {
				t.Errorf("%s: %v", key, err)
				continue
			}
			for i := range defaults.NumField() {
				if same := reflect.DeepEqual(reflect.ValueOf(c).Field(i).Interface(), defaults.Field(i).Interface()); same == (i == at) {
					t.Errorf("%s=%s: field %s changed = %v", key, value, defaults.Type().Field(i).Name, !same)
				}
			}
		}
		if alias != "" {
			var c WindowConfig
			err := json.Unmarshal([]byte(`{"`+name+`":`+value+`,"`+alias+`":`+value+`}`), &c)
			if err == nil || !strings.Contains(err.Error(), "duplicate field `"+name+"`") {
				t.Errorf("%s and %s together: %v", name, alias, err)
			}
		}
	}
	if len(touched) != defaults.NumField() {
		t.Errorf("%d of %d fields have a name", len(touched), defaults.NumField())
	}
}

func TestWindowConfigRefuses(t *testing.T) {
	for payload, want := range map[string]string{
		`{"imaginary":true}`:                            "unknown field `imaginary`",
		`{"ContentProtected":true}`:                     "unknown field",
		`{"content_protected":true}`:                    "unknown field",
		`{"window-classname":"x"}`:                      "unknown field",
		`{"center":true,"center":true}`:                 "duplicate field",
		`{"contentProtected":null}`:                     "null",
		`{"contentProtected":"true"}`:                   "contentProtected",
		`{"contentProtected":1}`:                        "contentProtected",
		`{"width":null}`:                                "null",
		`{"width":"800"}`:                               "width",
		`{"title":null}`:                                "null",
		`{"theme":1}`:                                   "theme",
		`{"titleBarStyle":null}`:                        "null",
		`{"backgroundThrottling":"never"}`:              "unknown variant `never`",
		`{"scrollBarStyle":"thin"}`:                     "unknown variant",
		`{"backgroundColor":"red"}`:                     "hex color",
		`{"backgroundColor":"#ffff"}`:                   "hex color length",
		`{"backgroundColor":[1,2]}`:                     "InnerColor",
		`{"backgroundColor":[1,2,256]}`:                 "InnerColor",
		`{"backgroundColor":[1,2,null]}`:                "InnerColor",
		`{"backgroundColor":{"red":1,"green":2}}`:       "InnerColor",
		`{"trafficLightPosition":{"x":1}}`:              "missing field `y`",
		`{"trafficLightPosition":{"x":1,"y":2,"z":3}}`:  "unknown field `z`",
		`{"preventOverflow":{"width":1}}`:               "PreventOverflowConfig",
		`{"preventOverflow":{"width":-1,"height":1}}`:   "PreventOverflowConfig",
		`{"windowEffects":{}}`:                          "missing field `effects`",
		`{"windowEffects":{"effects":["glass"]}}`:       "unknown variant `glass`",
		`{"windowEffects":{"effects":[],"state":"on"}}`: "unknown variant `on`",
		`{"dataStoreIdentifier":[1]}`:                   "length",
		`{"proxyUrl":"localhost"}`:                      "relative URL",
		`[]`:                                            "sequence",
		`"main"`:                                        "string",
	} {
		c := WindowConfig{Label: "kept"}
		if err := json.Unmarshal([]byte(payload), &c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", payload, err, want)
		}
		if c.Label != "kept" {
			t.Errorf("%s changed the config", payload)
		}
	}
}

func TestWindowConfigValues(t *testing.T) {
	for payload, check := range map[string]func(WindowConfig) bool{
		`{"theme":"purple"}`:                                     func(c WindowConfig) bool { return *c.Theme == "light" },
		`{"theme":null,"parent":null,"maxWidth":null}`:           func(c WindowConfig) bool { return c.Theme == nil && c.Parent == nil && c.MaxWidth == nil },
		`{"titleBarStyle":"TRANSPARENT"}`:                        func(c WindowConfig) bool { return c.TitleBarStyle == "Transparent" },
		`{"titleBarStyle":"other"}`:                              func(c WindowConfig) bool { return c.TitleBarStyle == "Visible" },
		`{"backgroundColor":" #a1F "}`:                           func(c WindowConfig) bool { return c.BackgroundColor.Hex() == "#aa11ffff" },
		`{"backgroundColor":"11223344"}`:                         func(c WindowConfig) bool { return *c.BackgroundColor == Color{0x11, 0x22, 0x33, 0x44} },
		`{"backgroundColor":[1,2,3,4]}`:                          func(c WindowConfig) bool { return *c.BackgroundColor == Color{1, 2, 3, 4} },
		`{"backgroundColor":{"red":1,"green":2,"blue":3,"a":0}}`: func(c WindowConfig) bool { return *c.BackgroundColor == Color{1, 2, 3, 255} },
		`{"preventOverflow":false}`:                              func(c WindowConfig) bool { return !c.PreventOverflow.Enable },
		`{"preventOverflow":{"width":3,"height":4}}`:             func(c WindowConfig) bool { return *c.PreventOverflow == PreventOverflow{true, 3, 4} },
	} {
		var c WindowConfig
		if err := json.Unmarshal([]byte(payload), &c); err != nil || !check(c) {
			t.Errorf("%s: %v, %+v", payload, err, c)
		}
	}
	var c WindowConfig
	var own bool
	if err := c.Decode([]byte(`{"own":true}`), map[string]any{"own": &own}); err != nil || !own {
		t.Errorf("extra field: %v, %v", own, err)
	}
	if err := c.Decode([]byte(`{"own":null}`), map[string]any{"own": &own}); err == nil {
		t.Error("extra field takes null")
	}
}
