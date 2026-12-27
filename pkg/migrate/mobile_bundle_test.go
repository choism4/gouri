package migrate

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// The inputs and normalized values come from deserializing IosConfig and
// AndroidConfig with tauri-utils 2.10.4, then serializing with serde_json
// 1.0.157. Missing "want" means serde rejected the input.
func TestMobileBundlesAgainstTauri(t *testing.T) {
	data, err := os.ReadFile("testdata/mobile-bundle.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Platform    string
		Input, Want json.RawMessage
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 64 {
		t.Fatalf("got %d cases", len(cases))
	}
	for _, c := range cases {
		key := c.Platform
		if key == "ios" {
			key = "iOS"
		}
		t.Run(key+"/"+string(c.Input), func(t *testing.T) {
			src := []byte(`{"productName":"Mobile","version":"1.0.0","identifier":"org.example.mobile","bundle":{"` + key + `":` + string(c.Input) + `}}`)
			_, out, _, err := TranslateConfigBytesWithJSON(src, "mobile")
			if c.Want == nil {
				if err == nil {
					t.Fatalf("accepted %s rejected by Tauri", c.Input)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got struct{ Bundle map[string]json.RawMessage }
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err := json.Compact(&buf, got.Bundle[key]); err != nil {
				t.Fatalf("%s: %v", key, err)
			}
			if !bytes.Equal(buf.Bytes(), c.Want) {
				t.Errorf("got %s, want %s", buf.Bytes(), c.Want)
			}
		})
	}
}
