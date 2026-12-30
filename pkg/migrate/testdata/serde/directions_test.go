package main

import (
	"encoding/json"
	"reflect"
	"runtime"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	encode := func(in any, want string) {
		t.Helper()
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var got, expected any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(want), &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, expected) {
			t.Errorf("got %s, want %s", raw, want)
		}
	}
	decode := func(target any, raw string) {
		t.Helper()
		if err := json.Unmarshal([]byte(raw), target); err != nil {
			t.Fatal(err)
		}
	}

	var settings Settings
	decode(&settings, `{"label":"one","initial_value":"first","state":true,"local":"ignored"}`)
	if settings.State || settings.InitialValue == nil || *settings.InitialValue != "first" || settings.Local != "" {
		t.Errorf("wrong input fields: %+v", settings)
	}
	settings.State = true
	encode(settings, `{"label":"one","state":true}`)
	decode(&settings, `{"initial_value":null}`)
	if settings.InitialValue != nil || !settings.State || settings.Label != "one" {
		t.Errorf("wrong update %+v", settings)
	}

	var window Window
	decode(&window, `{"system":"local","old":"primary","mobile":"ignored","extra":1}`)
	f := window.Details
	if len(window.Rest) != 2 || window.Rest["mobile"] != "ignored" || f.Name != "primary" || f.Mobile != "" {
		t.Errorf("wrong active fields: %+v", window)
	}
	wantSystem := "unix"
	switch runtime.GOOS {
	case "darwin":
		wantSystem = "apple"
	case "windows":
		wantSystem = "windows"
	}
	for os, v := range map[string]string{"apple": f.Apple, "windows": f.Win, "unix": f.Unix} {
		if (os == wantSystem) != (v == "local") {
			t.Errorf("%s: %q", os, v)
		}
	}
	encode(window, `{"system":"local","name":"primary","mobile":"ignored","extra":1}`)
	f.Apple, f.Win, f.Unix, f.Mobile = "apple", "windows", "unix", "phone"
	encode(f, `{"system":"`+wantSystem+`","name":"primary"}`)

	var action Action
	decode(&action, `{"name":"next","custom":true,"value":{"n":42}}`)
	if len(action.Unknown) != 2 || action.Unknown["custom"] != true {
		t.Errorf("unknown fields = %v", action.Unknown)
	}
	encode(action, `{"name":"next"}`)

	var page Page
	decode(&page, `{"id":"a","fontSize":18,"title":"Ready","count":2,"items":[1,2],"labels":[]}`)
	if page.Options.FontSize != 18 || len(page.Extra) != 2 || page.Extra["count"] != int64(2) {
		t.Errorf("flattened fields = %+v", page)
	}
	encode(page, `{"id":"a","labels":[],"fontSize":18,"title":"Ready","count":2,"items":[1,2]}`)
	encode(Page{}, `{"id":"","labels":[],"fontSize":0}`)
	decode(&page, `{"id":"b","fontSize":20,"labels":[],"large":9007199254740993}`)
	if len(page.Extra) != 1 || page.Extra["large"] != int64(9007199254740993) {
		t.Errorf("flattened numeric value lost precision (%T): %#v", page.Extra["large"], page.Extra)
	}
	for _, bad := range []string{`{"id":"a","fontSize":"invalid","labels":[]}`, `{"id":"a","labels":[]}`, `{"fontSize":12,"labels":[]}`, `[]`, `null`} {
		if err := json.Unmarshal([]byte(bad), &page); err == nil {
			t.Errorf("accepted invalid flattened input %s", bad)
		}
		if page.Id != "b" || page.Options.FontSize != 20 {
			t.Errorf("partial update after error: %+v", page)
		}
	}
}
