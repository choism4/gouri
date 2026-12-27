package main

import (
	"encoding/json"
	"reflect"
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

	var action Action
	decode(&action, `{"name":"next","custom":true,"value":{"n":42}}`)
	if len(action.Unknown) != 2 || action.Unknown["custom"] != true {
		t.Errorf("unknown fields = %v", action.Unknown)
	}
	encode(action, `{"name":"next"}`)

	var page Page
	decode(&page, `{"id":"a","fontSize":18,"title":"Ready","count":2,"items":[1,2],"labels":[]}`)
	if page.Options.FontSize != 18 || len(page.Extra) != 2 || page.Extra["count"] != float64(2) {
		t.Errorf("flattened fields = %+v", page)
	}
	encode(page, `{"id":"a","labels":[],"fontSize":18,"title":"Ready","count":2,"items":[1,2]}`)
	encode(Page{}, `{"id":"","labels":[],"fontSize":0}`)
	if err := json.Unmarshal([]byte(`{"fontSize":"invalid"}`), &page); err == nil {
		t.Error("invalid nested field was ignored")
	}
}
