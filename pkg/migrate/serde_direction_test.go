package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedSerdeDirections(t *testing.T) {
	report, _ := pluginApp(t, `{"identifier":"org.example.events"}`, "", `
        #[derive(Debug, Serialize, Deserialize)]
        struct PlatformFields {
            #[cfg(target_os = "macos")]
            #[serde(rename="system")]
            apple: String,
            #[cfg(windows)]
            #[serde(rename="system")]
            win: String,
            #[cfg(target_family="unix")]
            #[cfg(not(target_os="macos"))]
            #[serde(rename="system")]
            unix: String,
            #[cfg(mobile)]
            mobile: String,
            #[cfg(desktop)]
            #[serde(alias="old")]
            name: String,
            #[cfg(not(windows))]
            #[serde(default,skip_serializing_if="Option::is_none")]
            optional: Option<String>,
        }
        #[derive(Debug, Serialize, Deserialize)]
        struct Window {
            #[serde(flatten)]
            details: PlatformFields,
            #[serde(flatten)]
            rest: std::collections::HashMap<String,serde_json::Value>,
        }
        #[derive(Debug, Serialize, Deserialize)]
        struct Settings {
            label: String,
            #[serde(skip_serializing)]
            initial_value: Option<String>,
            #[serde(skip_deserializing)]
            state: bool,
            #[serde(skip)]
            local: String,
        }
        #[derive(Debug, Serialize, Deserialize)]
        struct Action {
            name: String,
            #[serde(flatten, default, skip_serializing)]
            unknown: std::collections::BTreeMap<String, serde_json::Value>,
        }

        #[derive(Debug, Serialize, Deserialize)]
        struct Page {
            id: String,
            labels: Vec<String>,
            #[serde(flatten)]
            options: DisplayOptions,
            #[serde(flatten, default, skip_serializing_if = "HashMap::is_empty")]
            extra: std::collections::HashMap<String, serde_json::Value>,
        }

        #[derive(Debug, Serialize, Deserialize)]
        #[serde(rename_all = "camelCase")]
        struct DisplayOptions {
            font_size: i32,
            #[serde(skip_serializing_if = "Option::is_none")]
            title: Option<String>,
        }
    `)
	check, err := os.ReadFile(filepath.Join("testdata", "serde", "directions_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(report.OutputDir, "directions_test.go"), check, 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-run", "^TestRoundTrip$", ".")
	cmd.Dir = report.OutputDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestFieldConfigOutsidePlatform(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        #[derive(Serialize, Deserialize)]
        struct Flags {
            #[cfg(all(unix,feature="tools"))]
            #[cfg(not(target_os="ios"))]
            width: u16,
        }
    `, false)
	if len(scan.Structs) != 1 || len(scan.Structs[0].Fields) != 1 {
		t.Fatal(scan)
	}
	guard, warnings := fieldConditions("Flags", scan.Structs[0].Fields[0])
	if guard != `!(runtime.GOOS == "ios")` || len(warnings) != 1 || !strings.Contains(warnings[0], `Flags.Width needs manual translation for cfg(all(unix,feature="tools"))`) {
		t.Fatalf("guard %q, warnings %v", guard, warnings)
	}
}
