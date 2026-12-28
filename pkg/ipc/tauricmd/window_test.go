package tauricmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestJSImageCommand(t *testing.T) {
	for _, tt := range []struct {
		body string
		kind JSImageKind
		want string
	}{
		{`"icons/logo.png"`, JSImagePath, `"icons/logo.png"`},
		{`"1"`, JSImagePath, `"1"`},
		{`[]`, JSImageBytes, `[]`},
		{`[0,1,255]`, JSImageBytes, `[0,1,255]`},
		{`4294967295`, JSImageResource, `4294967295`},
		{`{"width":1,"extra":true,"rgba":[255,0],"height":4}`, JSImageRGBA, `{"rgba":[255,0],"width":1,"height":4}`},
	} {
		var image JSImage
		args := scalarArgs(tt.body)
		if err := args.Decode("input", "", &image); err != nil || image.Kind != tt.kind {
			t.Errorf("%s: %+v %v", tt.body, image, err)
		}
		if got, err := json.Marshal(image); err != nil || string(got) != tt.want {
			t.Errorf("%s: %s %v", tt.body, got, err)
		}
	}
	for _, bad := range []string{`null`, `-1`, `1.5`, `4294967296`, `[256]`, `[null]`, `[[0,1,2,3],1,1]`, `{"rgba":[0],"width":1}`, `{"RGBA":[0],"width":1,"height":1}`, `{"rgba":null,"width":1,"height":1}`} {
		out := JSImage{Kind: JSImageResource, Resource: 12}
		err := json.Unmarshal([]byte(bad), &out)
		if err == nil || err.Error() != "data did not match any variant of untagged enum JsImage" || out.Resource != 12 {
			t.Errorf("%s: %+v %v", bad, out, err)
		}
	}
}

func TestProgressAndWindowEffectsCommand(t *testing.T) {
	for _, tt := range []struct {
		body, hint string
		dst        any
		want       string
	}{
		{`{"progress":120,"extra":true}`, "", new(ProgressBarState), `{"status":null,"progress":120}`},
		{`[{"paused":null},18446744073709551615]`, "", new(ProgressBarState), `{"status":"paused","progress":18446744073709551615}`},
		{`{"effects":["mica"]}`, "", new(WindowEffectsConfig), `{"effects":["mica"],"interactive":false}`},
		{`[["dark"],"active",0,"#abc",true]`, "", new(WindowEffectsConfig), `{"effects":["dark"],"state":"active","radius":0,"color":[170,187,204,255],"interactive":true}`},
		{`{"effects":[],"color":[1,2,3,4]}`, "ColorTuple", new(ClassicWindowEffectsConfig), `{"effects":[],"color":[1,2,3,4]}`},
		{`[{"effects":["light"],"color":[3,2,1]}]`, "ColorRadix", new([]ClassicWindowEffectsConfig), `[{"effects":["light"],"color":[3,2,1,255]}]`},
	} {
		args := scalarArgs(tt.body)
		if err := args.Decode("input", tt.hint, tt.dst); err != nil {
			t.Errorf("%s: %v", tt.body, err)
			continue
		}
		got, err := ipc.MarshalTauriJSON(tt.dst)
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: %s %v want %s", tt.body, got, err, tt.want)
		}
	}
	for _, tt := range []struct {
		body, hint string
		dst        any
		want       string
	}{
		{`{"status":"Normal"}`, "", new(ProgressBarState), "unknown variant"},
		{`{"progress":-1}`, "", new(ProgressBarState), "expected u64"},
		{`{"state":true}`, "", new(WindowEffectsConfig), "expected string or map"},
		{`{}`, "", new(WindowEffectsConfig), "missing field `effects`"},
		{`{"effects":[],"other":true}`, "", new(WindowEffectsConfig), "unknown field `other`"},
		{`{"effects":["liquidGlassRegular"]}`, "ColorRadix", new(ClassicWindowEffectsConfig), "unknown variant"},
		{`{"effects":[],"interactive":true}`, "ColorRadix", new(ClassicWindowEffectsConfig), "unknown field `interactive`"},
		{`[{"effects":[],"color":[3,2,1]}]`, "ColorTuple", new([]ClassicWindowEffectsConfig), "invalid length 3"},
	} {
		args := scalarArgs(tt.body)
		err := args.Decode("input", tt.hint, tt.dst)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want %s", tt.body, err, tt.want)
		}
	}
}
