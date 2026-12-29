package migrate

import (
	"slices"
	"strings"
	"testing"
)

func TestSerdeRenameDirections(t *testing.T) {
	scan := ParseRustSourceWithOptions("lib.rs", `
		#[derive(Deserialize)] #[serde(rename_all(serialize="camelCase",deserialize="SCREAMING-KEBAB-CASE"))]
		struct Request {
			#[serde(rename(serialize="next",deserialize="previous",deserialize="old"))]
			display_name:String,
			#[serde(rename(serialize="v"))] app_id:u8,
			#[serde(rename(deserialize=""))] app_url:String,
		}
		#[derive(Deserialize)] enum Asymmetric { #[serde(rename(serialize="out",deserialize="in"))] A }
		#[derive(Deserialize)] #[serde(tag="type",rename_all_fields(serialize="camelCase",deserialize="kebab-case"))]
		enum Message {
			#[serde(rename_all(deserialize="UPPERCASE"))] Add{user_id:u8},
			Remove{user_id:u8},
		}
	`, false)
	if len(scan.Structs) != 1 || len(scan.Enums) != 2 {
		t.Fatal("missing type")
	}
	fs := scan.Structs[0].Fields
	if len(fs) != 3 || !slices.Equal(fs[0].Aliases, []string{"old"}) {
		t.Fatalf("%+v", fs)
	}
	for i, pair := range [][2]string{{"previous", "next"}, {"APP-ID", "v"}, {"", "appUrl"}} {
		if f := fs[i]; f.inputName() != pair[0] || f.JSONName != pair[1] {
			t.Errorf("field %d: %+v", i, f)
		}
	}
	for _, e := range scan.Enums {
		switch e.Name {
		case "Asymmetric":
			if len(e.Variants) != 1 || e.Variants[0].JSONName != "out" || e.Variants[0].inputName() != "in" {
				t.Errorf("%+v", e)
			}
		case "Message":
			if e.Tagged == nil || len(e.Tagged.Variants) != 2 {
				t.Fatalf("%+v", e)
			}
			for i, name := range []string{"USER_ID", "user-id"} {
				f := e.Tagged.Variants[i].Payload.Fields[0]
				if f.inputName() != name || f.JSONName != "userId" {
					t.Errorf("%+v", f)
				}
			}
		}
	}
	src, _, err := generateBackendGoWithFallback("main", scan.Structs, scan.Enums, nil, nil, false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{`case "in":`, `name = "out"`, `Name: "APP-ID"`, `Name: "USER_ID"`, `json:"appUrl"`} {
		if !strings.Contains(string(src), term) {
			t.Errorf("missing %s", term)
		}
	}
}

func TestSerdeFieldSpelling(t *testing.T) {
	for rule, want := range map[string]string{
		"PascalCase": "AppUrlID", "camelCase": "appUrlID", "lowercase": "app_url_ID",
		"UPPERCASE": "APP_URL_ID", "SCREAMING-KEBAB-CASE": "APP-URL-ID",
		"kebab-case": "app-url-ID", "snake_case": "app_url_ID",
	} {
		if got := serdeFieldName("app_url_ID", rule); got != want {
			t.Errorf("%s: %s want %s", rule, got, want)
		}
	}
}
