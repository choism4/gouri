package migrate

import (
	"slices"
	"strings"
	"testing"
)

func TestSerdeEnumVariantNames(t *testing.T) {
	for rule, want := range map[string]string{
		"": "HTTPServer", "PascalCase": "HTTPServer", "lowercase": "httpserver", "UPPERCASE": "HTTPSERVER",
		"camelCase": "hTTPServer", "snake_case": "h_t_t_p_server", "SCREAMING_SNAKE_CASE": "H_T_T_P_SERVER",
		"kebab-case": "h-t-t-p-server", "SCREAMING-KEBAB-CASE": "H-T-T-P-SERVER",
	} {
		if got := serdeVariantName("HTTPServer", rule); got != want {
			t.Errorf("%s => %q, want %q", rule, got, want)
		}
	}
}

func TestSerdeUnitEnumDefaultsAndAliases(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
    mod view {
        #[derive(serde::Serialize, serde::Deserialize, Default)]
        #[serde(rename_all="kebab-case")]
        pub enum Theme {
            #[default] FollowSystem,
            #[serde(alias="white",alias="with,comma")] Light=2,
            #[serde(rename=r#"night"#)] Dark=3,
            #[serde(other)] Other,
        }
        pub fn mode() -> Theme { Theme::Dark }
    }
    use view::Theme;
    #[derive(Deserialize)]
    struct Inner {
        #[serde(default)] fallback: Theme,
        #[serde(default="view::mode")] explicit: Theme,
    }
    #[derive(Deserialize)]
    struct Outer { child: Inner }
    #[tauri::command]
    fn open(value: Outer, theme: Theme) {}
    `, false)
	if len(scan.Enums) != 1 || len(scan.Structs) != 2 || len(scan.Commands) != 1 || len(scan.Warnings) != 0 {
		t.Fatalf("%+v", scan)
	}
	vs := scan.Enums[0].Variants
	if len(vs) != 4 || !vs[0].Default || vs[0].JSONName != "follow-system" || vs[2].JSONName != "night" || !vs[3].Other || !slices.Equal(vs[1].Aliases, []string{"white", "with,comma"}) {
		t.Fatalf("%+v", vs)
	}
	fields := scan.Structs[0].Fields
	if len(fields) != 2 || fields[0].DefaultJSON != `"follow-system"` || fields[1].DefaultJSON != `"night"` {
		t.Fatalf("%+v", fields)
	}
	tests, _, err := generateBackendTestGoWithFallback("main", scan.Structs, scan.Enums, nil, scan.Commands, false)
	if err != nil || !strings.Contains(string(tests), `input.Value.Child.Fallback = "follow-system"`) || !strings.Contains(string(tests), `input.Theme = "follow-system"`) {
		t.Fatalf("%v\n%s", err, tests)
	}
	// The package-only API does not depend on Gouri.
	legacy, _, err := GenerateBackendGoWithTypes("legacy", nil, scan.Enums, nil, nil)
	if err != nil || !strings.Contains(string(legacy), "type Theme = any") || strings.Contains(string(legacy), "tauricmd") {
		t.Fatalf("%v\n%s", err, legacy)
	}
}

func TestOnlyOrdinaryUnitEnumsUseStringDecoder(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
    #[derive(Deserialize)] enum Mixed { A, B(String) }
    #[derive(Deserialize)] enum Named { C{n: i32} }
    #[derive(Deserialize)] #[serde(tag="kind")] enum Tagged { A }
    #[derive(Deserialize)] #[serde(untagged)] enum Untagged { B }
    #[derive(Serialize)] enum Output { A }
    #[derive(Deserialize_repr)] enum Number { A=1 }
    #[derive(Deserialize)] enum Conditional { #[cfg(unix)] A, B }
    #[derive(Deserialize)] enum Custom { #[serde(skip)] A, B }
    #[derive(Deserialize)] #[serde(from="String")] enum Converted { A }
    #[derive(Deserialize)] enum Asymmetric { #[serde(rename(serialize="out",deserialize="in"))] A }
    mod one { #[derive(Deserialize)] pub enum Same { A } }
    mod two { #[derive(Deserialize)] pub enum Same { B } }
    `, false)
	if len(scan.Enums) != 11 {
		t.Fatalf("%+v", scan.Enums)
	}
	for _, e := range scan.Enums {
		if len(e.Variants) != 0 {
			t.Errorf("unexpected decoder: %+v", e)
		}
	}
}
