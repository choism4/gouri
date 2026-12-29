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

func TestOriginalNotificationData(t *testing.T) {
	var v originalNotificationData
	input := []byte(`{"id":45,"silent":true,"title":"old","when":"now","usesChronometer":1,"chronometerCountDown":"on"}`)
	if err := json.Unmarshal(input, &v); err != nil {
		t.Fatal(err)
	}
	if v.ID != 45 || v.Title == nil || *v.Title != "old" || !v.Silent || v.When != nil || v.UsesChronometer || v.ChronometerCountDown {
		t.Fatalf("decoded %+v", v)
	}
	if err := json.Unmarshal(input, &NotificationData{}); err == nil {
		t.Fatal("2.8 should validate when")
	}
	if err := json.Unmarshal([]byte("[]"), &v); err == nil || err.Error() != "invalid length 1, expected struct NotificationData with 20 elements" {
		t.Fatalf("original struct length: %v", err)
	}
}

func TestNotificationVersion(t *testing.T) {
	for _, tc := range []struct {
		v                  string
		basic, sound, time bool
	}{
		{"2.0.0", true, false, false}, {"2.3.0", true, false, false}, {"2.3.1", true, true, false},
		{"2.5.1", true, true, false}, {"2.6.0", false, true, false}, {"2.7.0", false, true, false},
		{"2.8.0", false, true, true}, {"", false, true, true}, {"invalid", false, true, true},
	} {
		n := initDesktop(nil)
		n.notificationAPI = apiForVersion(tc.v)
		imp := n.Builder().ID(12).Sound("note").When(9).UsesChronometer().ChronometerCountDown().prepare()
		if n.basicCommands != tc.basic || (imp.sound != nil) != tc.sound {
			t.Errorf("%q: %v, sound %v", tc.v, n.notificationAPI, imp.sound)
		}
		data := imp.data.(map[string]any)
		for _, key := range []string{"when", "usesChronometer", "chronometerCountDown"} {
			if _, ok := data[key]; ok != tc.time {
				t.Errorf("%q: action has %s = %v", tc.v, key, ok)
			}
		}
	}
}
