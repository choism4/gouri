// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginnotification

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// What the unmodified src/models.rs makes of the same values. See testdata/models-oracle.
func TestModelsOracle(t *testing.T) {
	recording, err := os.ReadFile("testdata/models_oracle.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := os.ReadFile("testdata/models_cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(recording), []byte("\n"))
	if n := bytes.Count(cases, []byte("\n")); len(lines) != n || n < 250 {
		t.Fatalf("%d recorded of %d cases", len(lines), n)
	}
	for _, line := range lines {
		var row struct {
			Type  string
			Value json.RawMessage
			OK    *string
			Error *string
		}
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		var out json.Unmarshaler
		switch row.Type {
		case "NotificationData":
			out = new(NotificationData)
		case "ActiveNotification":
			out = new(ActiveNotification)
		case "ActionPerformed":
			out = new(ActionPerformed)
		case "ActionType":
			out = new(ActionType)
		case "Schedule":
			out = new(Schedule)
		default:
			t.Fatalf("unknown type %s", row.Type)
		}
		err := out.UnmarshalJSON(row.Value)
		if row.Error != nil {
			if err == nil || err.Error() != *row.Error {
				t.Errorf("%s %s:\n got error %v\nwant error %s", row.Type, row.Value, err, *row.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s %s: %v", row.Type, row.Value, err)
			continue
		}
		value, _ := toValue(out)
		if data, ok := value.(map[string]any); ok && row.Type == "NotificationData" {
			var in map[string]any
			_ = json.Unmarshal(row.Value, &in)
			if _, ok := in["id"]; !ok {
				data["id"] = 0 // it is random, so the recorder writes 0
			}
		}
		if got, _ := serdejson.Marshal(value); got != *row.OK {
			t.Errorf("%s %s:\n got %s\nwant %s", row.Type, row.Value, got, *row.OK)
		}
	}
}

func TestDefaultIDIsRandom(t *testing.T) {
	ids := map[int32]bool{}
	for range 16 {
		var d NotificationData
		if err := d.UnmarshalJSON([]byte("{}")); err != nil {
			t.Fatal(err)
		}
		ids[d.ID] = true
	}
	if len(ids) < 8 {
		t.Fatalf("%d different identifiers of 16", len(ids))
	}
}
