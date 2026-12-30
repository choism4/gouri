// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriplugindialog

import (
	"encoding/json"
	"github.com/choism4/gouri/internal/port/rfd"
	"testing"
)

func TestDialogCommandJSON(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		value       any
	}{
		{`"WARNING"`, `"warning"`, new(MessageDialogKind)},
		{`"warn"`, `"info"`, new(MessageDialogKind)},
		{`"error"`, `"error"`, new(MessageDialogKind)},
		{`"Ok"`, `"Ok"`, new(MessageDialogButtons)},
		{`{"OkCancel":null}`, `"OkCancel"`, new(MessageDialogButtons)},
		{`{"OkCustom":"계속"}`, `{"OkCustom":"계속"}`, new(MessageDialogButtons)},
		{`{"OkCancelCustom":["Go","Back"]}`, `{"OkCancelCustom":["Go","Back"]}`, new(MessageDialogButtons)},
		{`{"YesNoCancelCustom":["Save","Discard","Later"]}`, `{"YesNoCancelCustom":["Save","Discard","Later"]}`, new(MessageDialogButtons)},
		{`{"No":null}`, `"No"`, new(MessageDialogResult)},
		{`"확인"`, `"확인"`, new(MessageDialogResult)},
		{`"Ok"`, `"Ok"`, new(MessageDialogResult)},
		{`"media"`, `"media"`, new(PickerMode)},
		{`{"scoped":null}`, `"scoped"`, new(FileAccessMode)},
	} {
		if err := json.Unmarshal([]byte(tc.input), tc.value); err != nil {
			t.Errorf("%s: %v", tc.input, err)
			continue
		}
		got, err := json.Marshal(tc.value)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s (%v), want %s", tc.input, got, err, tc.want)
		}
	}
	for _, input := range []string{"null", "1", "false", "[]", "{}", `{"Custom":"ok"}`, `{"a":null}`, `{"Ok":1}`, `{"Yes":null,"No":null}`} {
		var result MessageDialogResult
		if err := json.Unmarshal([]byte(input), &result); err == nil || err.Error() != "data did not match any variant of untagged enum MessageDialogResult" {
			t.Errorf("accepted %s or returned incorrect error: %v", input, err)
		}
	}
	var choice MessageDialogResult
	for _, tc := range []struct {
		input string
		kind  rfd.ResultKind
		label string
	}{
		{`"OK"`, rfd.ResultCustom, "OK"}, {`"Yes"`, rfd.ResultYes, ""}, {`"No"`, rfd.ResultNo, ""}, {`""`, rfd.ResultCustom, ""}, {`"Ok"`, rfd.ResultOk, ""}, {`"Cancel"`, rfd.ResultCancel, ""},
	} {
		if err := json.Unmarshal([]byte(tc.input), &choice); err != nil || choice.Kind != tc.kind || choice.Label != tc.label {
			t.Errorf("%s: got %+v (%v)", tc.input, choice, err)
		}
	}
}

func TestDialogButtonVariants(t *testing.T) {
	var b MessageDialogButtons
	for _, s := range []string{`{"OkCancelCustom":["before","after"]}`, `"YesNo"`} {
		if err := json.Unmarshal([]byte(s), &b); err != nil {
			t.Fatal(err)
		}
	}
	if b.Kind != rfd.YesNo || b.Labels != [3]string{} {
		t.Fatalf("stale button labels: %v", b)
	}
	for _, variant := range []string{"YesNoCancelCustom", "OkCancelCustom"} {
		data := []byte(`{"` + variant + `":[]}`)
		if err := json.Unmarshal(data, &b); err == nil || err.Error() != "invalid type: null, expected tuple variant MessageDialogButtons::"+variant {
			t.Fatalf("%s: %v", data, err)
		}
	}
}
